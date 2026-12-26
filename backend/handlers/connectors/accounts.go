package connectors

import (
	"fmt"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/web"

	"app/api"
	"app/connectors"
	"app/customers"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/permissions"
	"app/ready"
	"app/services"
	"app/tenant"
)

// options reads an object as the connectors take it.
func options(data input.Data, path string) map[string]any {
	found := map[string]any{}
	for name, value := range data.Map(path) {
		found[name] = plainly(value)
	}

	return found
}

// plainly gives the objects inside of a value as what the database gives back later.
func plainly(value any) any {
	switch value := value.(type) {
	case *ordered.Map:
		object := map[string]any{}
		for name, inside := range value.All() {
			object[name] = plainly(inside)
		}

		return object
	case []any:
		list := make([]any, len(value))
		for i := range value {
			list[i] = plainly(value[i])
		}

		return list
	}

	return value
}

func IndexAccounts(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	accounts, err := connectors.Accounts(r, may)
	if err != nil {
		return web.Fail(err)
	}
	if external := r.URL.Query().Get("externalId"); external != "" {
		accounts = accounts.WhereEq("external_id", external)
	}
	found, err := accounts.OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := connectors.Summaries(r, may, found)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

// lists reads an object with lists of names.
func lists(data input.Data, path string) map[string][]string {
	if !data.Has(path) {
		return nil
	}
	found := map[string][]string{}
	for name := range data.Map(path) {
		found[name] = data.Strings(path + "." + name)
	}

	return found
}

func StoreAccounts(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	checked, err := data.Validate(r,
		input.F("connection", "required|string|max:26"),
		input.F("dataSourceUlid", "sometimes|nullable|string|max:26"),
		input.F("dataSourceName", "sometimes|nullable|string|max:255"),
		input.F("restricted", "sometimes|boolean"),
		input.F(customers.Field, "sometimes|nullable|string|max:26"),
		input.F("hours", "required|integer"),
		input.F("accounts", "required|list|min:1|max:200"),
		input.F("accounts.*", "array"),
		input.F("accounts.*.reference", "sometimes|nullable|string|max:255"),
		input.F("accounts.*.name", "sometimes|nullable|string|max:255"),
	)
	if err != nil {
		return web.Fail(err)
	}
	connection, err := connectors.FindConnection(r, checked.String("connection"))
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	customer, err := customers.Chosen(r, checked, nil, true)
	if err != nil {
		return web.Fail(err)
	}
	adding := &connectors.Adding{
		Customer: customer, Source: checked.String("dataSourceUlid"), SourceName: checked.String("dataSourceName"), Restricted: checked.Bool("restricted"), Hours: int(*checked.IntOrNil("hours")),
	}
	list, _ := data.Get("accounts")
	for i := range list.([]any) {
		at := fmt.Sprintf("accounts.%d.", i)
		adding.Accounts = append(adding.Accounts, connectors.Chosen{
			Reference: checked.String(at + "reference"), Name: checked.String(at + "name"), Options: options(data, at+"options"), Personal: lists(data, at+"personal"),
		})
	}
	added, err := connectors.Add(r, may, connection, adding)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := connectors.Summaries(r, may, added)
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(shown)
}

func answer(r *web.Request, may *permissions.Permissions, account *models.ConnectorAccount) *web.Response {
	shown, err := connectors.Summaries(r, may, []models.ConnectorAccount{*account})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown[0])
}

func ShowAccount(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	account, err := connectors.Account(r, may, r.PathValue("account"))
	if err != nil {
		return web.Fail(err)
	}

	return answer(r, may, account)
}

func change(r *web.Request) (*permissions.Permissions, *models.ConnectorAccount, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	account, err := connectors.FindAccount(r, may, r.PathValue("account"))

	return may, account, err
}

func UpdateAccount(r *web.Request) *web.Response {
	may, account, err := change(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	checked, err := data.Validate(r,
		input.F("name", "sometimes|required|string|max:255"),
		input.F("hours", "sometimes|integer"),
		input.F("enabled", "sometimes|boolean"),
		input.F("options", "sometimes|array"),
		input.F("tables", "sometimes|array"),
		input.F("tables.*", "boolean"),
		input.F("personal", "sometimes|array"),
	)
	if err != nil {
		return web.Fail(err)
	}
	wanted := &connectors.Change{Name: checked.StringOrNil("name"), Personal: lists(data, "personal")}
	if hours := checked.IntOrNil("hours"); hours != nil {
		wanted.Hours = new(int(*hours))
	}
	if checked.Has("enabled") {
		wanted.Enabled = new(checked.Bool("enabled"))
	}
	if checked.Has("options") {
		wanted.Options = options(data, "options")
	}
	if checked.Has("tables") {
		wanted.Tables = map[string]bool{}
		for name := range data.Map("tables") {
			wanted.Tables[name] = checked.Bool("tables." + name)
		}
	}
	if err := wanted.Apply(r, account); err != nil {
		return web.Fail(err)
	}

	return answer(r, may, account)
}

func DestroyAccount(r *web.Request) *web.Response {
	_, account, err := change(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := connectors.Remove(r, account); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Sync asks for everything of an account now.
func Sync(r *web.Request) *web.Response {
	may, account, err := change(r)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := connectors.AskAll(r, account); err != nil {
		return web.Fail(err)
	}

	return answer(r, may, account)
}

// Redo asks for a period again.
func Redo(r *web.Request) *web.Response {
	may, account, err := change(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("from", "required|string|max:10"), input.F("to", "required|string|max:10"))
	if err != nil {
		return web.Fail(err)
	}
	from, fromErr := time.Parse(time.DateOnly, data.String("from"))
	to, toErr := time.Parse(time.DateOnly, data.String("to"))
	if fromErr != nil || toErr != nil || to.Before(from) || to.Sub(from) > 3*366*24*time.Hour {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This is not a period of up to three years.", map[string][]string{"to": {"invalid"}}))
	}
	if _, err := connectors.Redo(r, account, from, to); err != nil {
		return web.Fail(err)
	}

	return answer(r, may, account)
}

// Cancel stops what is being read of an account.
func Cancel(r *web.Request) *web.Response {
	may, account, err := change(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := connectors.Cancel(r, account); err != nil {
		return web.Fail(err)
	}

	return answer(r, may, account)
}

// StoreDashboard gives the ready dashboard of the service of an account, which is made the first time.
func StoreDashboard(r *web.Request) *web.Response {
	may, account, err := change(r)
	if err != nil {
		return web.Fail(err)
	}
	tables, currency, err := connectors.Streams(r, account)
	if err != nil {
		return web.Fail(err)
	}
	source, err := tenant.Query[models.DataSource](r).WhereEq("id", account.DataSourceID).First(r)
	if err != nil {
		return web.Fail(err)
	}
	language, err := connectors.Language(r)
	if err != nil {
		return web.Fail(err)
	}
	made, err := ready.Make(r, may, &source, account.Connector, tables, language, currency, []byte(services.From(r).Settings.Key))
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(made)
}

func IndexRuns(r *web.Request) *web.Response {
	_, account, err := change(r)
	if err != nil {
		return web.Fail(err)
	}
	tables, err := connectors.TablesOf(r, account.ID)
	if err != nil {
		return web.Fail(err)
	}
	runs, err := connectors.Runs(r, account).Limit(100).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.ConnectorRunSummary, len(runs))
	for i := range runs {
		at := slices.IndexFunc(tables, func(t models.ConnectorTable) bool { return t.ID == runs[i].ConnectorTableID })
		shown[i] = runs[i].Summary(tables[at].Name)
	}

	return api.OK(shown)
}
