// Package customers answers about the clients of the organization.
package customers

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/str"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/content"
	"app/customers"
	"app/engine/look"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

type summary struct {
	ULID       string  `json:"ulid"`
	Name       string  `json:"name"`
	Code       *string `json:"code"`
	ArchivedAt *string `json:"archivedAt"`
	// Brand is how its people see the product: the one of the organization with this one over it.
	Brand  *models.BrandSummary `json:"brand"`
	Counts counts               `json:"counts"`
	Team   []person             `json:"team"`
	People []person             `json:"people"`
	// Waiting is how many deliveries stopped when it was archived, and nobody turned on again.
	Waiting   int     `json:"waiting"`
	CreatedAt *string `json:"createdAt"`
}

type counts struct {
	Dashboards  int64 `json:"dashboards"`
	Collections int64 `json:"collections"`
	DataSources int64 `json:"dataSources"`
}

type person struct {
	ULID  string `json:"ulid"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type full struct {
	summary
	// What it has of its own. The rest is of the organization.
	Own struct {
		Accent   string `json:"accent"`
		Logo     string `json:"logo"` // the ulid
		LogoDark string `json:"logoDark"`
	} `json:"own"`
	// Downloads is whether its people may take results out in files.
	Downloads   bool             `json:"downloads"`
	Collections []customers.Name `json:"collections"`
	DataSources []customers.Name `json:"dataSources"`
	Paused      []paused         `json:"paused"`
}

type paused struct {
	models.Pause
	Name string `json:"name"`
}

// Index has the ones that the member works for, or all of them for administrators.
func Index(r *web.Request) *web.Response {
	found, err := customers.Visible(r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, _, err := summaries(r, found...)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func Show(r *web.Request) *web.Response {
	c, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, c, api.OK)
}

func Store(r *web.Request) *web.Response {
	data, err := read(r, "required")
	if err != nil {
		return web.Fail(err)
	}
	c := &models.Customer{Name: data.String("name"), Code: written(data, "code")}
	brand, err := dressed(r, models.Brand{}, data)
	if err != nil {
		return web.Fail(err)
	}
	if c.BrandText, err = brand.Text(); err != nil {
		return web.Fail(err)
	}
	if err := customers.Create(r, c); err != nil {
		return web.Fail(err)
	}

	return show(r, c, api.Created)
}

// Update changes only what was sent.
func Update(r *web.Request) *web.Response {
	c, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := read(r, "sometimes", input.F("downloads", "sometimes|boolean"))
	if err != nil {
		return web.Fail(err)
	}
	name := c.Name
	if data.Has("name") {
		name = data.String("name")
	}
	code := c.Code
	if data.Has("code") {
		code = written(data, "code")
	}
	brand, err := dressed(r, c.Brand(), data)
	if err != nil {
		return web.Fail(err)
	}
	groups, err := customers.Groups(r, []int64{c.ID})
	if err != nil {
		return web.Fail(err)
	}
	downloads := !groups[c.ID][models.People].BlocksDownloads
	if data.Has("downloads") {
		downloads = data.Bool("downloads")
	}
	if err := customers.Change(r, c, name, code, brand, downloads); err != nil {
		return web.Fail(err)
	}

	return show(r, c, api.OK)
}

func Destroy(r *web.Request) *web.Response {
	c, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := customers.Delete(r, c); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func Archive(r *web.Request) *web.Response {
	c, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if c.ArchivedAt == nil {
		if err := customers.Archive(r, c); err != nil {
			return web.Fail(err)
		}
	}

	return show(r, c, api.OK)
}

// Reopen answers with what was sent by itself before, for somebody to choose what goes on.
func Reopen(r *web.Request) *web.Response {
	c, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if c.ArchivedAt != nil {
		if err := customers.Reopen(r, c); err != nil {
			return web.Fail(err)
		}
	}

	return show(r, c, api.OK)
}

// Resume turns on the chosen deliveries, and forgets that the others were waiting.
func Resume(r *web.Request) *web.Response {
	c, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("chosen", "present|array|max:1000"), input.F("chosen.*", "string|size:26|distinct"))
	if err != nil {
		return web.Fail(err)
	}
	if c.ArchivedAt != nil {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This customer is archived.",
			map[string][]string{"chosen": {"archived"}}))
	}
	if err := customers.Resume(r, c, data.Strings("chosen")); err != nil {
		return web.Fail(err)
	}

	return show(r, c, api.OK)
}

// UpdateTeam replaces who works for the customer.
func UpdateTeam(r *web.Request) *web.Response {
	c, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("userIds", "present|array|max:1000"), input.F("userIds.*", "string|size:26|distinct"))
	if err != nil {
		return web.Fail(err)
	}
	people, err := permissions.Members(r, data.Strings("userIds"))
	if err != nil {
		return web.Fail(err)
	}
	if err := customers.Staff(r, c, people); err != nil {
		return web.Fail(err)
	}

	return show(r, c, api.OK)
}

func DestroyPerson(r *web.Request) *web.Response {
	c, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := customers.Dismiss(r, c, r.PathValue("userUlid")); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func find(r *web.Request) (*models.Customer, error) {
	found, err := customers.Visible(r).WhereEq("ulid", r.PathValue("ulid")).First(r)
	if db.IsNotFound(err) {
		err = api.NotFound()
	}

	return &found, err
}

func read(r *web.Request, name string, more ...input.Field) (input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, err
	}
	var except *int64
	if ulid := r.PathValue("ulid"); ulid != "" {
		c, err := find(r)
		if err != nil {
			return data, err
		}
		except = &c.ID
	}

	return data.Validate(r, append(more,
		input.F("name", name+"|string|max:100", input.Matching(input.OneLine), tenant.Unique(r, "customers", "name", except)),
		input.F("code", "sometimes|nullable|string|max:120", input.Matching(input.OneLine), oneCode(r, except)),
		input.F("accent", "sometimes|nullable|string", input.Matching(func(text string) bool { return text == "" || look.IsColor(text) })),
		input.F("logo", "sometimes|nullable|string|max:26"),
		input.F("logoDark", "sometimes|nullable|string|max:26"),
	)...)
}

// written is nil for an empty text.
func written(data input.Data, field string) *string {
	if text := strings.TrimSpace(data.String(field)); text != "" {
		return &text
	}

	return nil
}

// oneCode refuses a code that another customer has, however it is written: a database may take
// both for the same, and one would have the rows of the other.
func oneCode(ctx context.Context, except *int64) input.Rule {
	plain := func(text string) string { return strings.ToLower(str.ASCII(strings.TrimSpace(text))) }

	return input.Rule{Name: "unique", Check: func(_ context.Context, value any) (bool, error) {
		text, _ := value.(string)
		if plain(text) == "" {
			return true, nil
		}
		others := tenant.Query[models.Customer](ctx).WhereNotNull("code")
		if except != nil {
			others = others.Where("id", "<>", *except)
		}
		taken, err := others.Pluck[string](ctx, "code")

		return !slices.ContainsFunc(taken, func(other string) bool { return plain(other) == plain(text) }), err
	}}
}

func dressed(ctx context.Context, brand models.Brand, data input.Data) (models.Brand, error) {
	if data.Has("accent") {
		brand.Accent = data.String("accent")
		if _, problems := brand.Colors().Resolve(); problems != nil {
			return brand, appearance.Unreadable(problems)
		}
	}
	for field, file := range map[string]**models.BrandFile{"logo": &brand.Logo, "logoDark": &brand.LogoDark} {
		if !data.Has(field) {
			continue
		}
		var err error
		if *file, err = appearance.File(ctx, field, data.String(field)); err != nil {
			return brand, err
		}
	}

	return brand, nil
}

func show(ctx context.Context, c *models.Customer, answer func(any) *web.Response) *web.Response {
	shown, groups, err := summaries(ctx, *c)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return web.Fail(err)
	}
	collections, err := content.Query[models.Collection](ctx, may).WhereEq("customer_id", c.ID).OrderBy("name").Get(ctx)
	if err != nil {
		return web.Fail(err)
	}
	sources, err := content.Query[models.DataSource](ctx, may).WhereEq("customer_id", c.ID).OrderBy("name").Get(ctx)
	if err != nil {
		return web.Fail(err)
	}
	all := full{
		summary: shown[0], Downloads: !groups[c.ID][models.People].BlocksDownloads,
		Collections: []customers.Name{}, DataSources: []customers.Name{},
	}
	for _, collection := range collections {
		all.Collections = append(all.Collections, customers.Name{ULID: collection.ULID, Name: collection.Name})
	}
	for _, source := range sources {
		all.DataSources = append(all.DataSources, customers.Name{ULID: source.ULID, Name: source.Name})
	}
	own := c.Brand()
	all.Own.Accent = own.Accent
	if own.Logo != nil {
		all.Own.Logo = own.Logo.ULID
	}
	if own.LogoDark != nil {
		all.Own.LogoDark = own.LogoDark.ULID
	}
	if all.Paused, err = waiting(ctx, c); err != nil {
		return web.Fail(err)
	}

	return answer(all)
}

// waiting are the deliveries that stopped with the customer and still exist.
func waiting(ctx context.Context, c *models.Customer) ([]paused, error) {
	ulids := map[string][]string{customers.Alert: {}, customers.Outlet: {}, customers.Subscription: {}}
	for _, pause := range c.Paused.V {
		ulids[pause.Kind] = append(ulids[pause.Kind], pause.ULID)
	}
	organization := tenant.Organization(ctx).ID
	names := map[string]string{}
	for kind, query := range map[string]*db.Query{
		customers.Alert:        db.Table("widget_alerts as d").Join("widgets as x", "x.id", "=", "d.widget_id"),
		customers.Outlet:       db.Table("widget_outlets as d").Join("widgets as x", "x.id", "=", "d.widget_id"),
		customers.Subscription: db.Table("dashboard_subscriptions as d").Join("dashboards as x", "x.id", "=", "d.dashboard_id"),
	} {
		rows, err := query.WhereEq("d.organization_id", organization).WhereIn("d.ulid", ulids[kind]).WhereNull("x.deleted_at").
			Select("d.ulid", "x.name").Get[customers.Name](ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			names[row.ULID] = row.Name
		}
	}
	shown := []paused{}
	for _, pause := range c.Paused.V {
		if name, there := names[pause.ULID]; there {
			shown = append(shown, paused{pause, name})
		}
	}

	return shown, nil
}

func summaries(ctx context.Context, found ...models.Customer) ([]summary, map[int64]map[string]*models.AccessGroup, error) {
	ids := make([]int64, len(found))
	for i := range found {
		ids[i] = found[i].ID
	}
	groups, err := customers.Groups(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	counted, err := count(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	shown := make([]summary, len(found))
	for i := range found {
		c := &found[i]
		shown[i] = summary{
			ULID: c.ULID, Name: c.Name, Code: c.Code, ArchivedAt: api.Time(c.ArchivedAt), Brand: appearance.Brand(ctx, c).Summary(),
			Team: people(groups[c.ID][models.Team]), People: people(groups[c.ID][models.People]),
			Waiting: len(c.Paused.V), CreatedAt: api.Time(&c.CreatedAt),
		}
		if of := counted[c.ID]; of != nil {
			shown[i].Counts = *of
		}
	}

	return shown, groups, nil
}

func people(group *models.AccessGroup) []person {
	shown := []person{}
	if group == nil {
		return shown
	}
	for _, user := range group.Members {
		shown = append(shown, person{user.ULID, user.Name, user.Email})
	}

	return shown
}

// count is of what the member sees.
func count(ctx context.Context, ids []int64) (map[int64]*counts, error) {
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}
	counted := map[int64]*counts{}
	for _, id := range ids {
		counted[id] = &counts{}
	}
	collections, err := content.Query[models.Collection](ctx, may).WhereIn("customer_id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	owner, inside := map[int64]int64{}, []int64{}
	for _, collection := range collections {
		counted[*collection.CustomerID].Collections++
		owner[collection.ID], inside = *collection.CustomerID, append(inside, collection.ID)
	}
	dashboards, err := content.Query[models.Dashboard](ctx, may).WhereIn("collection_id", inside).Pluck[int64](ctx, "collection_id")
	if err != nil {
		return nil, err
	}
	for _, collection := range dashboards {
		counted[owner[collection]].Dashboards++
	}
	sources, err := content.Query[models.DataSource](ctx, may).WhereIn("customer_id", ids).Pluck[int64](ctx, "customer_id")
	for _, customer := range sources {
		counted[customer].DataSources++
	}

	return counted, err
}
