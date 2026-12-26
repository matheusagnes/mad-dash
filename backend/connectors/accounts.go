package connectors

import (
	"context"
	"crypto/rand"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/customers"
	"app/engine/connector"
	"app/engine/transport"
	"app/lakes"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/services"
	"app/tenant"
	"app/uploads"
	"app/webhooks"
)

// Rhythms are how often an account can be read, in hours. Some things are only known on the
// day, so none is longer.
var Rhythms = []int{1, 3, 6, 12, 24}

// Chosen is an account that somebody wants to read.
type Chosen struct {
	// Reference is its id at the service, for the ones that the service lists.
	Reference string
	Name      string
	// Options say what to read, for the connectors whose tables a person decides.
	Options map[string]any
	// Personal are the personal columns to read, by table.
	Personal map[string][]string
}

type Adding struct {
	Source     string // the data source where the tables go, or empty for a new one
	SourceName string
	Restricted bool   // whether the new one is only for who is given access
	Customer   *int64 // whose the new one is, or nil
	Hours      int
	Accounts   []Chosen
	// ExternalID is who the accounts are of in another system, or empty.
	ExternalID string
}

// Accounts are the ones whose data source the member may open. Rules of access hide them from
// all but administrators: in a source with many clients, their names are what the rules are about.
func Accounts(ctx context.Context, may *permissions.Permissions) (*model.Builder[models.ConnectorAccount], error) {
	ruled, err := rowaccess.Ruled(ctx)
	if err == nil && ruled {
		err = rowaccess.Refused("row_scope_connected_accounts")
	}
	if err != nil {
		return nil, err
	}

	return permissions.Except(tenant.Query[models.ConnectorAccount](ctx), may, models.DataSourceSubject, "data_source_id"), nil
}

// Account gives an account to who may see it.
func Account(ctx context.Context, may *permissions.Permissions, ulid string) (*models.ConnectorAccount, error) {
	accounts, err := Accounts(ctx, may)
	if err != nil {
		return nil, err
	}
	account, err := accounts.WhereEq("ulid", ulid).First(ctx)

	return &account, err
}

// FindAccount gives an account to who may change it.
func FindAccount(ctx context.Context, may *permissions.Permissions, ulid string) (*models.ConnectorAccount, error) {
	account, err := Account(ctx, may, ulid)
	if err != nil {
		return nil, err
	}

	return account, may.MustEdit(models.DataSourceSubject, account.DataSourceID)
}

// Streams are the tables that are read of the accounts of the same service in the same data source, by the
// name that the connector gives them, and the currency of all of them. It is empty when one has none that
// is known: a symbol on a sum of two currencies would be a lie.
func Streams(ctx context.Context, account *models.ConnectorAccount) (names map[string]string, currency string, err error) {
	beside, err := tenant.Query[models.ConnectorAccount](ctx).WhereEq("data_source_id", account.DataSourceID).WhereEq("connector", account.Connector).Get(ctx)
	if err != nil {
		return nil, "", err
	}
	ids := make([]int64, len(beside))
	var currencies []string
	for i, one := range beside {
		ids[i] = one.ID
		currencies = append(currencies, "")
		if one.Currency != nil {
			currencies[i] = *one.Currency
		}
	}
	if currencies = slices.Compact(currencies); len(currencies) == 1 {
		currency = currencies[0]
	}
	tables, err := tenant.Query[models.ConnectorTable](ctx).WhereIn("connector_account_id", ids).WhereEq("enabled", true).Get(ctx)
	names = map[string]string{}
	for _, table := range tables {
		names[table.Stream] = table.Name
	}

	return names, currency, err
}

func TablesOf(ctx context.Context, accounts ...int64) ([]models.ConnectorTable, error) {
	return tenant.Query[models.ConnectorTable](ctx).WhereIn("connector_account_id", accounts).OrderBy("id").Get(ctx)
}

// Available are the accounts that a connection opens.
func Available(ctx context.Context, connection *models.ConnectorConnection) ([]connector.Account, error) {
	service, s, err := open(ctx, connection, "")
	if err == nil {
		var found []connector.Account
		if found, err = service.Accounts(ctx, s); err == nil {
			return found, works(ctx, connection)
		}
	}
	if err := problem(ctx, connection, err); err != nil {
		return nil, err
	}

	return nil, Explain(err)
}

// Explore shows the beginning of what the options point at.
func Explore(ctx context.Context, connection *models.ConnectorConnection, options map[string]any) (*connector.Preview, error) {
	service, s, err := open(ctx, connection, "")
	if err == nil {
		explorer, ok := service.(connector.Explorer)
		if !ok {
			return nil, api.NotFound()
		}
		var preview *connector.Preview
		if preview, err = explorer.Explore(ctx, s, options); err == nil {
			return preview, works(ctx, connection)
		}
	}
	if err := problem(ctx, connection, err); err != nil {
		return nil, err
	}

	return nil, Explain(err)
}

func isExplorer(service connector.Connector) bool {
	_, ok := service.(connector.Explorer)

	return ok
}

// wanted is an account with its tables, before it is written down.
type wanted struct {
	account connector.Account
	tables  []connector.Table
	names   []string
	chosen  Chosen
}

// Add begins to read accounts. Their tables go to one data source, which is what people have
// access to.
func Add(ctx context.Context, may *permissions.Permissions, connection *models.ConnectorConnection, adding *Adding) ([]models.ConnectorAccount, error) {
	service, err := mayRead(ctx, connection.Connector, adding.Hours)
	if err != nil {
		return nil, err
	}
	all, err := want(ctx, service, connection, adding.Accounts)
	if err != nil {
		return nil, err
	}
	var accounts []models.ConnectorAccount
	err = db.Transaction(ctx, func(ctx context.Context) (err error) {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		accounts, err = place(ctx, may, service, connection, adding, all)

		return err
	})
	if err != nil {
		return nil, twice(err)
	}

	return accounts, StartWaiting(ctx)
}

// mayRead gives a service whose accounts the member may read here, that often.
func mayRead(ctx context.Context, name string, hours int) (connector.Connector, error) {
	if err := rowaccess.MustManageSources(ctx); err != nil {
		return nil, err
	}
	if !services.From(ctx).Databases.AllowsFiles() {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.UploadsDisabled, "Connected accounts are disabled because SQLite data sources are turned off on this server.")
	}
	service, err := Of(name)
	if err != nil {
		return nil, err
	}
	if _, takes := service.(connector.Destination); takes {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ConnectorNotSource, "This service takes rows, and gives none.")
	}
	if !slices.Contains(Rhythms, hours) || hours < service.Spec().Hours {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This service cannot be read so often.", map[string][]string{"hours": {"in"}})
	}

	return service, nil
}

// place writes accounts in one data source, inside of a transaction.
func place(ctx context.Context, may *permissions.Permissions, service connector.Connector, connection *models.ConnectorConnection, adding *Adding, all []wanted) ([]models.ConnectorAccount, error) {
	source, err := shelf(ctx, may, adding)
	if err != nil {
		return nil, err
	}
	if err := sameCurrency(ctx, source, service, all); err != nil {
		return nil, err
	}
	accounts := make([]models.ConnectorAccount, len(all))
	for i := range all {
		account, err := write(ctx, source, connection, service, &all[i], adding)
		if err != nil {
			return nil, err
		}
		accounts[i] = *account
	}

	return accounts, nil
}

// twice says that an account was there already.
func twice(err error) error {
	if db.IsUniqueViolation(err) {
		return api.Fail(http.StatusConflict, api.ConnectorDuplicate, "This account is already read into this data source.")
	}

	return err
}

// sameCurrency keeps amounts that cannot be added out of the same table.
func sameCurrency(ctx context.Context, source *models.DataSource, service connector.Connector, all []wanted) error {
	there, err := tenant.Query[models.ConnectorAccount](ctx).WhereEq("data_source_id", source.ID).WhereEq("connector", service.Spec().Name).
		WhereNotNull("currency").Pluck[string](ctx, "currency")
	if err != nil {
		return err
	}
	for _, one := range all {
		if currency := one.account.Currency; currency != "" {
			there = append(there, currency)
		}
	}
	slices.Sort(there)
	if there = slices.Compact(there); len(there) > 1 {
		return api.Fail(http.StatusConflict, api.ConnectorCurrency, "A data source has accounts of one currency, so that nobody adds two.", map[string][]string{"currencies": there})
	}

	return nil
}

func want(ctx context.Context, service connector.Connector, connection *models.ConnectorConnection, chosen []Chosen) ([]wanted, error) {
	var listed []connector.Account
	var err error
	if !isExplorer(service) {
		if listed, err = Available(ctx, connection); err != nil {
			return nil, err
		}
	}
	all := make([]wanted, len(chosen))
	for i, one := range chosen {
		w := wanted{chosen: one}
		if isExplorer(service) {
			w.account = connector.Account{ID: strings.ToLower(rand.Text()), Name: one.Name, Options: one.Options}
		} else {
			// What is known of it comes from the service, and not from who asks.
			at := slices.IndexFunc(listed, func(a connector.Account) bool { return a.ID == one.Reference })
			if at < 0 {
				return nil, api.Fail(http.StatusUnprocessableEntity, api.ConnectorMissing, "The connection does not open this account.")
			}
			w.account = listed[at]
			if err := detail(ctx, service, connection, &w.account); err != nil {
				return nil, err
			}
			if w.chosen.Options, err = chosenOf(service.Spec(), one.Options); err != nil {
				return nil, err
			}
			w.account.Options = w.chosen.Options
		}
		tables, err := connector.Tables(service, &w.account)
		if err != nil {
			return nil, Explain(err)
		}
		w.tables = tables
		for _, table := range tables {
			name := table.Name
			if !isExplorer(service) {
				name = service.Spec().Name + "_" + name
			}
			if !uploads.CanDeliver(name) {
				return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "A table cannot have this name.", map[string][]string{"table": {"invalid"}})
			}
			w.names = append(w.names, name)
			if err := checkPersonal(&table, one.Personal[table.Name]); err != nil {
				return nil, err
			}
		}
		all[i] = w
	}

	return all, nil
}

func detail(ctx context.Context, service connector.Connector, connection *models.ConnectorConnection, account *connector.Account) error {
	detailer, ok := service.(connector.Detailer)
	if !ok {
		return nil
	}
	_, s, err := open(ctx, connection, account.ID)
	if err == nil {
		err = detailer.Detail(ctx, s, account)
	}
	if err := problem(ctx, connection, err); err != nil {
		return err
	}

	return Explain(err)
}

// chosenOf are the options that the service has, with what nobody said as it usually is.
func chosenOf(spec *connector.Spec, options map[string]any) (map[string]any, error) {
	chosen := map[string]any{}
	for _, field := range spec.Options {
		text, _ := options[field.Name].(string)
		if text = cmpOr(text, field.Default); !slices.Contains(field.Choices, text) {
			return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This is not one of the choices.", map[string][]string{"options." + field.Name: {"in"}})
		}
		chosen[field.Name] = text
	}

	return chosen, nil
}

func checkPersonal(table *connector.Table, names []string) error {
	for _, name := range names {
		if column := table.Column(name); column == nil || !column.Personal {
			return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This is not a personal column of the table.", map[string][]string{"personal." + table.Name: {"in"}})
		}
	}

	return nil
}

func write(ctx context.Context, source *models.DataSource, connection *models.ConnectorConnection, service connector.Connector, w *wanted, adding *Adding) (*models.ConnectorAccount, error) {
	now := date.Now(ctx)
	next := after(now, now, adding.Hours)
	account := &models.ConnectorAccount{
		ConnectorConnectionID: connection.ID, DataSourceID: source.ID, Connector: service.Spec().Name, Reference: w.account.ID,
		Name: short(cmpOr(w.chosen.Name, w.account.Name, w.account.ID), 255), Currency: nullable(w.account.Currency), Timezone: nullable(w.account.Timezone),
		Details: db.NewJSON(orEmpty(w.account.Details)), Options: db.NewJSON(orEmpty(w.chosen.Options)), EveryHours: adding.Hours, Enabled: true, NextAt: &next, CreatedBy: tenant.Author(ctx),
		ExternalID: nullable(adding.ExternalID),
	}
	if err := tenant.Create(ctx, account); err != nil {
		return nil, err
	}
	for i := range w.tables {
		// Accounts of the same service share a table. Anything else would mix what is not alike.
		used, err := tenant.Query[models.ConnectorTable](ctx).WhereEq("table_name", w.names[i]).
			WhereIn("connector_account_id", tenant.Query[models.ConnectorAccount](ctx).WhereEq("data_source_id", source.ID).Where("id", "<>", account.ID).Select("id")).Exists(ctx)
		if err != nil {
			return nil, err
		}
		if used && isExplorer(service) {
			return nil, api.Fail(http.StatusConflict, api.ConnectorTableTaken, "This data source already has a table with this name.", map[string]string{"table": w.names[i]})
		}
		table := &models.ConnectorTable{
			ConnectorAccountID: account.ID, Stream: w.tables[i].Name, Name: w.names[i], Enabled: true,
			Personal: db.NewJSON(orNone(w.chosen.Personal[w.tables[i].Name])), Missing: db.NewJSON([]string{}), Fresh: db.NewJSON([]string{}),
		}
		if err := tenant.Create(ctx, table); err != nil {
			return nil, err
		}
		if err := add(ctx, table, tenant.Author(ctx), models.RunAsked, models.ConnectorProgress{}); err != nil {
			return nil, err
		}
	}
	webhooks.Emit(ctx, webhooks.AccountConnected, webhooks.Subject{Kind: "account", ULID: account.ULID, Name: account.Name, URL: webhooks.Page(ctx, "/connectors")},
		map[string]any{"connector": account.Connector, "externalId": account.ExternalID})

	return account, nil
}

func cmpOr(texts ...string) string {
	for _, text := range texts {
		if text = strings.TrimSpace(text); text != "" {
			return text
		}
	}

	return ""
}

func orEmpty[V any](m map[string]V) map[string]V {
	if m == nil {
		return map[string]V{}
	}

	return m
}

func orNone(list []string) []string {
	if list == nil {
		return []string{}
	}

	return list
}

// shelf is the data source where the tables go. It is inside of a transaction.
func shelf(ctx context.Context, may *permissions.Permissions, adding *Adding) (*models.DataSource, error) {
	databases := services.From(ctx).Databases
	if adding.Source != "" {
		source, err := tenant.Query[models.DataSource](ctx).WhereEq("ulid", adding.Source).First(ctx)
		if err != nil {
			return nil, err
		}
		if !may.See(models.DataSourceSubject, source.ID) {
			return nil, api.NotFound()
		}
		if err := may.MustEdit(models.DataSourceSubject, source.ID); err != nil {
			return nil, err
		}
		if !databases.HoldsAccounts(ctx, &source) {
			return nil, api.Fail(http.StatusUnprocessableEntity, api.ConnectorNotShelf, "This data source is a database of yours. Accounts go to one that the product keeps.")
		}

		return &source, nil
	}
	if adding.Restricted && !tenant.Role(ctx).Includes(models.Admin) {
		return nil, api.Fail(http.StatusForbidden, api.AuthForbidden, "Only an administrator may restrict a data source.")
	}
	now := date.Now(ctx)
	source := &models.DataSource{
		Name: short(cmpOr(adding.SourceName, "Accounts"), 255), Engine: transport.SQLite, Mode: "direct", ReadOnly: true,
		Status: "ok", LastCheckedAt: &now, CreatedBy: tenant.Author(ctx), Restricted: adding.Restricted || adding.Customer != nil, CustomerID: adding.Customer,
	}
	if err := tenant.Create(ctx, source); err != nil {
		return nil, err
	}
	if err := customers.Moved(ctx, models.DataSourceSubject, source.ID, audit.OfDataSource(source), nil, adding.Customer, db.Values{}); err != nil {
		return nil, err
	}

	// The name of the file is the id, which it only has now.
	return source, model.Update(ctx, source, db.Values{"database": databases.AccountsFile(ctx, source)})
}

// engineOf is the account as its connector knows it.
func engineOf(account *models.ConnectorAccount) *connector.Account {
	known := &connector.Account{ID: account.Reference, Name: account.Name, Details: account.Details.V, Options: account.Options.V}
	if account.Currency != nil {
		known.Currency = *account.Currency
	}
	if account.Timezone != nil {
		known.Timezone = *account.Timezone
	}

	return known
}

// Described are the tables that an account has now, by stream.
func Described(account *models.ConnectorAccount) (map[string]connector.Table, error) {
	service, err := Of(account.Connector)
	if err != nil {
		return nil, err
	}
	tables, err := connector.Tables(service, engineOf(account))
	if err != nil {
		return nil, Explain(err)
	}
	found := map[string]connector.Table{}
	for _, table := range tables {
		found[table.Name] = table
	}

	return found, nil
}

// MayPoint tells whether the member may choose what is read through the connection of an
// account: whoever made it, or an administrator, and never a key of the API. The others may
// edit the account, and would read whatever the credential of somebody else opens.
func MayPoint(ctx context.Context, account *models.ConnectorAccount) (bool, error) {
	found, err := Connections(ctx).WhereEq("id", account.ConnectorConnectionID).Exists(ctx)
	if err != nil || !found {
		return false, err
	}

	return model.Query[models.User]().WhereEq("id", tenant.UserID(ctx)).WhereEq("service", false).Exists(ctx)
}

// Change is what somebody wants different in an account. Nil is for what stays.
type Change struct {
	Name     *string
	Hours    *int
	Enabled  *bool
	Options  map[string]any
	Tables   map[string]bool     // whether to read each one
	Personal map[string][]string // by table
}

// readsMore tells whether a change asks the service for something that nobody chose before.
func (c *Change) readsMore(tables []models.ConnectorTable) bool {
	return c.Options != nil || slices.ContainsFunc(tables, func(table models.ConnectorTable) bool {
		return slices.ContainsFunc(c.Personal[table.Stream], func(name string) bool { return !slices.Contains(table.Personal.V, name) })
	})
}

// Apply changes how an account is read. What stops being read of a person is taken away from
// the rows that there are.
func (c *Change) Apply(ctx context.Context, account *models.ConnectorAccount) error {
	tables, err := TablesOf(ctx, account.ID)
	if err != nil {
		return err
	}
	if c.readsMore(tables) {
		if may, err := MayPoint(ctx, account); err != nil || !may {
			return errors.Join(err, api.Fail(http.StatusForbidden, api.AuthForbidden, "Only who made the connection, or an administrator, chooses what is read through it.",
				map[string]string{"reason": "connection"}))
		}
	}
	service, err := Of(account.Connector)
	if err != nil {
		return err
	}
	before, err := Described(account)
	if err != nil {
		return err
	}
	edited, values := *account, db.Values{}
	if c.Name != nil {
		edited.Name = short(cmpOr(*c.Name, account.Name), 255)
		values["name"] = edited.Name
	}
	if c.Hours != nil {
		if !slices.Contains(Rhythms, *c.Hours) || *c.Hours < service.Spec().Hours {
			return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This service cannot be read so often.", map[string][]string{"hours": {"in"}})
		}
		now := date.Now(ctx)
		values["every_hours"], values["next_at"] = *c.Hours, after(now, now, *c.Hours)
	}
	if c.Enabled != nil {
		values["enabled"] = *c.Enabled
		if *c.Enabled && !account.Enabled {
			values["next_at"] = date.Now(ctx)
		}
	}
	if c.Options != nil {
		if !isExplorer(service) {
			if c.Options, err = chosenOf(service.Spec(), c.Options); err != nil {
				return err
			}
		}
		edited.Options = db.NewJSON(c.Options)
		values["options"] = edited.Options
	}
	now, err := Described(&edited)
	if err != nil {
		return err
	}
	if len(now) != len(before) || slices.ContainsFunc(slices.Collect(maps.Keys(before)), func(name string) bool { _, ok := now[name]; return !ok }) {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The name of the table does not change. Add it as another one.", map[string][]string{"options.table": {"invalid"}})
	}
	gone := map[int64][]string{} // the columns to forget, by table
	var again []models.ConnectorTable
	for i := range tables {
		table := &tables[i]
		described, had := now[table.Stream], before[table.Stream]
		personal := table.Personal.V
		if chosen, sent := c.Personal[table.Stream]; sent {
			if err := checkPersonal(&described, chosen); err != nil {
				return err
			}
			personal = orNone(chosen)
		}
		enabled := table.Enabled
		if on, sent := c.Tables[table.Stream]; sent {
			enabled = on
		}
		wants := columnsRead(service, &described, personal)
		for _, column := range columnsRead(service, &had, table.Personal.V) {
			if !slices.ContainsFunc(wants, func(c connector.Column) bool { return c.Name == column.Name }) {
				gone[table.ID] = append(gone[table.ID], column.Name)
			}
		}
		changed := c.Options != nil || !slices.Equal(personal, table.Personal.V) || enabled && !table.Enabled
		if !changed && enabled == table.Enabled {
			continue
		}
		kept := db.Values{"personal": db.NewJSON(personal), "enabled": enabled}
		if changed {
			// The rows from before do not have what is new.
			kept["mark"], kept["whole_at"], kept["version"] = nil, nil, nil
			again = append(again, *table)
		}
		if err := model.Update(ctx, table, kept); err != nil {
			return err
		}
		if err := cancelOpen(ctx, table.ID); err != nil {
			return err
		}
	}
	if len(values) > 0 {
		if err := model.Update(ctx, account, values); err != nil {
			return err
		}
	}
	if !account.Enabled {
		for i := range tables {
			if err := cancelOpen(ctx, tables[i].ID); err != nil {
				return err
			}
		}
	}
	if err := c.rewrite(ctx, service, account, tables, gone); err != nil {
		return err
	}
	if account.Enabled {
		for i := range again {
			if err := Ask(ctx, account, &again[i], models.RunAsked, models.ConnectorProgress{}); err != nil {
				return err
			}
		}
	}

	return nil
}

// rewrite changes the rows that there are. A run that was going on cannot write any more.
func (c *Change) rewrite(ctx context.Context, service connector.Connector, account *models.ConnectorAccount, tables []models.ConnectorTable, gone map[int64][]string) error {
	if c.Name == nil && len(gone) == 0 {
		return nil
	}
	source, err := tenant.WithTrash[models.DataSource](ctx).WhereEq("id", account.DataSourceID).First(ctx)
	if err != nil {
		return err
	}
	store := &uploads.Store{Databases: services.From(ctx).Databases}
	for i := range tables {
		of := owner(service, account)
		for _, column := range gone[tables[i].ID] {
			if err := store.Forget(ctx, &source, uploads.Forgotten{Table: tables[i].Name, Column: column, Of: of}); err != nil {
				return err
			}
			if err := lakes.ColumnGone(ctx, source.ID, tables[i].Name, column); err != nil {
				return err
			}
		}
		if c.Name != nil && of != nil {
			if err := store.Rename(ctx, &source, tables[i].Name, accountName, account.Name, of); err != nil {
				return err
			}
			if err := lakes.AccountRead(ctx, source.ID, tables[i].Name, account.Reference); err != nil {
				return err
			}
		}
	}
	if len(gone) == 0 || source.DeletedAt != nil {
		return nil
	}

	return services.From(ctx).Databases.Remember(ctx, &source)
}

// The columns that say whose a row is, in the tables that accounts share.
const (
	accountID   = lakes.AccountColumn
	accountName = "account_name"
)

// owner is nil for a table with only one account.
func owner(service connector.Connector, account *models.ConnectorAccount) map[string]string {
	if isExplorer(service) {
		return nil
	}

	return map[string]string{accountID: account.Reference}
}

// columnsRead leaves out what is about a person, unless somebody turned it on. Whoever chose
// the columns one by one did it already.
func columnsRead(service connector.Connector, table *connector.Table, personal []string) []connector.Column {
	return slices.DeleteFunc(slices.Clone(table.Columns), func(column connector.Column) bool {
		return column.Personal && !isExplorer(service) && !slices.Contains(personal, column.Name)
	})
}

// Remove stops reading an account, and takes its rows away.
func Remove(ctx context.Context, account *models.ConnectorAccount) error {
	// First nobody writes any more, and only then are the rows deleted: a run that is ending
	// would put them back.
	if err := model.Update(ctx, account, db.Values{"enabled": false, "next_at": nil}); err != nil {
		return err
	}
	tables, err := TablesOf(ctx, account.ID)
	if err != nil {
		return err
	}
	for i := range tables {
		if err := cancelOpen(ctx, tables[i].ID); err != nil {
			return err
		}
	}
	service, err := Of(account.Connector)
	if err != nil {
		return err
	}
	source, err := tenant.WithTrash[models.DataSource](ctx).WhereEq("id", account.DataSourceID).First(ctx)
	if err != nil {
		return err
	}
	store := &uploads.Store{Databases: services.From(ctx).Databases}
	for i := range tables {
		others, err := tenant.Query[models.ConnectorTable](ctx).WhereEq("table_name", tables[i].Name).Where("connector_account_id", "<>", account.ID).
			WhereIn("connector_account_id", tenant.Query[models.ConnectorAccount](ctx).WhereEq("data_source_id", source.ID).Select("id")).Exists(ctx)
		if err != nil {
			return err
		}
		of := owner(service, account)
		if !others {
			of = nil // the whole table
		}
		if err := store.Forget(ctx, &source, uploads.Forgotten{Table: tables[i].Name, Of: of}); err != nil {
			return err
		}
		if err := lakes.AccountGone(ctx, source.ID, tables[i].Name, owner(service, account)[accountID]); err != nil {
			return err
		}
	}
	if _, err := tenant.Query[models.ConnectorAccount](ctx).WhereEq("id", account.ID).Delete(ctx); err != nil {
		return err
	}
	if source.DeletedAt != nil {
		return nil
	}

	return services.From(ctx).Databases.Remember(ctx, &source)
}
