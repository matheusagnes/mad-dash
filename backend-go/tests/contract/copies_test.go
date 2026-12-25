package contract

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/engine/phpjson"
	"app/models"
	"app/prepared"
	"app/tenant"
)

// PHP kept the copies of the models in the file of the uploads. Here they are in one that
// no data source reaches, with names and columns of their own. So the copies of a case are
// made again from the recorded source, and what says where they are is not compared.

// makeCopies makes the tables that the database of the case says it has.
func (c *recorded) makeCopies(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	ctx := client.Context()
	datasets, err := tenant.Unscoped[models.Dataset]("a test").WhereNotNull("materialization").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := range datasets {
		copied, err := datasets[i].Copy()
		if err != nil {
			t.Fatal(err)
		}
		if copied.Status == "ok" {
			client.TravelTo(*copied.LastRunAt)
			written := db.Values{"materialization": datasets[i].Materialization, "updated_at": datasets[i].UpdatedAt}
			ctx, opened := open(t, ctx, &datasets[i])
			if opened == nil || opened.Opened == nil || opened.Copy(ctx) != nil { // the case is about a model or a source that broke since then
				restore(t, ctx, &datasets[i], written)

				continue
			}
			// The rows may have changed since then too, and the case is about that.
			made, err := datasets[i].Copy()
			if err != nil {
				t.Fatal(err)
			}
			made.LastRowCount = copied.LastRowCount
			if written["materialization"], err = made.Stored(); err != nil {
				t.Fatal(err)
			}
			restore(t, ctx, &datasets[i], written)
		}
	}
	rollups, err := tenant.Unscoped[models.DatasetRollup]("a test").WhereEq("status", "ok").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := range rollups {
		client.TravelTo(*rollups[i].LastRunAt)
		stored := rollups[i]
		written := db.Values{
			"status": stored.Status, "last_run_at": stored.LastRunAt, "last_row_count": stored.LastRowCount, "error": stored.Error,
			"token": stored.Token, "definition_hash": stored.DefinitionHash, "updated_at": stored.UpdatedAt,
		}
		dataset := client.Find[models.Dataset](stored.DatasetID)
		ctx, opened := open(t, ctx, &dataset)
		if opened != nil && opened.Rollup(ctx, &stored) == nil {
			written = db.Values{"last_row_count": rollups[i].LastRowCount, "updated_at": rollups[i].UpdatedAt}
		}
		restore(t, ctx, &rollups[i], written)
	}

	if _, err := db.Table("query_runs").Where("id", ">", c.last["query_runs"]).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if err := setCounters(ctx, c.last); err != nil {
		t.Fatal(err)
	}
}

func restore[M any](t *testing.T, ctx context.Context, row *M, written db.Values) {
	t.Helper()
	if err := model.Update(ctx, row, written); err != nil {
		t.Fatal(err)
	}
}

// open gives nil when the model cannot be read any more.
func open(t *testing.T, ctx context.Context, dataset *models.Dataset) (context.Context, *prepared.Model) {
	t.Helper()
	organization, err := model.Query[models.Organization]().WhereEq("id", dataset.OrganizationID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ctx = tenant.WithOrganization(ctx, &organization)
	opened, _ := prepared.Open(ctx, dataset)

	return ctx, opened
}

var (
	fromCopy   = regexp.MustCompile(`"(?:mat|rollup)_[0-9a-z]+"`)
	fromModel  = regexp.MustCompile(`"meta":\{[^{}]*"dataSource":"(?:materialized|rollup)"`)
	joins      = regexp.MustCompile(`"dedupedAliases":\[[^]]*\],|"fanoutSafe":(?:true|false),|"fanout",?`)
	unanswered = regexp.MustCompile(`"detailsRestricted":false,?`) // PHP left it out of some answers
)

var copied = map[string]bool{"query_runs": true, "dataset_rollups": true, "datasets": true}

// place takes away of a row where a copy is and how it was read. It gives false for the
// data source that PHP added for the file of its copies.
func place(table string, row *phpjson.Map) bool {
	get := func(name string) string {
		value, _ := row.Get(name)
		text, _ := value.(string)

		return text
	}
	switch table {
	case "data_sources":
		return get("name") != "Uploads" || !strings.Contains(get("database"), "/uploads/org_")
	case "query_runs":
		if origin := get("source"); fromCopy.MatchString(get("sql")) || origin == "materialize" || origin == "rollup" {
			for _, name := range []string{"sql", "data_source_id", "source_fingerprint", "bindings_count"} {
				row.Set(name, nil)
			}
			if origin == "materialize" || origin == "rollup" {
				row.Set("user_id", nil) // here it tells who asked for the table
			}
		}
	case "dataset_rollups":
		for _, name := range []string{"token", "columns", "timezone", "definition_hash"} {
			row.Set(name, nil)
		}
	case "datasets":
		stored, err := phpjson.Decode([]byte(get("materialization")))
		if copied, ok := stored.(*phpjson.Map); ok && err == nil {
			kept := &phpjson.Map{}
			for name, value := range phpjson.Entries(copied) {
				switch name {
				case "token", "columns", "timezone", "fingerprint":
				case "last_run_at":
					if at, ok := value.(string); ok {
						value = strings.Replace(at, "Z", "+00:00", 1)
					}
					kept.Set(name, value)
				default:
					kept.Set(name, value)
				}
			}
			written, _ := phpjson.Canonical(kept)
			row.Set("materialization", string(written))
		}
	}

	return true
}
