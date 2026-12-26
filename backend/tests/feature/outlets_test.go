package feature_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json/v2"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/deliveries"
	"app/models"
	"app/services"
	"app/tests"
)

// warehouse is a dataset of BigQuery, on this machine.
type warehouse struct {
	*httptest.Server
	lock   sync.Mutex
	mark   string // of the table that is there
	job    string
	rows   string
	loads  int
	status int
}

func (d *warehouse) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.lock.Lock()
	defer d.lock.Unlock()
	body, _ := io.ReadAll(r.Body)
	switch {
	case r.URL.Path == "/token":
		fmt.Fprint(w, `{"access_token": "token", "expires_in": 3599}`)
	case d.status != 0:
		w.WriteHeader(d.status)
		fmt.Fprint(w, `{"error": {"errors": [{"reason": "a secret of the service"}]}}`)
	case r.Method == http.MethodPost:
		d.job = string(body)
		w.Header().Set("Location", d.URL+"/upload/acme-data/jobs?upload_id=1")
	case r.Method == http.MethodPut:
		var job struct {
			Configuration struct {
				Load struct {
					DestinationTableProperties struct {
						Labels map[string]string `json:"labels"`
					} `json:"destinationTableProperties"`
				} `json:"load"`
			} `json:"configuration"`
		}
		_ = json.Unmarshal([]byte(d.job), &job)
		d.mark, d.rows = job.Configuration.Load.DestinationTableProperties.Labels["mad_dash"], string(body)
		d.loads++
		fmt.Fprint(w, `{"jobReference": {"jobId": "job_1"}, "status": {"state": "DONE"}}`)
	case strings.HasSuffix(r.URL.Path, "/tables/daily") && d.mark != "":
		fmt.Fprintf(w, `{"labels": {"mad_dash": %q}}`, d.mark)
	case strings.HasSuffix(r.URL.Path, "/datasets/sales"):
		fmt.Fprint(w, `{}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (d *warehouse) has(t *testing.T, loads int, wants ...string) {
	t.Helper()
	d.lock.Lock()
	defer d.lock.Unlock()
	if d.loads != loads {
		t.Errorf("%d loads, and not %d", d.loads, loads)
	}
	for _, want := range wants {
		contains(t, d.rows, want)
	}
}

// outlets is told with a table of the sales, and a connection of Eva to BigQuery.
type outlets struct {
	*told
	to         *warehouse
	card       string
	connection string
}

func pouring(t *testing.T) *outlets {
	t.Helper()
	w := &outlets{told: tell(t, map[string]string{"MD_CONNECTORS_PRIVATE_NETWORKS": "true"}), to: &warehouse{}}
	w.to.Server = httptest.NewServer(w.to)
	t.Cleanup(w.to.Close)
	in := services.From(w.client.Context()).Accounts
	in.Bases = map[string]string{
		"https://oauth2.googleapis.com/token":                         w.to.URL + "/token",
		"https://bigquery.googleapis.com/bigquery/v2/projects":        w.to.URL + "/api",
		"https://www.googleapis.com/upload/bigquery/v2/projects":      w.to.URL + "/upload",
		"https://bigquery.googleapis.com/upload/bigquery/v2/projects": w.to.URL + "/upload",
	}
	in.Sleep = func(context.Context, time.Duration) error { return nil }
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	written, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	file, err := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "acme-data", "client_email": "mad-dash@acme-data.iam.gserviceaccount.com",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: written})),
	})
	if err != nil {
		t.Fatal(err)
	}
	eva := w.client.WithToken(w.eva.Token)
	made := eva.PostJSON("/api/v1/connectors/connections", map[string]any{
		"connector": "bigquery", "name": "Warehouse", "fields": map[string]string{"keyFile": string(file), "dataset": "sales"},
	}).AssertStatus(http.StatusCreated)
	lacks(t, made.Body, "PRIVATE KEY")
	w.connection = ulidOf(t, made.Body)
	w.card = widgets + "/" + ulidOf(t, eva.PostJSON(widgets, map[string]any{
		"name": "Daily", "kind": "model", "datasetUlid": w.dataset.ULID, "spec": tableOf("region", "revenue"),
	}).AssertStatus(http.StatusCreated).Body)

	return w
}

func (w *outlets) asked(change map[string]any) map[string]any {
	sent := map[string]any{"connection": w.connection, "name": "Sales of the day", "table": "daily", "scheduleKind": "daily", "hour": 11}
	for name, value := range change {
		sent[name] = value
	}

	return sent
}

func (w *outlets) outlet(change map[string]any) string {
	w.t.Helper()

	return w.card + "/outlets/" + ulidOf(w.t, w.client.WithToken(w.eva.Token).PostJSON(w.card+"/outlets", w.asked(change)).AssertStatus(http.StatusCreated).Body)
}

func (w *outlets) run() {
	w.t.Helper()
	w.client.Command("mad-dash:send-outlets").AssertSuccessful()
}

func TestTheRowsOfACardAreKeptAtBigQuery(t *testing.T) {
	w := pouring(t)
	w.outlet(nil)
	eva := w.client.WithToken(w.eva.Token)
	w.run()
	w.to.has(t, 0)
	w.client.Travel(time.Hour)
	w.run()
	w.run()
	w.to.has(t, 1, `"revenue":`, `"region":`)
	shown := eva.Get(w.card + "/outlets").AssertOK().Body
	for _, want := range []string{`"status":"accepted"`, `"service":"BigQuery"`, `"table":"daily"`, `"name":"Warehouse"`, "https://console.cloud.google.com/bigquery?"} {
		contains(t, shown, want)
	}
	w.client.Travel(24 * time.Hour)
	w.run()
	w.to.has(t, 2)

	// The connection stays while something is sent through it.
	refused(t, eva.Delete("/api/v1/connectors/connections/"+w.connection), http.StatusConflict, "connector.in_use")
	contains(t, w.client.WithToken(w.ana.Token).Get(center + "deliveries").AssertOK().Body, `"kind":"outlet"`)
}

func TestSendingARowNow(t *testing.T) {
	w := pouring(t)
	one := w.outlet(map[string]any{"enabled": false})
	eva := w.client.WithToken(w.eva.Token)
	eva.PostJSON(one+"/send", nil).AssertStatus(http.StatusAccepted)
	w.to.has(t, 1)

	// Another table of the same name is of somebody else.
	w.outlet(nil)
	w.client.Travel(time.Hour)
	w.run()
	w.to.has(t, 1)
	contains(t, eva.Get(w.card+"/outlets").AssertOK().Body, `"reason":"table_taken"`)

	eva.Delete(one).AssertNoContent()
	refused(t, eva.PostJSON(one+"/send", nil), http.StatusNotFound, "resource.not_found")
}

func TestRowsThatTheServiceDidNotTake(t *testing.T) {
	w := pouring(t)
	w.outlet(nil)
	w.client.Travel(time.Hour)
	w.to.status = http.StatusServiceUnavailable
	w.run()
	eva := w.client.WithToken(w.eva.Token)
	shown := eva.Get(w.card + "/outlets").AssertOK().Body
	contains(t, shown, `"reason":"unavailable"`)
	lacks(t, shown, "a secret of the service")
	w.to.status = 0
	w.client.Travel(15 * time.Minute)
	w.run()
	w.to.has(t, 1)
}

func TestAnOutletStopsWithTheAccessOfWhoSavedIt(t *testing.T) {
	w := pouring(t)
	w.outlet(nil)
	membership, err := model.Query[models.Membership]().WhereEq("user_id", w.eva.User.ID).First(w.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(w.client.Context(), &membership, db.Values{"role": models.Viewer}); err != nil {
		t.Fatal(err)
	}
	w.client.Travel(time.Hour)
	w.run()
	w.to.has(t, 0)
	contains(t, w.client.WithToken(w.ana.Token).Get(w.card+"/outlets").AssertOK().Body, `"reason":"access"`)
}

func TestWhoMaySendTheRowsOfACard(t *testing.T) {
	w := pouring(t)
	one := w.outlet(nil)
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	rui := tests.Join(t, w.client, "rui@example.com", models.Editor, &w.ana.Organization)
	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	reader := w.client.WithToken(leo.Token)
	refused(t, reader.Get(w.card+"/outlets"), http.StatusForbidden, "auth.forbidden")
	refused(t, reader.PostJSON(w.card+"/outlets", w.asked(nil)), http.StatusForbidden, "auth.forbidden")
	refused(t, reader.PostJSON(one+"/send", nil), http.StatusForbidden, "auth.forbidden")
	other := w.client.WithToken(bia.Token)
	refused(t, other.Get(w.card+"/outlets"), http.StatusNotFound, "resource.not_found")
	refused(t, other.PatchJSON(one, map[string]any{"enabled": false}), http.StatusNotFound, "resource.not_found")
	refused(t, other.Delete(one), http.StatusNotFound, "resource.not_found")

	// The connection is of Eva: another editor sees that something is sent, and not with which account.
	another := w.client.WithToken(rui.Token)
	shown := another.Get(w.card + "/outlets").AssertOK().Body
	contains(t, shown, `"connection":null`)
	lacks(t, shown, "Warehouse")
	refused(t, another.PostJSON(w.card+"/outlets", w.asked(nil)), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, another.PatchJSON(one, map[string]any{"hour": 9}), http.StatusUnprocessableEntity, "validation.failed")

	contains(t, another.PatchJSON(one, map[string]any{"enabled": false}).AssertOK().Body, `"enabled":false`)
	refused(t, another.PatchJSON(one, map[string]any{"enabled": true}), http.StatusUnprocessableEntity, "validation.failed")

	eva := w.client.WithToken(w.eva.Token)
	for name, value := range map[string]any{"table": "a`b", "hour": 24, "scheduleKind": "yearly", "connection": "01"} {
		refused(t, eva.PostJSON(w.card+"/outlets", w.asked(map[string]any{name: value})), http.StatusUnprocessableEntity, "validation.failed")
	}
	if status := eva.PostJSON(widgets+"/"+w.widget+"/outlets", w.asked(nil)).Status; status != http.StatusUnprocessableEntity {
		t.Errorf("a chart may be sent: %d", status)
	}
	refused(t, eva.PostJSON("/api/v1/connectors/accounts", map[string]any{"connection": w.connection, "accounts": []any{map[string]any{"reference": "1"}}, "hours": 24}), http.StatusUnprocessableEntity, "connector.not_source")
}

// The rows leave the organization from then on, so the trail says who decided it.
func TestTheTrailHasWhoSendsRowsAway(t *testing.T) {
	w := pouring(t)
	one := w.outlet(nil)
	rui := tests.Join(t, w.client, "rui@example.com", models.Admin, &w.ana.Organization)
	eva, another := w.client.WithToken(w.eva.Token), w.client.WithToken(rui.Token)
	eva.PatchJSON(one, map[string]any{"table": "weekly", "hour": 9}).AssertOK()
	another.PatchJSON(one, map[string]any{"enabled": false}).AssertOK()
	another.PatchJSON(one, map[string]any{"enabled": false}).AssertOK()
	another.PatchJSON(one, map[string]any{"enabled": true}).AssertOK()
	another.Delete(one).AssertNoContent()

	card := strings.TrimPrefix(w.card, widgets+"/")
	var got []string
	for _, l := range lines(t, w.client, w.ana, "subject="+card) {
		if !strings.HasPrefix(l.Action, "outlet_") {
			continue
		}
		if l.Subject.Kind != "widget" || l.Subject.Ref != card || l.Details["service"] != "BigQuery" {
			t.Errorf("got %+v", l)
		}
		got = append(got, fmt.Sprint(l.Action, " ", l.Person.ULID == rui.User.ULID, " ", l.Details["enabled"], " ", l.Details["changed"]))
		written, err := json.Marshal(l.Details)
		if err != nil {
			t.Fatal(err)
		}
		for _, private := range []string{"Warehouse", "daily", "weekly", "acme-data", "http"} {
			lacks(t, string(written), private)
		}
	}
	slices.Reverse(got)
	if want := []string{
		"outlet_created false true <nil>",
		"outlet_changed false true [destination schedule]",
		"outlet_changed true false [enabled]",
		"outlet_changed true true [runsAs enabled]",
		"outlet_deleted true <nil> <nil>",
	}; !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestAnOutletThatStoppedInTheMiddleIsTakenAgain(t *testing.T) {
	w := pouring(t)
	w.outlet(nil)
	w.client.Travel(time.Hour)
	died := db.NewJSON(models.DeliveryState{Run: "gone", DeliveryOutcome: models.DeliveryOutcome{Status: "started", StartedAt: time.Date(2027, 1, 13, 11, 30, 0, 0, time.UTC).Format(time.RFC3339)}})
	if _, err := db.Table("widget_outlets").WhereNotNull("id").Update(w.client.Context(), db.Values{"last_delivery": died}); err != nil {
		t.Fatal(err)
	}
	w.run()
	w.to.has(t, 0)
	w.client.Travel(services.ExportJob + 6*time.Minute)
	if due, err := deliveries.DueOutlets(w.client.Context()); err != nil || len(due) != 1 {
		t.Fatal(due, err)
	}
	w.run()
	w.to.has(t, 1)
}
