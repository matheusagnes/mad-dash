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
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/failure"
	"app/engine/llm"
	"app/engine/network"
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
	// Shared is for a member who asks with the account of the organization.
	Shared bool
}

// Surface is where the questions of a member in the studio are counted.
func (c *Chosen) Surface() Surface {
	if c.Shared {
		return Studio
	}

	return OwnAccounts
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
	if failed != nil {
		return nil, failed
	}
	if shared == nil {
		return nil, err
	}
	shared.Shared = true

	return shared, nil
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

// choose takes the account that the person asked for last, among the ones that open.
func choose(ctx context.Context, rows []models.ModelKey, only string) *Chosen {
	providers := services.From(ctx).Providers
	order := func(k models.ModelKey) int {
		return slices.IndexFunc(providers, func(p llm.Provider) bool { return p.Name == k.Provider })
	}
	rows = slices.SortedFunc(slices.Values(rows), func(a, b models.ModelKey) int {
		return cmp.Or(newest(a.ChosenAt, b.ChosenAt), cmp.Compare(order(a), order(b)))
	})
	for i := range rows {
		if only != "" && rows[i].Provider != only {
			continue
		}
		if chosen := opened(ctx, &rows[i]); chosen != nil {
			return chosen
		}
	}

	return nil
}

func newest(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}

	return b.Compare(*a)
}

// opened is nil for an account that cannot be asked: without its key, or in no place.
func opened(ctx context.Context, row *models.ModelKey) *Chosen {
	in := services.From(ctx)
	provider := llm.Find(in.Providers, row.Provider)
	if provider == nil {
		return nil
	}
	there, ok := provider.At(row.Place)
	if !ok {
		return nil
	}
	key := open(ctx, row)
	if key == "" && (!provider.Keyless || row.EncryptedKey != nil) {
		return nil
	}
	chosen := &Chosen{Provider: there, Key: key}
	// The default of the installation is of one provider.
	if provider.Name == in.Settings.AI.Provider {
		chosen.Model = in.Settings.AI.Model
	}
	if row.DefaultModel != nil && *row.DefaultModel != "" {
		chosen.Model = *row.DefaultModel
	}
	if row.SmallModel != nil {
		chosen.Small = *row.SmallModel
	}
	chosen.Model = provider.Fitting(chosen.Model)

	return chosen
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
	// Use makes this account the one in use, as a new one is.
	Use bool
}

func (c Change) values(ctx context.Context, before *models.ModelKey) (db.Values, error) {
	values := db.Values{"updated_at": date.Now(ctx)}
	if c.Use || before.Provider == "" {
		values["chosen_at"] = date.Now(ctx)
	}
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

func refusedPlace(reason, message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, message, map[string][]string{"place": {reason}})
}

// Check refuses a place that the provider cannot be at, or that this server may not reach.
func (c Change) Check(ctx context.Context, provider *llm.Provider) error {
	if c.Place == nil {
		return nil
	}
	there, ok := provider.At(*c.Place)
	if !ok {
		return refusedPlace(string(provider.Place), "The provider cannot be there.")
	}
	if provider.Place != llm.Site {
		return nil
	}
	site, err := url.Parse(there.Address)
	if err != nil {
		return err
	}
	switch err := services.From(ctx).Guard.CheckSecret(ctx, site); {
	case errors.Is(err, network.ErrInsecure):
		return refusedPlace("insecure", "Without https, the key would cross the internet for anybody to read.")
	case err != nil:
		return refusedPlace("private", "The address is private or reserved, and this installation does not call those.")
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
	// Ready tells whether it can be asked, and InUse whether it is the one that is.
	Ready bool `json:"ready"`
	InUse bool `json:"inUse"`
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
	used := choose(ctx, rows, "")
	all := make([]Account, len(providers))
	for i := range providers {
		provider := &providers[i]
		one := Account{
			ModelKeySummary: models.ModelKeySummary{Provider: provider.Name},
			Asks:            provider.Place, Keyless: provider.Keyless, Lists: !provider.Typed,
		}
		row := in(rows, provider.Name)
		one.Ready = row.Provider != "" && opened(ctx, row) != nil
		if row.Provider != "" {
			one.ModelKeySummary = row.Summary()
		}
		one.InUse = used != nil && used.Provider.Name == provider.Name
		all[i] = one
	}

	return all
}
