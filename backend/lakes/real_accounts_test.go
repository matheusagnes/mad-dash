package lakes_test

import (
	"context"
	"testing"

	"go.laravel.com/model"

	"app/lakes"
	"app/models"
	"app/tenant"
)

// Two accounts of one service, with the same keys, in a table that has both.
func TestEachAccountHasItsOwnRowsInTheLake(t *testing.T) {
	for _, d := range databases(t) {
		t.Run(d.name, func(t *testing.T) {
			d.run(t, "DROP TABLE IF EXISTS lake_spent", "CREATE TABLE lake_spent (account_id VARCHAR(50), day DATE, clicks BIGINT, PRIMARY KEY (account_id, day))",
				"INSERT INTO lake_spent VALUES ('111', '2026-01-01', 1), ('111', '2026-01-02', 2), ('222', '2026-01-01', 10)")
			p := settle(t, d, nil)
			table := p.finish(p.make("lake_spent", map[string]any{"schedule": map[string]any{"kind": "daily", "hour": 3}}))
			has := func(want string) {
				t.Helper()
				if got := p.query("SELECT account_id, clicks FROM lake_spent ORDER BY 1, 2"); got != want || last(p.show(table)) != "published" {
					t.Errorf("%s: the lake has %q, and not %q", last(p.show(table)), got, want)
				}
			}
			has("111|1\n111|2\n222|10")

			source, err := model.Query[models.DataSource]().WhereEq("ulid", p.source).First(p.client.Context())
			if err != nil {
				t.Fatal(err)
			}
			ctx := tenant.WithMembership(p.client.Context(), &models.Membership{OrganizationID: p.ana.Organization.ID, Organization: &p.ana.Organization, Role: models.Admin})
			tell := func(what func(context.Context, int64, string, string) error, account string) {
				t.Helper()
				if err := what(ctx, source.ID, "lake_spent", account); err != nil {
					t.Fatal(err)
				}
				p.finish(table)
			}
			d.run(t, "DELETE FROM lake_spent WHERE clicks = 1", "UPDATE lake_spent SET clicks = clicks + 5")
			tell(lakes.AccountRead, "111")
			has("111|7\n222|10")
			d.run(t, "DELETE FROM lake_spent WHERE account_id = '222'")
			tell(lakes.AccountGone, "222")
			has("111|7")
			d.run(t, "DROP TABLE lake_spent")
			tell(lakes.AccountGone, "111")
			has("")
		})
	}
}
