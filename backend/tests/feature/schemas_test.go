package feature_test

import (
	"fmt"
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

func TestEachDataSourceIsReadWhenItsPeopleChose(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	usual, nightly, never := connect(t, client, ana, nil), connect(t, client, ana, nil), connect(t, client, ana, nil)
	as := client.WithToken(ana.Token)
	path := func(source models.DataSource) string { return "/api/v1/datasources/" + source.ULID }

	contains(t, as.Get(path(usual)).AssertOK().Body, `"sync":{"kind":"interval","hour":0,"weekday":null,"monthday":null,"timezone":"UTC","minutes":360}`)
	as.PatchJSON(path(nightly), map[string]any{"sync": map[string]any{"kind": "daily", "hour": 3, "timezone": "America/Sao_Paulo"}}).AssertOK()
	as.PatchJSON(path(never), map[string]any{"sync": map[string]any{"kind": "manual"}}).AssertOK()
	for _, wrong := range []map[string]any{{"kind": "often"}, {"kind": "interval", "minutes": 1}, {"kind": "daily", "hour": 24}, {"kind": "daily", "hour": 1, "timezone": "Mars"}, {}} {
		as.PatchJSON(path(usual), map[string]any{"sync": wrong}).AssertUnprocessable()
	}

	due := func(want int) {
		t.Helper()
		client.Command("mad-dash:sync-schemas --due").AssertSuccessful().AssertErrorOutputContains(fmt.Sprintf("Queued %d schema sync(s).", want))
	}
	due(1) // the one that was never read
	due(0)
	client.Travel(6 * time.Hour)
	due(1)
	client.Travel(18 * time.Hour)
	due(2)
	due(0)

	// What was read at night is not read again because somebody came, however old it is.
	seen := client.Now()
	client.AssertDatabaseHas("data_source_schemas", db.Values{"data_source_id": nightly.ID})
	client.AssertDatabaseMissing("data_source_schemas", db.Values{"data_source_id": never.ID})
	as.PatchJSON(path(nightly), map[string]any{"sync": map[string]any{"kind": "monthly", "hour": 3, "monthday": 1}}).AssertOK()
	client.Travel(3 * 24 * time.Hour)
	contains(t, as.Get(path(nightly)+"/schema").AssertOK().Body, `"cached":true`)
	contains(t, as.Get(path(usual)+"/schema").AssertOK().Body, `"cached":false`)
	if client.Now().Sub(seen) < 48*time.Hour {
		t.Fatal("the clock did not move")
	}
}

func TestTablesThatNobodyWantsToSeeAreLeftOut(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Viewer, &ana.Organization)
	source := connect(t, client, ana, nil)
	as, url := client.WithToken(ana.Token), "/api/v1/datasources/"+source.ULID
	fingerprint := func() string {
		source := reload(t, client, source)
		mark, err := rowaccess.Fingerprint(&source)
		if err != nil {
			t.Fatal(err)
		}

		return mark
	}
	before := fingerprint()

	contains(t, as.Get(url+"/schema").AssertOK().Body, `"name":"orders"`)
	as.PatchJSON(url, map[string]any{"tables": map[string]any{"except": []string{"ORD*"}}}).AssertOK()
	if body := as.Get(url + "/schema").AssertOK().Body; strings.Contains(body, `"orders"`) {
		t.Errorf("the table is still there: %s", body)
	}
	client.AssertDatabaseMissing("browse_tables", db.Values{"data_source_id": source.ID, "table_name": "orders"})
	if fingerprint() != before {
		t.Error("it is not another database, and the rules about rows are of the same one")
	}
	as.PatchJSON(url, map[string]any{"tables": map[string]any{"only": []string{"orders"}}}).AssertOK()
	contains(t, as.Get(url+"/schema").AssertOK().Body, `"name":"orders"`)
	as.PatchJSON(url, map[string]any{"tables": map[string]any{"only": []string{""}}}).AssertUnprocessable()
	client.WithToken(eva.Token).PatchJSON(url, map[string]any{"tables": map[string]any{"only": []string{}}}).AssertForbidden()
}
