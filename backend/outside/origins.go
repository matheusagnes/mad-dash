package outside

import (
	"context"
	"encoding/json/v2"
	"regexp"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
	"app/tenant"
)

// Origin is an address as the settings have it: a browser sends it in lower case and with
// nothing after the host.
func Origin(header string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(header)), "/")
}

// Welcomes tells whether the pages of an origin may read what the visit is to. The list of the
// dashboard or of the timeline, when it has one, is instead of the one of the installation.
func (v *Visit) Welcomes(ctx context.Context, origin string) (bool, error) {
	origins, err := v.origins(ctx)
	if err != nil {
		return false, err
	}
	if len(origins) == 0 {
		origins = services.From(ctx).Settings.Embed.Origins
	}

	return listed(origins, origin), nil
}

// origins are the ones that somebody chose for what the visit is to.
func (v *Visit) origins(ctx context.Context) ([]string, error) {
	if v.Timeline != nil {
		if v.Timeline.EmbedOrigins == nil {
			return nil, nil
		}

		return v.Timeline.EmbedOrigins.V, nil
	}
	shares, err := model.Query[models.DashboardShare]().WhereEq("mode", models.EmbedShare).
		WhereEq("dashboard_id", v.Dashboard.ID).WhereNotNull("allowed_origins").Pluck[string](ctx, "allowed_origins")
	if err != nil {
		return nil, err
	}
	var origins []string
	for _, stored := range shares {
		var more []string
		if err := json.Unmarshal([]byte(stored), &more); err != nil {
			return nil, err
		}
		origins = append(origins, more...)
	}

	return origins, nil
}

// Known tells whether any dashboard or timeline may be read by the pages of an origin. A browser asks
// before it sends the token, so it is not known yet which dashboard this is about; what it
// answers opens nothing, because Welcomes decides who reads.
func Known(ctx context.Context, origin string) (bool, error) {
	if listed(services.From(ctx).Settings.Embed.Origins, origin) {
		return true, nil
	}
	if !address.MatchString(origin) {
		return false, nil
	}
	const names, sites = "CAST(allowed_origins AS TEXT) LIKE ?", "embed_origins_json LIKE ?"
	this, every := `%"`+origin+`"%`, `%"*"%`
	known, err := db.Table("dashboard_shares").WhereEq("mode", models.EmbedShare).WhereRaw(names+" OR "+names, this, every).Exists(ctx)
	if err != nil || known {
		return known, err
	}

	return tenant.Unscoped[models.Timeline]("the site is not told which one").WhereRaw(sites+" OR "+sites, this, every).Exists(ctx)
}

// Hosts are the sites whose pages may show the ones for visitors: the ones of the installation,
// and the one that says that it does when some dashboard may be read there. The browser checks
// where the page really is, so lying about it opens nothing.
func Hosts(ctx context.Context, origin string) ([]string, error) {
	var hosts []string
	for _, allowed := range services.From(ctx).Settings.Embed.Origins {
		if allowed == "*" {
			return []string{"*"}, nil
		}
		if allowed = Origin(allowed); address.MatchString(allowed) {
			hosts = append(hosts, allowed)
		}
	}
	if origin = Origin(origin); !address.MatchString(origin) || slices.Contains(hosts, origin) {
		return hosts, nil
	}
	known, err := Known(ctx, origin)
	if known {
		hosts = append(hosts, origin)
	}

	return hosts, err
}

// address has nothing that means something else in a pattern.
var address = regexp.MustCompile(`\Ahttps?://[a-z0-9.-]+(:\d+)?\z`)

func listed(origins []string, origin string) bool {
	return slices.ContainsFunc(origins, func(allowed string) bool { return allowed == "*" || Origin(allowed) == origin })
}
