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
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/boards"
	"app/content"
	"app/input"
	"app/models"
	"app/outside"
	"app/permissions"
	"app/services"
	"app/tenant"
)

type publicLink struct {
	Token     string  `json:"token"`
	URL       string  `json:"url"`
	Enabled   bool    `json:"enabled"`
	AI        bool    `json:"ai"`
	Downloads bool    `json:"downloads"`
	CreatedAt *string `json:"createdAt"`
	RevokedAt *string `json:"revokedAt"`
}

func shownLink(ctx context.Context, link *models.PublicLink) publicLink {
	return publicLink{
		Token: link.Token, URL: services.From(ctx).Settings.StudioURL + "/p/" + link.Token,
		Enabled: link.Enabled, AI: link.AIEnabled, Downloads: link.DownloadsEnabled, CreatedAt: api.Time(&link.CreatedAt), RevokedAt: api.Time(link.RevokedAt),
	}
}

// ShowLink answers null when there is no link.
func ShowLink(r *web.Request) *web.Response {
	board, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	link, err := outside.Link(r, board)
	if err != nil {
		return web.Fail(err)
	}
	if link == nil {
		return api.OK(nil)
	}
	if err := outside.MayLeave(r, board); err != nil {
		return web.Fail(err)
	}

	return api.OK(shownLink(r, link))
}

// StoreLink makes the link, or finds the one there is.
func StoreLink(r *web.Request) *web.Response {
	document, err := offered(r)
	if err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r, input.F("ai", "sometimes|boolean"), input.F("downloads", "sometimes|boolean"))
	if err != nil {
		return web.Fail(err)
	}
	var ai *bool
	if data.Has("ai") {
		ai = new(data.Bool("ai"))
	}
	downloads, err := downloadable(r, data)
	if err != nil {
		return web.Fail(err)
	}
	if downloads == nil {
		existing, err := outside.Link(r, document.Dashboard)
		if err != nil {
			return web.Fail(err)
		}
		if existing == nil {
			may, err := permissions.MayDownload(r)
			if err != nil {
				return web.Fail(err)
			}
			downloads = &may
		}
	}
	link, created, err := outside.Publicize(r, document.Dashboard, ai, downloads)
	if err != nil {
		return web.Fail(err)
	}
	if created {
		return api.Created(shownLink(r, link))
	}

	return api.OK(shownLink(r, link))
}

func DestroyLink(r *web.Request) *web.Response {
	board, _, err := editable(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := outside.Withdraw(r, board); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// offered is what is published of a dashboard, when the member may show it outside.
func offered(r *web.Request) (*boards.Document, error) {
	board, may, err := editable(r)
	if err != nil {
		return nil, err
	}

	return outside.Offer(r, may, board)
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
	document, err := offered(r)
	if err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r,
		input.F("ttl", "sometimes|integer|min:60"),
		input.F("subject", "sometimes|nullable|string|max:255"),
		input.F("params", "sometimes|array|max:20"),
		input.F("allow", "sometimes|array|max:20"),
		input.F("allow.*", "string|max:64", input.Matching(parameter.MatchString)),
		input.F("latest", "sometimes|boolean"),
		input.F("ai", "sometimes|boolean"),
		input.F("downloads", "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	terms := outside.Terms{
		Subject: data.StringOrNil("subject"), Params: data.Map("params"), Allow: distinct(data.Strings("allow")),
		Latest: data.Bool("latest"), AI: data.Bool("ai"),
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
	if ttl := data.IntOrNil("ttl"); ttl != nil {
		terms.TTL = time.Duration(min(*ttl, int64(services.From(r).Settings.Embed.MaxTTL/time.Second))) * time.Second
	}
	token, err := outside.Issue(r, document, terms)
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(struct {
		*outside.Token
		Docs string `json:"docsUrl"`
	}{token, "/docs/embedding.md"})
}

// IndexTokens are the ones that work, of the dashboards that the member may know of. The
// tokens themselves are not stored, so they are not here.
func IndexTokens(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r, input.F("perPage", "sometimes|integer|between:1,100"))
	if err != nil {
		return web.Fail(err)
	}
	size := 25
	if n := data.IntOrNil("perPage"); n != nil {
		size = int(*n)
	}
	page, err := tenant.Query[models.EmbedToken](r).With("dashboard", "version").
		WhereIn("dashboard_id", content.Query[models.Dashboard](r, may).Select("id")).
		WhereNull("revoked_at").Where("expires_at", ">", date.Now(r)).OrderByDesc("id").Paginate(r, r.Page(size))
	if err != nil {
		return web.Fail(err)
	}

	type named struct {
		ULID string `json:"ulid"`
		Name string `json:"name"`
	}
	type token struct {
		JTI        string         `json:"jti"`
		Dashboard  named          `json:"dashboard"`
		Version    *int64         `json:"version"` // nil follows what is published
		Subject    *string        `json:"subject"`
		Params     jsontext.Value `json:"params"`
		Allow      jsontext.Value `json:"allow"`
		AI         bool           `json:"ai"`
		Downloads  bool           `json:"downloads"`
		ExpiresAt  *string        `json:"expiresAt"`
		LastUsedAt *string        `json:"lastUsedAt"`
		CreatedAt  *string        `json:"createdAt"`
	}
	shown := []token{}
	for _, row := range page.Items() {
		one := token{
			JTI: row.JTI, Dashboard: named{row.Dashboard.ULID, row.Dashboard.Name}, Subject: row.Subject,
			Params: jsontext.Value(row.Params), Allow: jsontext.Value(row.Allow), AI: row.AIEnabled, Downloads: row.DownloadsEnabled,
			ExpiresAt: api.Time(&row.ExpiresAt), LastUsedAt: api.Time(row.LastUsedAt), CreatedAt: api.Time(&row.CreatedAt),
		}
		if row.Version != nil {
			one.Version = &row.Version.Version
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
	token, err := tenant.Query[models.EmbedToken](r).WhereEq("jti", r.PathValue("jti")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	// It would work again if the dashboard came back from the trash.
	board, err := tenant.WithTrash[models.Dashboard](r).WhereEq("id", token.DashboardID).First(r)
	if err != nil {
		return web.Fail(err)
	}
	place := permissions.Place{Collection: board.CollectionID}
	if !may.SeeContent(place) {
		return web.Fail(api.NotFound())
	}
	if err := may.MustEditContent(place); err != nil {
		return web.Fail(err)
	}
	err = audit.Change(r, models.TokenRevoked, audit.OfDashboard(&board), audit.Details{"token": token.JTI}, func(ctx context.Context) error {
		_, err := tenant.Query[models.EmbedToken](ctx).WhereEq("id", token.ID).WhereNull("revoked_at").
			Update(ctx, db.Values{"revoked_at": date.Now(ctx)})

		return err
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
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
	document, err := offered(r)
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

	document, err := offered(r)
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
