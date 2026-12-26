// Package assistant holds the chat of the studio, and the keys of the language models.
package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/web"

	"app/access"
	"app/aikeys"
	"app/api"
	"app/audit"
	"app/engine/failure"
	"app/engine/llm"
	"app/input"
	"app/models"
	"app/services"
)

// IndexPersonalKeys has the ones of whoever asks, in any organization.
func IndexPersonalKeys(r *web.Request) *web.Response {
	all, err := aikeys.PersonalAccounts(r, r.User[models.User]().ID)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(all)
}

func UpdatePersonalKey(r *web.Request) *web.Response {
	provider, change, err := readKey(r)
	if err == nil && change.Place != nil && provider.Place == llm.Site {
		err = mayConnect(r)
	}
	if err != nil {
		return web.Fail(err)
	}
	saved, err := aikeys.SavePersonal(r, r.User[models.User]().ID, provider.Name, change)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(saved)
}

func DestroyPersonalKey(r *web.Request) *web.Response {
	provider, err := aikeys.Provider(r, r.PathValue("provider"))
	if err == nil {
		err = aikeys.ForgetPersonal(r, r.User[models.User]().ID, provider.Name)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// IndexModels has what the key of the person may ask, to choose from.
func IndexModels(r *web.Request) *web.Response {
	provider, err := aikeys.Provider(r, r.PathValue("provider"))
	if err != nil {
		return web.Fail(err)
	}
	chosen, err := aikeys.Personal(r, r.User[models.User]().ID, provider.Name, "")
	if missing, ok := errors.AsType[*api.Error](err); ok && missing.Code == api.AIKeyRequired {
		return web.Fail(aikeys.Missing(provider.Name, ""))
	}
	if err != nil {
		return web.Fail(err)
	}

	// Two accounts may see different models.
	account := sha256.Sum256([]byte(chosen.Provider.Name + "\x00" + chosen.Provider.Address + "\x00" + chosen.Key))
	found, err := cache.Remember(r, "md:ai:models:"+hex.EncodeToString(account[:]), time.Hour, func(ctx context.Context) ([]llm.Model, error) {
		return services.From(r).Models.Models(ctx, chosen.Provider, chosen.Key)
	})
	if refused, ok := errors.AsType[*llm.Error](err); ok {
		reason := string(refused.Problem)
		if refused.Status != 0 {
			reason = "HTTP " + strconv.Itoa(refused.Status)
		}

		return web.Fail(api.Fail(http.StatusBadGateway, api.AICatalogUnavailable, "Could not list models for provider "+provider.Name+".",
			failure.Details("provider", provider.Name, "reason", reason)))
	}
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(found)
}

// IndexKeys has the ones of the organization, and what was spent with them.
func IndexKeys(r *web.Request) *web.Response {
	all, err := aikeys.OrganizationAccounts(r)
	if err != nil {
		return web.Fail(err)
	}
	month := aikeys.Month(r)
	spent, err := aikeys.Used(r, month)
	if err != nil {
		return web.Fail(err)
	}
	visitors := spent[aikeys.Embeds].Questions + spent[aikeys.Links].Questions
	type used struct {
		Used int64 `json:"used"`
	}
	type usage struct {
		Period    string       `json:"period"`
		Assistant aikeys.Quota `json:"embedAssistant"`
		Digest    used         `json:"digest"`
	}
	settings := &services.From(r).Settings

	return api.WithMeta(all, struct {
		Usage   usage `json:"usage"`
		Enabled bool  `json:"embedAssistantEnabled"`
	}{usage{month, aikeys.QuotaOf(visitors, settings.AI.Visitors.Monthly), used{spent[aikeys.Digests].Questions}}, settings.Embed.AI})
}

func UpdateKey(r *web.Request) *web.Response {
	provider, change, err := readKey(r)
	if err != nil {
		return web.Fail(err)
	}
	err = audit.Change(r, models.KeyChanged, audit.Subject{Kind: audit.Key, Name: provider.Name}, audit.Details{"type": "ai"}, func(ctx context.Context) error {
		return aikeys.SaveOrganization(ctx, provider.Name, change)
	})
	if err != nil {
		return web.Fail(err)
	}
	all, err := aikeys.OrganizationAccounts(r)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(all)
}

func DestroyKey(r *web.Request) *web.Response {
	provider, err := aikeys.Provider(r, r.PathValue("provider"))
	if err == nil {
		err = audit.Change(r, models.KeyRevoked, audit.Subject{Kind: audit.Key, Name: provider.Name}, audit.Details{"type": "ai"}, func(ctx context.Context) error {
			return aikeys.ForgetOrganization(ctx, provider.Name)
		})
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func readKey(r *web.Request) (*llm.Provider, aikeys.Change, error) {
	var change aikeys.Change
	provider, err := aikeys.Provider(r, r.PathValue("provider"))
	if err != nil {
		return nil, change, err
	}
	data, err := input.Read(r)
	if err != nil {
		return nil, change, err
	}
	fields := []any{"key", "required_without:defaultModel|nullable|string|min:8|max:400", "defaultModel", "required_without:key|nullable|string|max:200"}
	if data.Has("place") || data.Has("smallModel") || data.Has("use") {
		// Each of these is a change by itself.
		fields = []any{"key", "nullable|string|min:8|max:400", "defaultModel", "nullable|string|max:200"}
	}
	data, err = data.Validate(r,
		input.F(fields[0].(string), fields[1]), input.F(fields[2].(string), fields[3]),
		input.F("smallModel", "sometimes|nullable|string|max:200"), input.F("place", "sometimes|nullable|string|max:300"),
		input.F("use", "sometimes|boolean"),
	)
	if err != nil {
		return nil, change, err
	}
	change.Key, change.Use = data.StringOrNil("key"), data.Bool("use")
	for name, to := range map[string]**string{"defaultModel": &change.Model, "smallModel": &change.Small, "place": &change.Place} {
		if data.Has(name) {
			*to = new(strings.TrimSpace(data.String(name)))
		}
	}

	return provider, change, change.Check(r, provider)
}

// mayConnect is about who may give this server an address to call: the same people who make
// connections, in any of their organizations.
func mayConnect(r *web.Request) error {
	memberships, err := access.Memberships(r.User[models.User]()).Get(r)
	if err != nil {
		return err
	}
	for i := range memberships {
		if memberships[i].Role.Includes(models.Editor) {
			return nil
		}
	}

	return api.Fail(http.StatusForbidden, api.AuthForbidden, "This action requires the editor role.", map[string]models.Role{"requiredRole": models.Editor})
}

// TestPersonalKey asks the model of the person something small.
func TestPersonalKey(r *web.Request) *web.Response {
	provider, err := aikeys.Provider(r, r.PathValue("provider"))
	if err != nil {
		return web.Fail(err)
	}
	chosen, err := aikeys.Personal(r, r.User[models.User]().ID, provider.Name, "")
	if err != nil {
		return web.Fail(err)
	}

	return tried(r, chosen)
}

func TestKey(r *web.Request) *web.Response {
	provider, err := aikeys.Provider(r, r.PathValue("provider"))
	if err != nil {
		return web.Fail(err)
	}
	chosen, err := aikeys.OrganizationAt(r, provider.Name)
	if err != nil {
		return web.Fail(err)
	}
	if chosen == nil {
		return web.Fail(aikeys.Missing(provider.Name, ""))
	}

	return tried(r, chosen)
}

// tried tells what is wrong as part of the answer: that is what was asked.
func tried(r *web.Request, chosen *aikeys.Chosen) *web.Response {
	type trial struct {
		Model   string `json:"model"`
		Answers bool   `json:"answers"`
		// Tools is false for a model that only writes. It can narrate, and look at nothing.
		Tools   bool        `json:"tools"`
		Problem llm.Problem `json:"problem,omitzero"`
	}
	names := []string{chosen.Model}
	if chosen.Small != "" && chosen.Small != chosen.Model {
		names = append(names, chosen.Small)
	}
	trials := make([]trial, len(names))
	for i, name := range names {
		question := chosen.Question()
		question.Model = name
		found, err := services.From(r).Models.Try(r, question)
		trials[i] = trial{Model: name, Answers: err == nil, Tools: found.Tools}
		if refused, ok := errors.AsType[*llm.Error](err); ok {
			trials[i].Problem = refused.Problem
		} else if err != nil {
			return web.Fail(err)
		}
	}

	return api.OK(trials)
}
