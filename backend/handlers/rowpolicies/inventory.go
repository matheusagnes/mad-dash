package rowpolicies

import (
	"context"
	"maps"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/doors"
	enginemodel "app/engine/model"
	"app/engine/ordered"
	"app/engine/widget"
	"app/models"
	"app/outside"
	"app/rowaccess"
	"app/tenant"
)

type inventory struct {
	Enforced    bool          `json:"enforced"`
	GeneratedAt *string       `json:"generatedAt"`
	Connections []*connection `json:"connections"`
	Issues      []issue       `json:"publicationIssues"`
	Unavailable int           `json:"unavailableDestinations"` // of dashboards in the trash
}

type connection struct {
	ULID               string        `json:"ulid"`
	Name               string        `json:"name"`
	Engine             string        `json:"engine"`
	ResourceRestricted bool          `json:"resourceRestricted"`
	Review             string        `json:"review"` // unreviewed, stale, unrestricted, restricted
	Seal               string        `json:"seal"`   // of the settings it has now, to decide about them
	ManagedStorage     bool          `json:"managedStorage"`
	Models             []reader      `json:"models"`
	Analyses           []analysis    `json:"analyses"`
	Publications       []publication `json:"publications"`
}

type reader struct {
	ULID     string   `json:"ulid"`
	Name     string   `json:"name"`
	SQLBased bool     `json:"sqlBased"`
	Tables   []string `json:"tables"`
	// Unreadable is for a model whose tables nobody can tell.
	Unreadable bool `json:"unreadable,omitzero"`
}

type analysis struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type publication struct {
	Dashboard  string `json:"dashboardUlid"`
	Name       string `json:"name"`
	Version    int64  `json:"version"`
	Current    bool   `json:"current"`
	Incomplete bool   `json:"incomplete"`
	usage
	destinations
}

// usage is what one version reads of one connection.
type usage struct {
	Analyses    int      `json:"analyses"`
	SQLAnalyses int      `json:"sqlAnalyses"`
	Tables      []string `json:"tables"`
}

// destinations are the ways that a dashboard leaves the product.
type destinations struct {
	PublicLinks   int `json:"publicLinks"`
	EmbedTokens   int `json:"embedTokens"`
	Subscriptions int `json:"subscriptions"`
}

type issue struct {
	Dashboard string `json:"dashboardUlid"`
	Name      string `json:"name"`
	Version   *int64 `json:"version"`
	Reason    string `json:"reason"`
	destinations
}

// Inventory is what an administrator looks at before protecting the rows of a connection:
// everything that reads it, and where each published dashboard goes. It asks nothing of the
// databases of the customer.
func Inventory(r *web.Request) *web.Response {
	enforced, err := rowaccess.Enforced(r)
	if err != nil {
		return web.Fail(err)
	}
	i := &inspection{
		bySource: map[int64]*connection{}, byULID: map[string]*connection{}, live: map[string]bool{},
		inventory: inventory{Enforced: enforced, GeneratedAt: api.Time(new(date.Now(r))), Connections: []*connection{}, Issues: []issue{}},
	}
	if err := i.readContent(r); err != nil {
		return web.Fail(err)
	}
	if err := i.readPublished(r); err != nil {
		return web.Fail(err)
	}

	return api.OK(i.inventory)
}

type inspection struct {
	inventory
	bySource map[int64]*connection
	byULID   map[string]*connection
	live     map[string]bool // the widgets and models that are not in the trash
}

func (i *inspection) readContent(ctx context.Context) error {
	sources, err := tenant.Query[models.DataSource](ctx).OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	for n := range sources {
		source := &sources[n]
		reviewed, err := rowaccess.Reviewed(source)
		if err != nil {
			return err
		}
		seal, err := sealOf(ctx, source)
		if err != nil {
			tenant.Unreadable(ctx, "options of a data source", source.ID, err) // nothing can be decided about it
		}
		c := &connection{
			Seal: seal, ULID: source.ULID, Name: source.Name, Engine: source.Engine, ResourceRestricted: source.Restricted,
			ManagedStorage: rowaccess.HoldsUploads(ctx, source), Models: []reader{}, Analyses: []analysis{}, Publications: []publication{},
		}
		switch {
		case reviewed && source.RowSecurityEnabled:
			c.Review = "restricted"
		case reviewed:
			c.Review = "unrestricted"
		case source.RowSecurityConnectionHash != nil:
			c.Review = "stale"
		default:
			c.Review = "unreviewed"
		}
		i.bySource[source.ID], i.byULID[source.ULID] = c, c
		i.Connections = append(i.Connections, c)
	}

	datasets, err := tenant.Query[models.Dataset](ctx).OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	sourceOf := map[int64]int64{}
	for _, dataset := range datasets {
		i.live[dataset.ULID], sourceOf[dataset.ID] = true, dataset.DataSourceID
		c := i.bySource[dataset.DataSourceID]
		if c == nil {
			continue
		}
		definition, err := parse([]byte(dataset.Definition))
		if err != nil {
			tenant.Unreadable(ctx, "model", dataset.ID, err)
		}
		c.Models = append(c.Models, reader{dataset.ULID, dataset.Name, definition.IsSQL(), tables(definition), err != nil})
	}

	widgets, err := tenant.Query[models.Widget](ctx).OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	for _, w := range widgets {
		i.live[w.ULID] = true
		source := w.DataSourceID
		if ofModel(widget.Kind(w.Kind)) {
			source = 0
			if w.DatasetID != nil {
				source = sourceOf[*w.DatasetID]
			} else if asks, err := boards.Reads(&w); err == nil && len(asks) > 0 {
				source = w.DataSourceID // it asks a saved question, and no model
			}
		}
		if c := i.bySource[source]; c != nil {
			c.Analyses = append(c.Analyses, analysis{w.ULID, w.Name, w.Kind})
		}
	}

	return nil
}

func ofModel(kind widget.Kind) bool { return kind == widget.Model || kind == widget.Pivot }

func parse(stored []byte) (enginemodel.Definition, error) {
	value, err := ordered.Decode(stored)
	if err != nil {
		return enginemodel.Definition{}, err
	}

	return enginemodel.Parse(value)
}

func tables(definition enginemodel.Definition) []string {
	names := map[string]bool{}
	for _, table := range definition.Tables {
		name := table.Name
		if table.Schema != "" {
			name = table.Schema + "." + name
		}
		names[name] = true
	}

	return append([]string{}, slices.Sorted(maps.Keys(names))...)
}

// readPublished follows what people outside receive: the current version, and the older
// ones that a token still opens. The draft reaches nobody.
func (i *inspection) readPublished(ctx context.Context) error {
	organization := tenant.Organization(ctx).ID
	tokens, err := db.Table("embed_tokens").WhereEq("organization_id", organization).WhereNotNull("dashboard_id").WhereNull("revoked_at").
		WhereGt("expires_at", date.Now(ctx)).Select("dashboard_id", "dashboard_version_id").
		Get[struct {
		DashboardID        int64
		DashboardVersionID *int64
	}](ctx)
	if err != nil {
		return err
	}
	today, err := doors.Day(ctx)
	if err != nil {
		return err
	}
	links, err := db.Table("public_links").WhereEq("organization_id", organization).WhereNotNull("dashboard_id").WhereEq("enabled", true).WhereNull("revoked_at").
		WhereRaw(outside.Lasting, today).Pluck[int64](ctx, "dashboard_id")
	if err != nil {
		return err
	}
	subscriptions, err := db.Table("dashboard_subscriptions").WhereEq("organization_id", organization).WhereEq("enabled", true).
		WhereNull("deleted_at").Pluck[int64](ctx, "dashboard_id")
	if err != nil {
		return err
	}
	dashboards, err := tenant.Query[models.Dashboard](ctx).OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}

	current := map[int64]*destinations{} // by dashboard, the ones that follow what is published
	pinned := map[int64]map[int64]int{}  // tokens, by dashboard and version
	for _, board := range dashboards {
		current[board.ID], pinned[board.ID] = &destinations{}, map[int64]int{}
	}
	count := func(dashboard int64, add func(*destinations)) {
		if to := current[dashboard]; to != nil {
			add(to)
		} else {
			i.Unavailable++
		}
	}
	for _, id := range links {
		count(id, func(to *destinations) { to.PublicLinks++ })
	}
	for _, id := range subscriptions {
		count(id, func(to *destinations) { to.Subscriptions++ })
	}
	for _, token := range tokens {
		count(token.DashboardID, func(to *destinations) {
			if token.DashboardVersionID == nil {
				to.EmbedTokens++
			} else {
				pinned[token.DashboardID][*token.DashboardVersionID]++
			}
		})
	}

	var wanted []int64
	for _, board := range dashboards {
		wanted = slices.AppendSeq(wanted, maps.Keys(pinned[board.ID]))
		if board.PublishedVersionID != nil {
			wanted = append(wanted, *board.PublishedVersionID)
		}
	}
	versions := map[int64][]models.DashboardVersion{}
	if wanted != nil {
		found, err := model.Query[models.DashboardVersion]().WhereIn("id", wanted).OrderBy("version").Get(ctx)
		if err != nil {
			return err
		}
		for _, version := range found {
			versions[version.DashboardID] = append(versions[version.DashboardID], version)
		}
	}
	for n := range dashboards {
		i.follow(ctx, &dashboards[n], versions[dashboards[n].ID], *current[dashboards[n].ID], pinned[dashboards[n].ID])
	}

	return nil
}

func (i *inspection) follow(ctx context.Context, board *models.Dashboard, versions []models.DashboardVersion, current destinations, pinned map[int64]int) {
	report := func(version *int64, reason string, to destinations) {
		i.Issues = append(i.Issues, issue{board.ULID, board.Name, version, reason, to})
	}
	isCurrent := func(id int64) bool { return board.PublishedVersionID != nil && *board.PublishedVersionID == id }
	missing := maps.Clone(pinned)
	if board.PublishedVersionID != nil {
		missing[*board.PublishedVersionID] = pinned[*board.PublishedVersionID]
	}
	published := false
	for _, version := range versions {
		delete(missing, version.ID)
		published = published || isCurrent(version.ID)
	}
	if !published && current != (destinations{}) {
		report(nil, "missing_publication", current)
	}
	for _, id := range slices.Sorted(maps.Keys(missing)) {
		report(nil, "missing_version", destinations{EmbedTokens: missing[id]})
	}

	for n := range versions {
		version := &versions[n]
		to := destinations{}
		if isCurrent(version.ID) {
			to = current
		}
		to.EmbedTokens += pinned[version.ID]
		document, err := boards.At(board, version)
		if err != nil {
			tenant.Unreadable(ctx, "version of a dashboard", version.ID, err)
			report(&version.Version, "unreadable", to)

			continue
		}
		used, complete := i.reads(ctx, document)
		if !complete {
			report(&version.Version, "missing_dependency", to)
		}
		for source, usage := range used {
			c := i.byULID[source]
			c.Publications = append(c.Publications, publication{
				board.ULID, board.Name, version.Version, isCurrent(version.ID), !complete, *usage, to,
			})
		}
	}
}

// reads tells what a version reads of each connection, and whether all that it needs is
// still there.
func (i *inspection) reads(ctx context.Context, document *boards.Document) (used map[string]*usage, complete bool) {
	used, complete = map[string]*usage{}, true
	kept := map[string]bool{}
	for _, frozen := range document.Frozen() {
		kept[frozen.Widget] = true
		complete = complete && i.live[frozen.Widget]
		if frozen.Source == nil || i.byULID[*frozen.Source] == nil {
			complete = false
			continue
		}
		var definition enginemodel.Definition
		if frozen.Definition != nil {
			var err error
			if definition, err = parse(frozen.Definition); err != nil {
				tenant.Unreadable(ctx, "published model in dashboard", document.Dashboard.ID, err)
				complete = false
			}
		}
		if ofModel(frozen.Kind) && (frozen.Dataset == nil && frozen.Feeds == nil ||
			frozen.Dataset != nil && (frozen.Definition == nil || !i.live[*frozen.Dataset])) {
			complete = false
		}
		of := used[*frozen.Source]
		if of == nil {
			of = &usage{}
			used[*frozen.Source] = of
		}
		of.Analyses++
		if frozen.Kind == widget.SQL || definition.IsSQL() {
			of.SQLAnalyses++
		}
		of.Tables = append(of.Tables, tables(definition)...)
		for _, written := range frozen.Feeds {
			read, err := parse(written)
			if err != nil {
				complete = false

				continue
			}
			if read.IsSQL() {
				of.SQLAnalyses++
			}
			of.Tables = append(of.Tables, tables(read)...)
		}
	}
	for _, ulid := range document.Layout.Widgets() {
		complete = complete && kept[ulid]
	}
	for _, of := range used {
		slices.Sort(of.Tables)
		of.Tables = append([]string{}, slices.Compact(of.Tables)...)
	}

	return used, complete
}
