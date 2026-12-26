// Package aikeys keeps the keys that open the accounts of people and organizations at the
// providers of language models. A key is stored encrypted, and leaves here only to go to
// its provider.
package aikeys

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"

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
	// Small is the model for simple work, or empty for the same one.
	Small string
}

// Question starts one to the model.
func (c *Chosen) Question() llm.Question {
	return llm.Question{Provider: c.Provider, Key: c.Key, Model: c.Model}
}

// Simple starts one that needs no great model: to give a name, or to put in words what is
// already known.
func (c *Chosen) Simple() llm.Question {
	question := c.Question()
	question.Model = cmp.Or(c.Small, c.Model)

	return question
}

// ForMember is what somebody asks with in the studio: their own account, or else the one of the
// organization, when it shares it. Provider and model are the ones they asked for, or empty for
// the ones they left chosen. With the account of the organization they choose nothing.
func ForMember(ctx context.Context, provider, name string) (*Chosen, error) {
	chosen, err := Personal(ctx, tenant.UserID(ctx), provider, name)
	if missing, ok := errors.AsType[*api.Error](err); !ok || missing.Code != api.AIKeyRequired || !tenant.Organization(ctx).Assistant().SharesKey {
		return chosen, err
	}
	shared, failed := OfOrganization(ctx)
	if failed != nil || shared != nil {
		return shared, failed
	}

	return nil, err
}

// Personal is the account of a person.
func Personal(ctx context.Context, userID int64, provider, name string) (*Chosen, error) {
	found, err := ofPerson(ctx, userID)
	if err != nil {
		return nil, err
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

func ofPerson(ctx context.Context, userID int64) ([]models.ModelKey, error) {
	rows, err := personal(userID).Get(ctx)
	found := make([]models.ModelKey, len(rows))
	for i := range rows {
		found[i] = rows[i].ModelKey
	}

	return found, err
}

func ofOrganization(ctx context.Context) ([]models.ModelKey, error) {
	rows, err := tenant.Query[models.OrganizationModelKey](ctx).Get(ctx)
	found := make([]models.ModelKey, len(rows))
	for i := range rows {
		found[i] = rows[i].ModelKey
	}

	return found, err
}

// OfOrganization is the account of the current organization, or nil when it has none.
func OfOrganization(ctx context.Context) (*Chosen, error) { return OrganizationAt(ctx, "") }

// OrganizationAt is its account at one provider, or nil.
func OrganizationAt(ctx context.Context, provider string) (*Chosen, error) {
	found, err := ofOrganization(ctx)
	if err != nil {
		return nil, err
	}

	return choose(ctx, found, provider), nil
}

// choose takes the first provider with an account that opens.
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
			there, ok := provider.At(row.Place)
			if !ok {
				continue
			}
			key := open(ctx, &row)
			if key == "" && (!provider.Keyless || row.EncryptedKey != nil) {
				continue
			}
			name := ""
			if provider.Name == in.Settings.AI.Provider || provider.Name == llm.OpenRouter {
				name = in.Settings.AI.Model
			}
			chosen := &Chosen{Provider: there, Key: key}
			if row.DefaultModel != nil && *row.DefaultModel != "" {
				name = *row.DefaultModel
			}
			if row.SmallModel != nil {
				chosen.Small = *row.SmallModel
			}
			chosen.Model = provider.Fitting(name)

			return chosen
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
	// Model and Small are empty to choose none.
	Model, Small *string
	// Place moves the account. The key stays behind: whoever may change the place would get it
	// sent to a server of theirs.
	Place *string
}

func (c Change) values(ctx context.Context, before *models.ModelKey) (db.Values, error) {
	values := db.Values{"updated_at": date.Now(ctx)}
	if c.Place != nil && *c.Place != before.Place {
		values["place"], values["encrypted_key"], values["key_suffix"] = *c.Place, nil, ""
	}
	if c.Key != nil {
		sealed, err := crypt.EncryptString(ctx, *c.Key)
		if err != nil {
			return nil, err
		}
		values["encrypted_key"], values["key_suffix"] = sealed, (*c.Key)[max(0, len(*c.Key)-4):]
	}
	for column, name := range map[string]*string{"default_model": c.Model, "small_model": c.Small} {
		if name != nil {
			values[column] = nil
			if *name != "" {
				values[column] = *name
			}
		}
	}

	return values, nil
}

// Check refuses a place that the provider cannot be at, or that this server may not reach.
func (c Change) Check(ctx context.Context, provider *llm.Provider) error {
	if c.Place == nil {
		return nil
	}
	there, ok := provider.At(*c.Place)
	if !ok {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The provider cannot be there.", map[string][]string{"place": {string(provider.Place)}})
	}
	if provider.Place != llm.Site {
		return nil
	}
	site, err := url.Parse(there.Address)
	if err != nil {
		return err
	}
	if services.From(ctx).Guard.CheckHost(ctx, site.Hostname()) != nil {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The address is private or reserved, and this installation does not call those.",
			map[string][]string{"place": {"private"}})
	}

	return nil
}

func in(rows []models.ModelKey, provider string) *models.ModelKey {
	if i := slices.IndexFunc(rows, func(k models.ModelKey) bool { return k.Provider == provider }); i >= 0 {
		return &rows[i]
	}

	return &models.ModelKey{}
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

func SavePersonal(ctx context.Context, userID int64, provider string, change Change) (Account, error) {
	before, err := ofPerson(ctx, userID)
	if err != nil {
		return Account{}, err
	}
	values, err := change.values(ctx, in(before, provider))
	if err == nil {
		err = save(ctx, "user_llm_keys", "user_id", userID, provider, values)
	}
	if err != nil {
		return Account{}, err
	}
	all, err := PersonalAccounts(ctx, userID)
	if err != nil {
		return Account{}, err
	}

	return all[slices.IndexFunc(all, func(a Account) bool { return a.Provider == provider })], nil
}

func SaveOrganization(ctx context.Context, provider string, change Change) error {
	before, err := ofOrganization(ctx)
	if err != nil {
		return err
	}
	values, err := change.values(ctx, in(before, provider))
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

// Account is what somebody may know of one, and of what its provider asks for.
type Account struct {
	models.ModelKeySummary
	// Asks is what to type about where the account is, or empty.
	Asks llm.Place `json:"asks"`
	// Keyless is for a server that may work without a key.
	Keyless bool `json:"keyless"`
	// Lists is false when the name of the model has to be typed.
	Lists bool `json:"listsModels"`
	// Ready tells whether it can be asked.
	Ready bool `json:"ready"`
}

// PersonalAccounts has every provider, also the ones without an account.
func PersonalAccounts(ctx context.Context, userID int64) ([]Account, error) {
	rows, err := ofPerson(ctx, userID)
	if err != nil {
		return nil, err
	}

	return accounts(ctx, rows), nil
}

func OrganizationAccounts(ctx context.Context) ([]Account, error) {
	rows, err := ofOrganization(ctx)
	if err != nil {
		return nil, err
	}

	return accounts(ctx, rows), nil
}

func accounts(ctx context.Context, rows []models.ModelKey) []Account {
	providers := services.From(ctx).Providers
	all := make([]Account, len(providers))
	for i := range providers {
		provider := &providers[i]
		one := Account{
			ModelKeySummary: models.ModelKeySummary{Provider: provider.Name},
			Asks:            provider.Place, Keyless: provider.Keyless, Lists: !provider.Typed,
		}
		if row := in(rows, provider.Name); row.Provider != "" {
			one.ModelKeySummary = row.Summary()
		}
		_, placed := provider.At(one.Place)
		one.Ready = placed && (one.HasKey || provider.Keyless)
		all[i] = one
	}

	return all
}
