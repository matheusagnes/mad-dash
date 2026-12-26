package dashboards

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/audit"
	"app/boards"
	"app/content"
	"app/customers"
	"app/doors"
	"app/input"
	"app/models"
	"app/outside"
	"app/permissions"
	"app/services"
	"app/tenant"
	"app/timelines"
)

// PublicLink is what the studio shows of one, to a dashboard or to a timeline.
type PublicLink struct {
	Token string `json:"token"`
	URL   string `json:"url"`
	// Widget is the only card that it opens, or null for the whole dashboard.
	Widget      *string `json:"widget"`
	Enabled     bool    `json:"enabled"`
	AI          bool    `json:"ai"`
	Downloads   bool    `json:"downloads"`
	Goals       bool    `json:"goals"`
	HasPassword bool    `json:"hasPassword"`
	// LastDay is the last one in which it works, or null. Over tells that it passed.
	LastDay       *string `json:"lastDay"`
	Over          bool    `json:"over"`
	Visits        int64   `json:"visits"`
	LastVisitedAt *string `json:"lastVisitedAt"`
	CreatedAt     *string `json:"createdAt"`
	RevokedAt     *string `json:"revokedAt"`
	// Numbers tells whether the events of a timeline show theirs.
	Numbers *bool `json:"numbers,omitzero"`
	// Customer is who it is for.
	Customer *customers.Name `json:"customer,omitzero"`
}

// ShownLink describes a link.
func ShownLink(ctx context.Context, link *models.PublicLink) (*PublicLink, error) {
	today, err := doors.Day(ctx)
	if err != nil {
		return nil, err
	}
	names, err := customers.Names(ctx, []*int64{link.CustomerID})
	var customer *customers.Name
	if link.CustomerID != nil {
		customer = names[*link.CustomerID]
	}

	path := "/p/"
	var numbers *bool
	if link.TimelineID != nil {
		path, numbers = "/p/timeline/", &link.NumbersShown
	}

	return &PublicLink{
		Token: link.Token, URL: services.From(ctx).Settings.StudioURL + path + link.Token, Widget: link.WidgetULID, Numbers: numbers,
		Enabled: link.Enabled, AI: link.AIEnabled, Downloads: link.DownloadsEnabled, Goals: link.GoalsShown, HasPassword: link.Password != nil,
		LastDay: link.LastDay, Over: link.LastDay != nil && *link.LastDay < today,
		Visits: link.Visits, LastVisitedAt: api.Time(link.LastVisitedAt), CreatedAt: api.Time(&link.CreatedAt), RevokedAt: api.Time(link.RevokedAt),
		Customer: customer,
	}, err
}

// ShowLink answers null when there is no link to the whole dashboard.
func ShowLink(r *web.Request) *web.Response {
	board, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	to, err := outside.AudienceOf(r, board.CollectionID, r.URL.Query().Get(customers.Field))
	if err != nil {
		return web.Fail(err)
	}
	link, err := outside.Link(r, board, "", to)
	if err != nil {
		return web.Fail(err)
	}
	if link == nil {
		return api.OK(nil)
	}
	if err := outside.MayLeave(r, board, ""); err != nil {
		return web.Fail(err)
	}
	shown, err := ShownLink(r, link)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

// IndexLinks has the link to the dashboard and the ones to its cards. One that opens nothing,
// because of the rules of data access or of what was published after it, says so and has no
// address: who may see the dashboard may not know what it was.
func IndexLinks(r *web.Request) *web.Response {
	board, _, err := editable(r)
	if err != nil {
		return web.Fail(err)
	}
	links, err := outside.Links(r, board)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := ListedLinks(r, links, func(link *models.PublicLink) (outside.Standing, error) { return outside.Stands(r, board, link) })
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

// ListedLink is a link with whether it opens something.
type ListedLink struct {
	*PublicLink
	Closed bool `json:"closed"`
	// Waits: it is closed because it has something of another customer, until somebody saves it.
	Waits bool `json:"waits"`
}

// ListedLinks leaves out the address of the ones that open nothing.
func ListedLinks(ctx context.Context, links []models.PublicLink, stands func(*models.PublicLink) (outside.Standing, error)) ([]ListedLink, error) {
	shown := make([]ListedLink, len(links))
	for i := range links {
		link, err := ShownLink(ctx, &links[i])
		if err != nil {
			return nil, err
		}
		now, err := stands(&links[i])
		if err != nil {
			return nil, err
		}
		if shown[i] = (ListedLink{link, now.Closed, now.Waits}); shown[i].Closed {
			link.Token, link.URL = "", ""
		}
	}

	return shown, nil
}

// StoreLink makes the link, or changes the one there is.
func StoreLink(r *web.Request) *web.Response {
	data, _, err := read(r, append(LinkFields(),
		input.F("widget", "sometimes|nullable|string|size:26"),
		input.F("ai", "sometimes|boolean"), input.F("downloads", "sometimes|boolean"), input.F("goals", "sometimes|boolean"),
	)...)
	if err != nil {
		return web.Fail(err)
	}
	document, err := offered(r, data.String("widget"))
	if err != nil {
		return web.Fail(err)
	}
	terms, err := TermsOf(r, data, document.Dashboard.CollectionID)
	if err != nil {
		return web.Fail(err)
	}
	if data.Has("ai") {
		terms.AI = new(data.Bool("ai"))
	}
	if data.Has("goals") {
		terms.Goals = new(data.Bool("goals"))
	}
	if terms.Downloads, err = downloadable(r, data); err != nil {
		return web.Fail(err)
	}
	link, created, err := outside.Publicize(r, document, terms)

	return SavedLink(r, link, created, err)
}

// LinkFields are the terms that every link has.
func LinkFields() []input.Field {
	return []input.Field{
		input.F(customers.Field, "sometimes|nullable|string|max:26"),
		input.F("password", "sometimes|nullable|string|min:6", input.Matching(fits)),
		input.F("lastDay", "sometimes|nullable|string", input.Matching(isDay)),
	}
}

// TermsOf reads them, for a link to something in a collection.
func TermsOf(ctx context.Context, data input.Data, collection *int64) (terms outside.LinkTerms, err error) {
	if terms.For, err = outside.AudienceOf(ctx, collection, data.String(customers.Field)); err != nil {
		return terms, err
	}
	if data.Has("password") {
		terms.Password = new(data.String("password"))
	}
	if data.Has("lastDay") {
		today, err := doors.Day(ctx)
		if err != nil {
			return terms, err
		}
		day := data.String("lastDay")
		if day != "" && day < today {
			return terms, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The last day has already passed.",
				map[string][]string{"lastDay": {"after_or_equal"}})
		}
		terms.LastDay = &day
	}

	return terms, nil
}

// SavedLink is the answer to who made or changed a link.
func SavedLink(ctx context.Context, link *models.PublicLink, created bool, err error) *web.Response {
	if err != nil {
		return web.Fail(err)
	}
	shown, err := ShownLink(ctx, link)
	if err != nil {
		return web.Fail(err)
	}
	if created {
		return api.Created(shown)
	}

	return api.OK(shown)
}

// fits tells whether a password may be hashed: hash.Make refuses a longer one.
func fits(password string) bool { return len(password) <= hash.MaxBytes }

func isDay(text string) bool {
	_, err := time.Parse(time.DateOnly, text)

	return err == nil
}

// DestroyLink ends the link to the dashboard, or the one to the card in the query.
func DestroyLink(r *web.Request) *web.Response {
	board, _, err := editable(r)
	if err != nil {
		return web.Fail(err)
	}
	to, err := outside.AudienceOf(r, board.CollectionID, r.URL.Query().Get(customers.Field))
	if err != nil {
		return web.Fail(err)
	}
	if err := outside.Withdraw(r, board, r.URL.Query().Get("widget"), to); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// offered is what is published of a dashboard, or of the card of it that has the ULID, when
// the member may show it outside.
func offered(r *web.Request, card string) (*boards.Document, error) {
	board, may, err := editable(r)
	if err != nil {
		return nil, err
	}

	return outside.Offer(r, may, board, card)
}

// downloadable is what was asked about downloads, or nil. Whoever may not download does not
// open it to others either, and a new way in that they make is born without it.
func downloadable(r *web.Request, data input.Data) (*bool, error) {
	if data.Has("downloads") && !data.Bool("downloads") {
		return new(false), nil
	}
	may, err := permissions.MayDownload(r)
	switch {
	case err != nil:
		return nil, err
	case data.Has("downloads") && !may:
		return nil, permissions.NoDownloads()
	case data.Has("downloads"):
		return new(true), nil
	}

	return nil, nil
}

var parameter = regexp.MustCompile(`\A[A-Za-z_][A-Za-z0-9_]*\z`)

// StoreToken is what the server of a customer calls before it shows a dashboard to
// somebody.
func StoreToken(r *web.Request) *web.Response {
	data, _, err := read(r,
		input.F("widget", "sometimes|nullable|string|size:26"),
		input.F("ttl", "sometimes|integer|min:60"),
		// Whose databases it reads, where each customer has its own.
		input.F(customers.Field, "sometimes|nullable|string|max:26"),
		input.F("subject", "sometimes|nullable|string|max:255"),
		input.F("params", "sometimes|array|max:20"),
		input.F("allow", "sometimes|array|max:20"),
		input.F("allow.*", "string|max:64", input.Matching(parameter.MatchString)),
		input.F("latest", "sometimes|boolean"),
		input.F("ai", "sometimes|boolean"),
		input.F("downloads", "sometimes|boolean"),
		input.F("goals", "sometimes|boolean"),
		input.F("writes", "sometimes|array|list|max:20"),
		input.F("writes.*", "string|size:26"),
		input.F("can", "sometimes|array|list"),
		input.F("can.*", "string|distinct", input.In(outside.Abilities...)),
		// The name of one. Any other is the one of the dashboard.
		input.F("theme", "sometimes|nullable|string|max:60"),
	)
	if err != nil {
		return web.Fail(err)
	}
	document, err := offered(r, data.String("widget"))
	if err != nil {
		return web.Fail(err)
	}
	terms := outside.Terms{
		Subject: data.StringOrNil("subject"), Params: data.Map("params"), Allow: distinct(data.Strings("allow")),
		Latest: data.Bool("latest"), AI: data.Bool("ai"), Goals: data.Bool("goals"), Writes: distinct(data.Strings("writes")), Can: distinct(data.Strings("can")),
	}
	if terms.Customer, err = customers.Reader(r, data.String(customers.Field), document.Dashboard.CollectionID); err != nil {
		return web.Fail(err)
	}
	downloads, err := downloadable(r, data)
	if err != nil {
		return web.Fail(err)
	}
	if downloads == nil {
		may, err := permissions.MayDownload(r)
		if err != nil {
			return web.Fail(err)
		}
		downloads = &may
	}
	terms.Downloads = *downloads
	theme, err := appearance.Named(r, data.String("theme"))
	if err != nil {
		return web.Fail(err)
	}
	if theme != nil {
		terms.ThemeID = &theme.ID
	}
	terms.TTL = LifeOf(r, data)
	token, err := outside.Issue(r, document, terms)
	if err != nil {
		return web.Fail(err)
	}

	var others []string
	if len(terms.Params) > 0 {
		if others, err = document.ReadsOthers(); err != nil {
			return web.Fail(err)
		}
	}

	return api.Created(struct {
		*outside.Token
		Docs string `json:"docsUrl"`
		// ReadsOthers are cards with sources that the locked values say nothing about.
		ReadsOthers []string `json:"readsOthers,omitzero"`
	}{token, "/docs/embedding.md", others})
}

// LifeOf is how long a token was asked to last, or zero for the usual.
func LifeOf(ctx context.Context, data input.Data) time.Duration {
	ttl := data.IntOrNil("ttl")
	if ttl == nil {
		return 0
	}

	return time.Duration(min(*ttl, int64(services.From(ctx).Settings.Embed.MaxTTL/time.Second))) * time.Second
}

// IndexTokens are the ones that work, of the dashboards and the timelines that the member may know
// of. The tokens themselves are not stored, so they are not here.
func IndexTokens(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r, input.F("perPage", "sometimes|integer|between:1,100"),
		input.F("dash", "sometimes|nullable|string|max:26"), input.F("timeline", "sometimes|nullable|string|max:26")) // only the ones of it
	if err != nil {
		return web.Fail(err)
	}
	size := 25
	if n := data.IntOrNil("perPage"); n != nil {
		size = int(*n)
	}
	ofBoards, ofTimelines := content.Query[models.Dashboard](r, may), timelines.Query(r, may)
	found := customers.Known(r, tenant.Query[models.EmbedToken](r).With("dashboard", "timeline", "version"))
	switch board, timeline := data.String("dash"), data.String("timeline"); {
	case board != "":
		found = found.WhereIn("dashboard_id", ofBoards.WhereEq("ulid", board).Select("id"))
	case timeline != "":
		found = found.WhereIn("timeline_id", ofTimelines.WhereEq("ulid", timeline).Select("id"))
	default:
		found = found.WhereGroup(func(q *model.Builder[models.EmbedToken]) *model.Builder[models.EmbedToken] {
			return q.WhereIn("dashboard_id", ofBoards.Select("id")).
				OrWhereGroup(func(q *model.Builder[models.EmbedToken]) *model.Builder[models.EmbedToken] {
					return q.WhereIn("timeline_id", ofTimelines.Select("id"))
				})
		})
	}
	page, err := found.WhereNull("revoked_at").Where("expires_at", ">", date.Now(r)).OrderByDesc("id").Paginate(r, r.Page(size))
	if err != nil {
		return web.Fail(err)
	}

	type named struct {
		ULID string `json:"ulid"`
		Name string `json:"name"`
	}
	type token struct {
		JTI        string          `json:"jti"`
		Dashboard  *named          `json:"dashboard"` // nil for a token of a timeline
		Timeline   *named          `json:"timeline,omitzero"`
		Customer   *customers.Name `json:"customer,omitzero"`
		Widget     *string         `json:"widget"`  // the only card that it opens
		Version    *int64          `json:"version"` // nil follows what is published
		Subject    *string         `json:"subject"`
		Params     jsontext.Value  `json:"params"`
		Allow      jsontext.Value  `json:"allow"`
		AI         bool            `json:"ai"`
		Downloads  bool            `json:"downloads"`
		Goals      bool            `json:"goals"`
		Numbers    *bool           `json:"numbers,omitzero"` // of the events of a timeline
		Can        []string        `json:"can"`
		ExpiresAt  *string         `json:"expiresAt"`
		LastUsedAt *string         `json:"lastUsedAt"`
		CreatedAt  *string         `json:"createdAt"`
	}
	of := make([]*int64, len(page.Items()))
	for i, row := range page.Items() {
		of[i] = row.CustomerID
	}
	names, err := customers.Names(r, of)
	if err != nil {
		return web.Fail(err)
	}
	shown := []token{}
	for _, row := range page.Items() {
		one := token{
			JTI: row.JTI, Widget: row.WidgetULID, Subject: row.Subject,
			Params: jsontext.Value(row.Params), Allow: jsontext.Value(row.Allow), AI: row.AIEnabled, Downloads: row.DownloadsEnabled, Goals: row.GoalsShown, Can: []string{},
			ExpiresAt: api.Time(&row.ExpiresAt), LastUsedAt: api.Time(row.LastUsedAt), CreatedAt: api.Time(&row.CreatedAt),
		}
		if row.Timeline != nil {
			one.Timeline, one.Numbers = &named{row.Timeline.ULID, row.Timeline.Name}, &row.NumbersShown
		} else {
			one.Dashboard = &named{row.Dashboard.ULID, row.Dashboard.Name}
		}
		if row.Can != nil {
			one.Can = row.Can.V
		}
		if row.Version != nil {
			one.Version = &row.Version.Version
		}
		if row.CustomerID != nil {
			one.Customer = names[*row.CustomerID]
		}
		shown = append(shown, one)
	}

	return api.Page(page, shown)
}

// DestroyToken takes effect in the next request that uses it.
func DestroyToken(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	token, err := customers.Known(r, tenant.Query[models.EmbedToken](r)).WhereEq("jti", r.PathValue("jti")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	of, err := mayRevoke(r, may, &token)
	if err != nil {
		return web.Fail(err)
	}
	err = audit.Change(r, models.TokenRevoked, of, audit.Details{"token": token.JTI}, func(ctx context.Context) error {
		_, err := tenant.Query[models.EmbedToken](ctx).WhereEq("id", token.ID).WhereNull("revoked_at").
			Update(ctx, db.Values{"revoked_at": date.Now(ctx)})

		return err
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// mayRevoke is what a token opens, for who may change it. One in the trash counts, because the
// token would work again when it came back.
func mayRevoke(ctx context.Context, may *permissions.Permissions, token *models.EmbedToken) (audit.Subject, error) {
	if token.TimelineID != nil {
		t, err := tenant.WithTrash[models.Timeline](ctx).WhereEq("id", *token.TimelineID).With("dashboard").With("dataset").First(ctx)
		if err == nil && !timelines.Sees(may, &t) {
			err = api.NotFound()
		}
		if err == nil {
			err = timelines.MustEdit(may, &t)
		}

		return audit.OfTimeline(&t), err
	}
	board, err := tenant.WithTrash[models.Dashboard](ctx).WhereEq("id", *token.DashboardID).First(ctx)
	if err != nil {
		return audit.Subject{}, err
	}
	place := permissions.Place{Collection: board.CollectionID}
	if !may.SeeContent(place) {
		return audit.Subject{}, api.NotFound()
	}

	return audit.OfDashboard(&board), may.MustEditContent(place)
}

// integration is which cards take each parameter that a customer can be told apart by. It
// says that they declare it, and not that they use it well.
type integration struct {
	Version    int64      `json:"version"`
	Widgets    []taker    `json:"widgets"`
	Parameters []coverage `json:"parameters"`
}

type taker struct {
	ULID       string   `json:"ulid"`
	Name       string   `json:"name"`
	Parameters []string `json:"parameters"`
}

type coverage struct {
	Name     string   `json:"name"`
	Complete bool     `json:"complete"`
	Missing  []string `json:"missing"` // names of cards
}

func ShowIntegration(r *web.Request) *web.Response {
	document, err := offered(r, "")
	if err != nil {
		return web.Fail(err)
	}
	report, err := inspect(document)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(report)
}

func inspect(document *boards.Document) (*integration, error) {
	published := document.Published()
	texts, err := document.TextParams()
	if err != nil {
		return nil, err
	}
	report := &integration{Version: published.Number, Widgets: []taker{}, Parameters: []coverage{}}
	var names []string
	for _, w := range published.Widgets {
		report.Widgets = append(report.Widgets, taker{w.ULID, w.Name, append([]string{}, texts[w.ULID]...)})
		names = append(names, texts[w.ULID]...)
	}
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		one := coverage{Name: name, Missing: []string{}}
		for _, w := range report.Widgets {
			if !slices.Contains(w.Parameters, name) {
				one.Missing = append(one.Missing, w.Name)
			}
		}
		one.Complete = len(one.Missing) == 0
		report.Parameters = append(report.Parameters, one)
	}

	return report, nil
}

// StorePreview makes two short tokens, to compare what two customers would see.
func StorePreview(r *web.Request) *web.Response {
	const lasts = 5 * time.Minute

	document, err := offered(r, "")
	if err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r,
		input.F("parameter", "required|string|max:64"),
		input.F("values", "required|array|size:2"),
		input.F("values.*", "required|string|max:255|distinct:strict"),
		input.F("version", "required|integer"),
	)
	if err != nil {
		return web.Fail(err)
	}
	report, err := inspect(document)
	if err != nil {
		return web.Fail(err)
	}
	name := data.String("parameter")
	reviewed := *data.IntOrNil("version") == report.Version &&
		slices.ContainsFunc(report.Parameters, func(p coverage) bool { return p.Name == name && p.Complete })
	if !reviewed {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "Review the published parameter coverage again.",
			map[string][]string{"parameter": {"not_covered"}}))
	}

	sessions := make([]*outside.Token, 2)
	err = db.Transaction(r, func(ctx context.Context) error {
		for i, value := range data.Strings("values") {
			sessions[i], err = outside.Issue(ctx, document, outside.Terms{
				TTL: lasts, Subject: new(fmt.Sprintf("integration-preview:%d", i+1)), Params: map[string]any{name: value},
			})
			if err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(map[string]any{"version": report.Version, "sessions": sessions})
}
