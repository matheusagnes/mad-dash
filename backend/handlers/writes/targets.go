// Package writes answers about what may be written in the databases of the customers: which tables and
// procedures, by whom, and the writing itself.
package writes

import (
	"context"

	"go.laravel.com/web"

	"app/api"
	"app/customers"
	"app/engine/ordered"
	"app/engine/writing"
	"app/input"
	"app/models"
	"app/permissions"
	"app/services"
	"app/sources"
	"app/tenant"
	"app/writes"
)

type named struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

type listed struct {
	ULID        string  `json:"ulid"`
	Kind        string  `json:"kind"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	DataSource  named   `json:"dataSource"`
	// Settings are for administrators.
	Settings *settings `json:"settings,omitzero"`
}

type settings struct {
	Subject  string          `json:"subject"`
	Fields   []writing.Field `json:"fields"`
	Create   bool            `json:"canCreate"`
	Update   bool            `json:"canUpdate"`
	Delete   bool            `json:"canDelete"`
	Embeds   bool            `json:"embeds"`
	MostRows int64           `json:"mostRows"`
	Users    []named         `json:"users"`
	Groups   []named         `json:"groups"`
}

// Index lists the ones that the member may use. Administrators get how each one is set.
func Index(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	targets, err := tenant.Query[models.WriteTarget](r).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := []listed{}
	for i := range targets {
		if !writes.Usable(may, &targets[i]) {
			continue
		}
		one, err := list(r, &targets[i])
		if err != nil {
			return web.Fail(err)
		}
		if one != nil {
			shown = append(shown, *one)
		}
	}

	return api.OK(shown)
}

// list is nil when its data source is in the trash.
func list(ctx context.Context, target *models.WriteTarget) (*listed, error) {
	found, err := tenant.Query[models.DataSource](ctx).WhereEq("id", target.DataSourceID).Get(ctx)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	shown := &listed{ULID: target.ULID, Kind: target.Kind, Name: target.Name, Description: target.Description, DataSource: named{found[0].ULID, found[0].Name}}
	if !tenant.Role(ctx).Includes(models.Admin) {
		return shown, nil
	}
	to, err := writes.Given(ctx, target)
	if err != nil {
		return nil, err
	}
	shown.Settings = &settings{
		Subject: target.Subject, Fields: append([]writing.Field{}, target.Fields.V...), Create: target.CanCreate, Update: target.CanUpdate, Delete: target.CanDelete,
		Embeds: target.Embeds, MostRows: target.MostRows, Users: []named{}, Groups: []named{},
	}
	for _, user := range to.Users {
		shown.Settings.Users = append(shown.Settings.Users, named{user.ULID, user.Name})
	}
	for _, group := range to.Groups {
		shown.Settings.Groups = append(shown.Settings.Groups, named{group.ULID, group.Name})
	}

	return shown, nil
}

func Store(r *web.Request) *web.Response {
	data, err := target(r,
		input.F("dataSourceUlid", "required|string|size:26"),
		input.F("kind", "required|string", input.In(models.WriteTable, models.WriteProcedure)),
		input.F("subject", "required|string|max:140"),
	)
	if err != nil {
		return web.Fail(err)
	}
	source, err := tenant.Query[models.DataSource](r).WhereEq("ulid", data.String("dataSourceUlid")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	of := &models.WriteTarget{DataSourceID: source.ID, Kind: data.String("kind"), Subject: data.String("subject"), CreatedBy: tenant.Author(r)}

	return save(r, &source, of, data, api.Created)
}

func Update(r *web.Request) *web.Response {
	of, source, err := configured(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := target(r)
	if err != nil {
		return web.Fail(err)
	}

	return save(r, source, of, data, api.OK)
}

func Destroy(r *web.Request) *web.Response {
	of, err := tenant.Query[models.WriteTarget](r).WhereEq("ulid", r.PathValue("ulid")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := writes.Remove(r, &of); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func configured(r *web.Request) (*models.WriteTarget, *models.DataSource, error) {
	of, err := tenant.Query[models.WriteTarget](r).WhereEq("ulid", r.PathValue("ulid")).First(r)
	if err != nil {
		return nil, nil, err
	}
	source, err := tenant.Query[models.DataSource](r).WhereEq("id", of.DataSourceID).First(r)

	return &of, &source, err
}

func target(r *web.Request, more ...input.Field) (input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, err
	}

	return data.Validate(r, append(more,
		input.F("name", "required|string|max:160"),
		input.F("description", "sometimes|nullable|string|max:1000"),
		input.F("canCreate", "sometimes|boolean"),
		input.F("canUpdate", "sometimes|boolean"),
		input.F("canDelete", "sometimes|boolean"),
		input.F("embeds", "sometimes|boolean"),
		input.F("mostRows", "sometimes|integer|between:1,500"),
		input.F("fields", "sometimes|array|list|max:100"),
		input.F("fields.*", "required|array:name,label,help,kind,change,required,options,min,max,maxLength,secret"),
		input.F("fields.*.name", "required|string|max:64"),
		input.F("fields.*.label", "required|string|max:160"),
		input.F("fields.*.help", "sometimes|nullable|string|max:300"),
		input.F("fields.*.kind", "sometimes|nullable|string|max:16"),
		input.F("fields.*.change", "sometimes|nullable|string", input.In(writing.Never, writing.Create, writing.Always)),
		input.F("fields.*.required", "sometimes|boolean"),
		input.F("fields.*.options", "sometimes|nullable|array|list|max:200"),
		input.F("fields.*.options.*", "required|string|max:255|distinct"),
		input.F("fields.*.min", "sometimes|nullable|numeric"),
		input.F("fields.*.max", "sometimes|nullable|numeric"),
		input.F("fields.*.maxLength", "sometimes|nullable|integer|between:1,1000000"),
		input.F("fields.*.secret", "sometimes|boolean"),
		input.F("userIds", "sometimes|array|list|max:1000"),
		input.F("userIds.*", "required|string|size:26|distinct"),
		input.F("groupIds", "sometimes|array|list|max:1000"),
		input.F("groupIds.*", "required|string|size:26|distinct"),
	)...)
}

func save(r *web.Request, source *models.DataSource, of *models.WriteTarget, data input.Data, answer func(any) *web.Response) *web.Response {
	of.Name, of.Description = data.String("name"), data.StringOrNil("description")
	of.CanCreate, of.CanUpdate, of.CanDelete, of.Embeds = data.Bool("canCreate"), data.Bool("canUpdate"), data.Bool("canDelete"), data.Bool("embeds")
	of.MostRows = 50
	if most := data.IntOrNil("mostRows"); most != nil {
		of.MostRows = *most
	}
	of.Fields.V = []writing.Field{}
	sent, _ := data.Get("fields")
	items, _ := ordered.Simplify(sent).([]any)
	for _, item := range items {
		one := input.NewData(item)
		field := writing.Field{
			Name: one.String("name"), Label: one.String("label"), Help: one.String("help"), Kind: writing.Kind(one.String("kind")),
			Change: one.String("change"), Required: one.Bool("required"), Options: one.Strings("options"), MaxLength: one.IntOrNil("maxLength"),
			Min: number(one, "min"), Max: number(one, "max"), Secret: one.Bool("secret"),
		}
		if field.Change == "" {
			field.Change = writing.Never
		}
		of.Fields.V = append(of.Fields.V, field)
	}
	if err := writes.Check(r, source, of); err != nil {
		return web.Fail(err)
	}
	to, err := people(r, data)
	if err != nil {
		return web.Fail(err)
	}
	if err := writes.Save(r, of, to); err != nil {
		return web.Fail(err)
	}
	shown, err := list(r, of)
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown)
}

func number(data input.Data, name string) *float64 {
	switch value, _ := data.Get(name); value := value.(type) {
	case int64:
		return new(float64(value))
	case float64:
		return &value
	}

	return nil
}

func people(ctx context.Context, data input.Data) (writes.People, error) {
	users, err := permissions.Members(ctx, data.Strings("userIds"))
	if err != nil {
		return writes.People{}, err
	}
	ulids := data.Strings("groupIds")
	groups, err := tenant.Query[models.AccessGroup](ctx).WhereIn("ulid", ulids).Get(ctx)
	if err == nil && len(groups) != len(ulids) {
		err = api.NotFound()
	}

	return writes.People{Users: users, Groups: groups}, err
}

// login is what is told of the login that writes in a data source. Its password is never told.
type login struct {
	Username    *string `json:"username"`
	HasPassword bool    `json:"hasPassword"`
	// Unwritable is why nothing is written there: engine or login.
	Unwritable string `json:"unwritable,omitzero"`
	// Customers have a database of their own in place of this one, and each needs its login.
	Customers []customer `json:"customers,omitzero"`
}

type customer struct {
	Customer   customers.Name `json:"customer"`
	DataSource customers.Name `json:"dataSource"`
	Unwritable string         `json:"unwritable,omitzero"`
}

func ShowLogin(r *web.Request) *web.Response {
	source, err := tenant.Query[models.DataSource](r).WhereEq("ulid", r.PathValue("ulid")).First(r)
	if err != nil {
		return web.Fail(err)
	}

	return showLogin(r, &source)
}

func showLogin(ctx context.Context, source *models.DataSource) *web.Response {
	shown := login{Username: source.WriteUsername, HasPassword: source.WritePassword != nil, Unwritable: sources.Unwritable(source)}
	if source.PerCustomer {
		chosen, err := customers.Databases(ctx, source)
		if err != nil {
			return web.Fail(err)
		}
		all, err := tenant.Query[models.Customer](ctx).WhereNull("archived_at").OrderBy("name").Get(ctx)
		if err != nil {
			return web.Fail(err)
		}
		for _, one := range all {
			if to := chosen[one.ID]; to != nil {
				shown.Customers = append(shown.Customers, customer{customers.Name{ULID: one.ULID, Name: one.Name}, customers.Name{ULID: to.ULID, Name: to.Name}, sources.Unwritable(to)})
			}
		}
	}

	return api.OK(shown)
}

func UpdateLogin(r *web.Request) *web.Response {
	source, err := tenant.Query[models.DataSource](r).WhereEq("ulid", r.PathValue("ulid")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("username", "present|nullable|string|max:255"), input.F("password", "sometimes|nullable|string|max:1024"))
	if err != nil {
		return web.Fail(err)
	}
	if err := writes.SetLogin(r, &source, data.StringOrNil("username"), data.StringOrNil("password")); err != nil {
		return web.Fail(err)
	}

	return showLogin(r, &source)
}

// TestLogin enters with the login that writes, and writes nothing.
func TestLogin(r *web.Request) *web.Response {
	source, err := tenant.Query[models.DataSource](r).WhereEq("ulid", r.PathValue("ulid")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := services.From(r).Databases.TestWriter(r, &source); err != nil {
		return web.Fail(err)
	}

	return api.OK(map[string]bool{"ok": true})
}
