// Package assistant holds the chat of the studio, and the keys of the language models.
package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/web"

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
	all, err := aikeys.PersonalSummaries(r, r.User[models.User]().ID)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(all)
}

func UpdatePersonalKey(r *web.Request) *web.Response {
	provider, change, err := readKey(r)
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
	account := sha256.Sum256([]byte(provider.Name + "\x00" + chosen.Key))
	found, err := cache.Remember(r, "md:ai:models:"+hex.EncodeToString(account[:]), time.Hour, func(ctx context.Context) ([]llm.Model, error) {
		return services.From(r).Models.Models(ctx, provider, chosen.Key)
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
	all, err := aikeys.OrganizationSummaries(r)
	if err != nil {
		return web.Fail(err)
	}
	visitors, err := aikeys.Used(r, aikeys.Visitors)
	if err != nil {
		return web.Fail(err)
	}
	digests, err := aikeys.Used(r, aikeys.Digests)
	if err != nil {
		return web.Fail(err)
	}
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
	}{usage{aikeys.Month(r), aikeys.QuotaOf(visitors, settings.AI.Visitors.Monthly), used{digests}}, settings.Embed.AI})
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
	all, err := aikeys.OrganizationSummaries(r)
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
	data, err = data.Validate(r,
		input.F("key", "required_without:defaultModel|nullable|string|min:8|max:400"),
		input.F("defaultModel", "required_without:key|nullable|string|max:120"),
	)
	if err != nil {
		return nil, change, err
	}
	change.Key = data.StringOrNil("key")
	if data.Has("defaultModel") {
		change.Model = new(data.String("defaultModel"))
	}

	return provider, change, nil
}
