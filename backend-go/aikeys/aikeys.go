// Package aikeys keeps the keys that open the accounts of people and organizations at the
// providers of language models. A key is stored encrypted, and leaves here only to go to
// its provider.
package aikeys

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/failure"
	"app/engine/llm"
	"app/models"
	"app/services"
	"app/tenant"
)

// Chosen is what to ask with.
type Chosen struct {
	Provider   *llm.Provider
	Key, Model string
}

// Question starts one to the model.
func (c *Chosen) Question() llm.Question {
	return llm.Question{Provider: c.Provider, Key: c.Key, Model: c.Model}
}

// Personal is the account of a person. Provider and model are the ones they asked for, or
// empty for the ones they left chosen.
func Personal(ctx context.Context, userID int64, provider, name string) (*Chosen, error) {
	rows, err := personal(userID).Get(ctx)
	if err != nil {
		return nil, err
	}
	found := make([]models.ModelKey, len(rows))
	for i := range rows {
		found[i] = rows[i].ModelKey
	}
	chosen := choose(ctx, found, provider)
	if chosen == nil {
		return nil, Missing(cmp.Or(provider, services.From(ctx).Settings.AI.Provider), " Configure one in the assistant settings.")
	}
	if name != "" {
		chosen.Model = chosen.Provider.Fitting(name)
	}

	return chosen, nil
}

// OfOrganization is the account of the current organization, or nil when it has none.
func OfOrganization(ctx context.Context) (*Chosen, error) {
	rows, err := tenant.Query[models.OrganizationModelKey](ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	found := make([]models.ModelKey, len(rows))
	for i := range rows {
		found[i] = rows[i].ModelKey
	}

	return choose(ctx, found, ""), nil
}

// choose takes the first provider with a key that opens.
func choose(ctx context.Context, rows []models.ModelKey, only string) *Chosen {
	in := services.From(ctx)
	for i := range in.Providers {
		provider := &in.Providers[i]
		if only != "" && provider.Name != only {
			continue
		}
		for _, row := range rows {
			if row.Provider != provider.Name {
				continue
			}
			if key := open(ctx, &row); key != "" {
				name := in.Settings.AI.Model
				if row.DefaultModel != nil && *row.DefaultModel != "" {
					name = *row.DefaultModel
				}

				return &Chosen{provider, key, provider.Fitting(name)}
			}
		}
	}

	return nil
}

// open gives an empty key when APP_KEY changed since it was stored: it has to be typed
// again, as one that was never there.
func open(ctx context.Context, row *models.ModelKey) string {
	if row.EncryptedKey == nil {
		return ""
	}
	key, err := crypt.DecryptString(ctx, *row.EncryptedKey)
	if err != nil {
		slog.WarnContext(ctx, "A stored key of a language model can no longer be read.", "provider", row.Provider)

		return ""
	}

	return key
}

// Missing tells which provider has no key.
func Missing(provider, hint string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.AIKeyRequired,
		"No api key stored for provider "+provider+"."+hint, map[string]string{"provider": provider})
}

// Provider finds one by the name in an address.
func Provider(ctx context.Context, name string) (*llm.Provider, error) {
	providers := services.From(ctx).Providers
	if provider := llm.Find(providers, name); provider != nil {
		return provider, nil
	}

	return nil, api.Fail(http.StatusUnprocessableEntity, api.AIProviderInvalid, "Unknown AI provider.",
		failure.Details("provider", name, "supported", Names(ctx)))
}

func Names(ctx context.Context) []string {
	var names []string
	for _, provider := range services.From(ctx).Providers {
		names = append(names, provider.Name)
	}

	return names
}

// Change is what somebody typed. Nil stays as it is.
type Change struct {
	Key *string
	// Model is empty to choose none.
	Model *string
}

func (c Change) values(ctx context.Context) (db.Values, error) {
	values := db.Values{"updated_at": date.Now(ctx)}
	if c.Key != nil {
		sealed, err := crypt.EncryptString(ctx, *c.Key)
		if err != nil {
			return nil, err
		}
		values["encrypted_key"], values["key_suffix"] = sealed, (*c.Key)[max(0, len(*c.Key)-4):]
	}
	if c.Model != nil {
		values["default_model"] = nil
		if *c.Model != "" {
			values["default_model"] = *c.Model
		}
	}

	return values, nil
}

func save(ctx context.Context, table, owner string, id int64, provider string, values db.Values) error {
	row := db.Values{owner: id, "provider": provider, "created_at": date.Now(ctx)}
	for column, value := range values {
		row[column] = value
	}
	_, err := db.Table(table).UpsertSet(ctx, []db.Values{row}, []string{owner, "provider"}, values)

	return err
}

func personal(userID int64) *model.Builder[models.PersonalModelKey] {
	return model.Query[models.PersonalModelKey]().WhereEq("user_id", userID)
}

func SavePersonal(ctx context.Context, userID int64, provider string, change Change) (models.ModelKeySummary, error) {
	values, err := change.values(ctx)
	if err == nil {
		err = save(ctx, "user_llm_keys", "user_id", userID, provider, values)
	}
	if err != nil {
		return models.ModelKeySummary{}, err
	}
	row, err := personal(userID).WhereEq("provider", provider).First(ctx)

	return row.Summary(), err
}

func SaveOrganization(ctx context.Context, provider string, change Change) error {
	values, err := change.values(ctx)
	if err != nil {
		return err
	}
	values["updated_by"] = tenant.UserID(ctx)

	return save(ctx, "organization_llm_keys", "organization_id", tenant.Organization(ctx).ID, provider, values)
}

func ForgetPersonal(ctx context.Context, userID int64, provider string) error {
	_, err := personal(userID).WhereEq("provider", provider).Delete(ctx)

	return err
}

func ForgetOrganization(ctx context.Context, provider string) error {
	_, err := tenant.Query[models.OrganizationModelKey](ctx).WhereEq("provider", provider).Delete(ctx)

	return err
}

// PersonalSummaries has every provider, also the ones without a key.
func PersonalSummaries(ctx context.Context, userID int64) ([]models.ModelKeySummary, error) {
	rows, err := personal(userID).Get(ctx)
	if err != nil {
		return nil, err
	}
	stored := map[string]models.ModelKeySummary{}
	for i := range rows {
		stored[rows[i].Provider] = rows[i].Summary()
	}

	return summaries(ctx, stored), nil
}

func OrganizationSummaries(ctx context.Context) ([]models.ModelKeySummary, error) {
	rows, err := tenant.Query[models.OrganizationModelKey](ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	stored := map[string]models.ModelKeySummary{}
	for i := range rows {
		stored[rows[i].Provider] = rows[i].Summary()
	}

	return summaries(ctx, stored), nil
}

func summaries(ctx context.Context, stored map[string]models.ModelKeySummary) []models.ModelKeySummary {
	var all []models.ModelKeySummary
	for _, name := range Names(ctx) {
		summary, ok := stored[name]
		if !ok {
			summary = models.ModelKeySummary{Provider: name}
		}
		all = append(all, summary)
	}

	return all
}
