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
)

// Origin is an address as the settings have it: a browser sends it in lower case and with
// nothing after the host.
func Origin(header string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(header)), "/")
}

// Welcomes tells whether the pages of an origin may read the dashboard of the visit. The
// list of the dashboard, when it has one, is instead of the one of the installation.
func (v *Visit) Welcomes(ctx context.Context, origin string) (bool, error) {
	shares, err := model.Query[models.DashboardShare]().WhereEq("mode", models.EmbedShare).
		WhereEq("dashboard_id", v.Dashboard.ID).WhereNotNull("allowed_origins").Pluck[string](ctx, "allowed_origins")
	if err != nil {
		return false, err
	}
	var origins []string
	for _, stored := range shares {
		var more []string
		if err := json.Unmarshal([]byte(stored), &more); err != nil {
			return false, err
		}
		origins = append(origins, more...)
	}
	if len(origins) == 0 {
		origins = services.From(ctx).Settings.Embed.Origins
	}

	return listed(origins, origin), nil
}

// Known tells whether any dashboard may be read by the pages of an origin. A browser asks
// before it sends the token, so it is not known yet which dashboard this is about; what it
// answers opens nothing, because Welcomes decides who reads.
func Known(ctx context.Context, origin string) (bool, error) {
	if listed(services.From(ctx).Settings.Embed.Origins, origin) {
		return true, nil
	}
	if !address.MatchString(origin) {
		return false, nil
	}
	const names = "CAST(allowed_origins AS TEXT) LIKE ?"

	return db.Table("dashboard_shares").WhereEq("mode", models.EmbedShare).
		WhereRaw(names+" OR "+names, `%"`+origin+`"%`, `%"*"%`).Exists(ctx)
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
