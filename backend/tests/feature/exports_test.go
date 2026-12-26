package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"

	"app/exports"
	"app/models"
	"app/rowaccess"
	"app/services"
	"app/tests"
)

const files = "/api/v1/exports"

// clerk has a widget with the 2500 tickets, and a place for the files.
type clerk struct {
	*told
	card, directory string
}

func clerkWith(t *testing.T, kind string, variables map[string]string) *clerk {
	t.Helper()
	settings := map[string]string{"MD_SQLITE_ROOT": filepath.Dir(t.TempDir())}
	for name, value := range variables {
		settings[name] = value
	}
	w := tell(t, settings)
	w.exec(tickets)
	_, stored := modeled(t, w.client, w.ana, w.source, ticketModel())

	return &clerk{w, w.make(ticketTables(w.source.ULID, stored.ULID)[kind]), filepath.Join(settings["MD_SQLITE_ROOT"], "files")}
}

// ask asks for a file as a person and gives what the server says of it. The queue of the
// tests makes it at once.
func (c *clerk) ask(as tests.Person, body map[string]any) (got models.ExportSummary) {
	c.t.Helper()
	answer := c.client.WithToken(as.Token).PostJSON(widgets+"/"+c.card+"/exports", body).AssertStatus(http.StatusAccepted).Body
	c.read(answer, &got)

	return got
}

func (c *clerk) read(answer string, to *models.ExportSummary) {
	c.t.Helper()
	read := struct{ Data *models.ExportSummary }{to}
	if err := json.Unmarshal([]byte(answer), &read, json.MatchCaseInsensitiveNames(true)); err != nil {
		c.t.Fatal(err)
	}
}

// left are the files on the disk.
func (c *clerk) left() []string {
	c.t.Helper()
	found, err := os.ReadDir(c.directory)
	if err != nil && !os.IsNotExist(err) {
		c.t.Fatal(err)
	}
	names := []string{}
	for _, file := range found {
		names = append(names, file.Name())
	}

	return names
}

func TestAFileHasEveryRowInTheOrderOfTheReader(t *testing.T) {
	for _, kind := range []string{"sql", "model"} {
		t.Run(kind, func(t *testing.T) {
			c := clerkWith(t, kind, nil)
			owner := c.client.WithToken(c.ana.Token)
			made := c.ask(c.ana, map[string]any{"format": "csv", "raw": true, "reading": map[string]any{
				"page": 3, "size": 10, "sort": map[string]any{"column": "revenue", "dir": "desc"},
			}})
			if made.Status != models.ExportReady || made.Rows != 2500 || made.Total == nil || *made.Total != 2500 || made.Truncated || made.Bytes == 0 {
				t.Fatalf("got %+v", made)
			}
			file := owner.Get(files + "/" + made.ULID + "/file").AssertOK()
			if got := file.Header.Get("Content-Disposition"); !strings.HasPrefix(got, "attachment") || !strings.Contains(got, ".csv") {
				t.Errorf("it is sent as %q", got)
			}
			lines := strings.Split(strings.TrimSpace(file.Body), "\r\n")
			if len(lines) != 2501 || !strings.HasSuffix(lines[1], ",2502") || !strings.HasSuffix(lines[2500], ",1") {
				t.Errorf("%d lines, from %q to %q", len(lines), lines[1], lines[len(lines)-1])
			}

			some := c.ask(c.ana, map[string]any{"format": "json", "locale": "pt-BR", "reading": map[string]any{
				"where": []any{map[string]any{"column": "state", "op": "=", "value": "SP"}, map[string]any{"column": "id", "op": "<=", "value": 10}},
			}})
			var rows []map[string]any
			if err := json.Unmarshal([]byte(owner.Get(files+"/"+some.ULID+"/file").AssertOK().Body), &rows); err != nil {
				t.Fatal(err)
			}
			if len(rows) != 2 || some.Raw || rows[0]["id"] != "5" {
				t.Errorf("got %v of %+v", rows, some)
			}
		})
	}
}

func TestAFileIsOnlyOfWhoAskedForIt(t *testing.T) {
	c := clerkWith(t, "sql", nil)
	made := c.ask(c.ana, map[string]any{"format": "xlsx"})
	bia := tests.Join(t, c.client, "bia@example.com", models.Owner, nil)
	for _, other := range []tests.Person{c.eva, bia} {
		as := c.client.WithToken(other.Token)
		as.Get(files + "/" + made.ULID).AssertStatus(http.StatusNotFound)
		as.Get(files + "/" + made.ULID + "/file").AssertStatus(http.StatusNotFound)
		as.Delete(files + "/" + made.ULID).AssertStatus(http.StatusNotFound)
		if body := as.Get(files).AssertOK().Body; body != `{"data":[]}` {
			t.Errorf("%s sees %s", other.User.Email, body)
		}
	}
	c.client.Get(files + "/" + made.ULID + "/file").AssertStatus(http.StatusUnauthorized)
	c.client.WithToken(bia.Token).PostJSON(widgets+"/"+c.card+"/exports", map[string]any{"format": "csv"}).AssertStatus(http.StatusNotFound)

	owner := c.client.WithToken(c.ana.Token)
	contains(t, owner.Get(files).AssertOK().Body, made.ULID)
	refused(t, owner.PostJSON(widgets+"/"+c.widget+"/exports", map[string]any{"format": "csv"}), http.StatusUnprocessableEntity, "params.invalid")
	refused(t, owner.PostJSON(widgets+"/"+c.card+"/exports", map[string]any{"format": "exe"}), http.StatusUnprocessableEntity, "validation.failed")

	owner.Delete(files + "/" + made.ULID).AssertStatus(http.StatusNoContent)
	owner.Get(files + "/" + made.ULID + "/file").AssertStatus(http.StatusNotFound)
	if left := c.left(); len(left) != 0 {
		t.Errorf("%v are still there", left)
	}
}

func TestAFileGoesWithTheAccessToItsTable(t *testing.T) {
	c := clerkWith(t, "sql", nil)
	made := c.ask(c.eva, map[string]any{"format": "csv"})
	if made.Status != models.ExportReady {
		t.Fatalf("got %+v", made)
	}
	c.client.WithToken(c.ana.Token).Delete(widgets + "/" + c.card).AssertStatus(http.StatusNoContent)
	c.client.WithToken(c.eva.Token).Get(files + "/" + made.ULID + "/file").AssertStatus(http.StatusNotFound)
}

func TestAFileHasTheRowsThatThePersonMayRead(t *testing.T) {
	c := clerkWith(t, "model", nil)
	fingerprint, err := rowaccess.Fingerprint(&c.source)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(c.client.Context(), &c.source, db.Values{"row_security_enabled": true, "row_security_connection_hash": fingerprint}); err != nil {
		t.Fatal(err)
	}
	policy{t, c.client.WithToken(c.ana.Token), "/api/v1/datasources/" + c.source.ULID + "/row-policy"}.save([]map[string]any{{
		"name": "tickets", "mode": "filter", "column": "state", "grants": []map[string]any{to("user", c.eva.User.ULID, "SP")},
	}})
	made := c.ask(c.eva, map[string]any{"format": "csv", "raw": true})
	body := c.client.WithToken(c.eva.Token).Get(files + "/" + made.ULID + "/file").AssertOK().Body
	if made.Rows != 500 || *made.Total != 500 || strings.Contains(body, "RJ") {
		t.Errorf("Eva got %+v", made)
	}
}

func TestAFileStopsAtItsLimits(t *testing.T) {
	c := clerkWith(t, "sql", map[string]string{"MD_EXPORT_MAX_ROWS": "700"})
	made := c.ask(c.ana, map[string]any{"format": "csv"})
	if made.Rows != 700 || !made.Truncated || *made.Total != 2500 {
		t.Errorf("got %+v", made)
	}
	services.From(c.client.Context()).Settings.Exports.Bytes = 1
	made = c.ask(c.ana, map[string]any{"format": "csv"})
	if made.Rows == 0 || made.Rows >= 700 || !made.Truncated || made.Status != models.ExportReady {
		t.Errorf("got %+v", made)
	}
}

func TestAFileIsThereForAWhile(t *testing.T) {
	c := clerkWith(t, "sql", map[string]string{"MD_EXPORT_HOURS": "2"})
	owner := c.client.WithToken(c.ana.Token)
	old := c.ask(c.ana, map[string]any{"format": "csv"})
	c.client.TravelTo(time.Date(2027, 1, 13, 11, 30, 0, 0, time.UTC))
	recent := c.ask(c.ana, map[string]any{"format": "csv"})
	c.client.TravelTo(time.Date(2027, 1, 13, 12, 31, 0, 0, time.UTC))
	owner.Get(files + "/" + old.ULID + "/file").AssertStatus(http.StatusNotFound)
	owner.Get(files + "/" + recent.ULID + "/file").AssertOK()

	if err := os.WriteFile(filepath.Join(c.directory, "nobody"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if gone, err := exports.Prune(c.client.Context()); err != nil || gone != 1 {
		t.Errorf("%d went: %v", gone, err)
	}
	if left := c.left(); !slices.Equal(left, []string{recent.ULID}) {
		t.Errorf("%v are still there", left)
	}
}

func TestAFileThatWaits(t *testing.T) {
	c := clerkWith(t, "sql", nil)
	queued := queuetest.New(c.client, queuetest.Only(exports.Write{}))
	owner := c.client.WithToken(c.ana.Token)
	first := c.ask(c.ana, map[string]any{"format": "csv"})
	if first.Status != models.ExportWaiting {
		t.Errorf("got %+v", first)
	}
	owner.Get(files + "/" + first.ULID + "/file").AssertStatus(http.StatusNotFound)
	c.ask(c.ana, map[string]any{"format": "csv"})
	c.ask(c.ana, map[string]any{"format": "csv"})
	refused(t, owner.PostJSON(widgets+"/"+c.card+"/exports", map[string]any{"format": "csv"}), http.StatusTooManyRequests, "export.too_many")
	c.ask(c.eva, map[string]any{"format": "csv"})

	// Nobody wants the first one any more, the database fails for the second, and Ana left
	// before the third.
	jobs := queued.Pushed[exports.Write]()
	owner.Delete(files + "/" + first.ULID).AssertStatus(http.StatusNoContent)
	c.client.Attempt(jobs[0].Job).AssertSucceeded()
	c.exec("ALTER TABLE tickets RENAME TO gone")
	c.client.Attempt(jobs[1].Job).AssertSucceeded()
	contains(t, owner.Get(files).AssertOK().Body, `"error":"query.failed"`)
	c.exec("ALTER TABLE gone RENAME TO tickets")
	if _, err := db.Table("organization_user").WhereEq("user_id", c.ana.User.ID).Update(c.client.Context(), db.Values{"deactivated_at": time.Now()}); err != nil {
		t.Fatal(err)
	}
	c.client.Attempt(jobs[2].Job).AssertSucceeded()
	if left := c.left(); len(left) != 0 {
		t.Errorf("there are files: %v", left)
	}
}

func TestAFileForAReaderEndsWithTheTotal(t *testing.T) {
	c := clerkWith(t, "sql", nil)
	definition := ticketModel()
	definition["metrics"] = append(definition["metrics"].([]any), map[string]any{"name": "ticket", "agg": "avg", "field": "total"})
	_, stored := modeled(t, c.client, c.ana, c.source, definition)
	body := ticketTables("", stored.ULID)["model"]
	spec := body["spec"].(map[string]any)
	spec["query"].(map[string]any)["metrics"] = []string{"revenue", "ticket"}
	spec["display"].(map[string]any)["style"] = map[string]any{"totals": []string{"revenue", "ticket"}}
	c.card = c.make(body)

	last := func(body map[string]any) string {
		made := c.ask(c.ana, body)
		file := c.client.WithToken(c.ana.Token).Get(files + "/" + made.ULID + "/file").AssertOK().Body
		lines := strings.Split(strings.TrimSpace(file), "\r\n")

		return lines[len(lines)-1]
	}
	if got := last(map[string]any{"format": "csv", "locale": "pt-BR"}); got != `Total,,3.127.477,"1.250,99"` {
		t.Errorf("got %s", got)
	}
	// Nobody can tell the average of the rows that were chosen by what was calculated.
	above := map[string]any{"where": []any{map[string]any{"column": "revenue", "op": ">", "value": 2400}}}
	if got := last(map[string]any{"format": "csv", "locale": "en", "reading": above}); got != `Total,,"250,053",` {
		t.Errorf("got %s", got)
	}
	if got := last(map[string]any{"format": "csv", "raw": true}); strings.HasPrefix(got, "Total") {
		t.Errorf("a machine got %s", got)
	}
	services.From(c.client.Context()).Settings.Exports.Rows = 700
	if got := last(map[string]any{"format": "csv", "locale": "en"}); strings.HasPrefix(got, "Total") {
		t.Errorf("a file without all the rows says %s", got)
	}
}
