package feature_test

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/rowaccess"
	"app/tests"
)

func TestTheTablesOfEverySourceAreReadAgain(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	zoe := tests.Join(t, client, "zoe@example.com", models.Owner, nil)
	old := tests.Join(t, client, "old@example.com", models.Owner, nil)
	mine, theirs := connect(t, client, ana, nil), connect(t, client, zoe, nil)
	broken := connect(t, client, ana, func(s *models.DataSource) { s.Status, s.Database = "online", new("/nowhere/very-secret.sqlite") })
	binned, closed := connect(t, client, ana, nil), connect(t, client, old, nil)
	ctx := client.Context()
	for _, err := range []error{
		model.Update(ctx, &binned, db.Values{"deleted_at": client.Now()}),
		model.Update(ctx, &old.Organization, db.Values{"deleted_at": client.Now()}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	var log strings.Builder
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)

	client.Command("mad-dash:sync-schemas --dry-run").AssertSuccessful().AssertOutputContains(mine.ULID)
	client.AssertDatabaseCount("data_source_schemas", 0)
	client.Command("mad-dash:sync-schemas --only " + theirs.ULID).AssertSuccessful()
	client.AssertDatabaseCount("data_source_schemas", 1)
	client.Command("mad-dash:sync-schemas").AssertSuccessful().AssertErrorOutputContains("Queued 3 schema sync(s).")

	client.AssertDatabaseCount("data_source_schemas", 2)
	client.AssertDatabaseHas("browse_tables", db.Values{"organization_id": ana.Organization.ID, "data_source_id": mine.ID, "table_name": "orders"})
	client.AssertDatabaseHas("browse_tables", db.Values{"organization_id": zoe.Organization.ID, "data_source_id": theirs.ID, "table_name": "orders"})
	for source, status := range map[*models.DataSource]string{&mine: "online", &theirs: "online", &broken: "offline", &binned: "unknown", &closed: "unknown"} {
		if now := reload(t, client, *source); now.Status != status || (now.LastCheckedAt == nil) != (status == "unknown") {
			t.Errorf("%d is %s since %v, not %s", source.ID, now.Status, now.LastCheckedAt, status)
		}
	}
	if text := log.String(); !strings.Contains(text, broken.ULID) || strings.Contains(text, "very-secret") {
		t.Errorf("the log has %s", text)
	}

	// Nobody waits for the database then, and who reads only some rows does not learn how
	// many there are.
	url := "/api/v1/datasources/" + mine.ULID + "/schema"
	contains(t, client.WithToken(ana.Token).Get(url).AssertOK().Body, `"rowCount":3`)
	fingerprint, err := rowaccess.Fingerprint(&mine)
	if err != nil {
		t.Fatal(err)
	}
	change(t, client, "data_sources", mine.ULID, db.Values{"row_security_enabled": true, "row_security_connection_hash": fingerprint})
	policy{t, client.WithToken(ana.Token), "/api/v1/datasources/" + mine.ULID + "/row-policy"}.
		save(only("region", to("user", eva.User.ULID, "north")))
	seen := client.WithToken(eva.Token).Get(url).AssertOK().Body
	contains(t, seen, `"cached":true`)
	contains(t, seen, `"rowCount":null`)

	client.Travel(5 * time.Hour)
	client.Command("mad-dash:sync-schemas").AssertSuccessful()
	contains(t, client.WithToken(eva.Token).Get(url).AssertOK().Body, `"rowCount":null`)
}
