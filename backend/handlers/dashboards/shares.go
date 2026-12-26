package dashboards

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/input"
	"app/models"
	"app/tenant"
)

type sharing struct {
	OrgShare     bool           `json:"orgShare"`
	EmbedOrigins jsontext.Value `json:"embedOrigins"`
	Shares       []share        `json:"shares"`
}

type share struct {
	ULID           string           `json:"ulid"`
	Mode           models.ShareMode `json:"mode"`
	AllowedOrigins jsontext.Value   `json:"allowedOrigins"`
	AllowParams    jsontext.Value   `json:"allowParams"`
	ExpiresAt      *string          `json:"expiresAt"`
	CreatedAt      *string          `json:"createdAt"`
}

// Browsers say where a page is from like this, with nothing after the host.
var origin = regexp.MustCompile(`(?i)^(\*|https?://[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:\d{1,5})?)$`)

// SiteFields are the sites that may embed something.
func SiteFields(presence string) []input.Field {
	return []input.Field{
		input.F("embedOrigins", presence+"|array|max:20"),
		input.F("embedOrigins.*", "string|max:255", input.Matching(origin.MatchString)),
	}
}

// SitesOf are the ones that were sent, each of them once.
func SitesOf(data input.Data) []string {
	sent := data.Strings("embedOrigins")
	for i := range sent {
		sent[i] = strings.ToLower(sent[i])
	}

	return distinct(sent)
}

func ShowShare(r *web.Request) *web.Response {
	board, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return shares(r, board)
}

func UpdateShare(r *web.Request) *web.Response {
	board, _, err := editable(r)
	if err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r, append(SiteFields("sometimes"), input.F("orgShare", "sometimes|boolean"))...)
	if err != nil {
		return web.Fail(err)
	}

	err = db.Transaction(r, func(ctx context.Context) error {
		// Two at once would make two of the same.
		if _, err := tenant.Query[models.Dashboard](ctx).WhereEq("id", board.ID).LockForUpdate().First(ctx); err != nil {
			return err
		}
		if data.Has("orgShare") {
			if err := open(ctx, board, models.OrganizationShare, data.Bool("orgShare")); err != nil {
				return err
			}
		}
		details := audit.Details{}
		if data.Has("orgShare") {
			details["organization"] = data.Bool("orgShare")
		}
		if data.Has("embedOrigins") {
			details["origins"] = data.Strings("embedOrigins")
		}
		if err := audit.Record(ctx, models.ShareChanged, audit.OfDashboard(board), details); err != nil {
			return err
		}
		if !data.Has("embedOrigins") {
			return nil
		}
		if err := open(ctx, board, models.EmbedShare, true); err != nil {
			return err
		}
		var origins *string
		if sites := SitesOf(data); len(sites) > 0 {
			stored, err := json.Marshal(sites)
			if err != nil {
				return err
			}
			origins = new(string(stored))
		}
		embed, err := sharesOf(board).WhereEq("mode", models.EmbedShare).First(ctx)
		if err != nil {
			return err
		}

		return model.Update(ctx, &embed, db.Values{"allowed_origins": origins})
	})
	if err != nil {
		return web.Fail(err)
	}

	return shares(r, board)
}

func sharesOf(board *models.Dashboard) *model.Builder[models.DashboardShare] {
	return model.Query[models.DashboardShare]().WhereEq("dashboard_id", board.ID)
}

// open adds or takes away one way of sharing.
func open(ctx context.Context, board *models.Dashboard, mode models.ShareMode, on bool) error {
	existing := sharesOf(board).WhereEq("mode", mode)
	if !on {
		_, err := existing.Delete(ctx)

		return err
	}
	if exists, err := existing.Exists(ctx); err != nil || exists {
		return err
	}

	return model.Create(ctx, &models.DashboardShare{DashboardID: board.ID, Mode: mode, CreatedBy: tenant.Author(ctx)})
}

func shares(ctx context.Context, board *models.Dashboard) *web.Response {
	found, err := sharesOf(board).OrderBy("mode").Get(ctx)
	if err != nil {
		return web.Fail(err)
	}
	list := func(stored *string) jsontext.Value {
		if stored == nil {
			return jsontext.Value("[]")
		}

		return jsontext.Value(*stored)
	}
	shown := sharing{EmbedOrigins: list(nil)}
	for _, s := range found {
		shown.Shares = append(shown.Shares, share{
			ULID: s.ULID, Mode: s.Mode, AllowedOrigins: list(s.AllowedOrigins), AllowParams: list(s.AllowParams),
			ExpiresAt: api.Time(s.ExpiresAt), CreatedAt: api.Time(&s.CreatedAt),
		})
		switch s.Mode {
		case models.OrganizationShare:
			shown.OrgShare = true
		case models.EmbedShare:
			shown.EmbedOrigins = list(s.AllowedOrigins)
		}
	}

	return api.OK(shown)
}
