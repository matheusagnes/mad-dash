package feature_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/laraveltest"
	"go.laravel.com/queue"

	"app/metrics"
	"app/models"
	"app/tests"
)

const (
	scraped   = "/api/v1/metrics"
	processes = "/api/v1/metrics/processes"
)

func watching(t *testing.T, more map[string]string) *laraveltest.Client {
	t.Helper()
	variables := map[string]string{"MD_METRICS_ENABLED": "true", "MD_METRICS_TOKEN": "a-long-key", "QUEUE_CONNECTION": "database"}
	for name, value := range more {
		variables[name] = value
	}

	return tests.New(t, variables)
}

func TestMetricsAreOnlyForWhoeverRunsTheInstallation(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	for _, url := range []string{scraped, processes} {
		refused(t, client.WithToken(ana.Token).Get(url), http.StatusNotFound, "resource.not_found")
	}

	client = watching(t, nil)
	ana = tests.Join(t, client, "ana@example.com", models.Owner, nil)
	for _, url := range []string{scraped, processes} {
		for _, token := range []string{"", "another", ana.Token} {
			refused(t, client.WithToken(token).Get(url), http.StatusUnauthorized, "auth.unauthenticated")
		}
		client.WithToken("a-long-key").Get(url).AssertOK()
	}
}

func TestMetricsCountWithoutNamingAnything(t *testing.T) {
	client := watching(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	_, dataset := modeled(t, client, ana, source, sales())
	widget := drawn(t, client, ana, dataset)
	board := arranged(t, client, ana, "Sales", widget)
	owner := client.WithToken(ana.Token)
	for range 2 {
		owner.Get(rendered(widget, board)).AssertOK()
	}
	owner.Get(widgets + "/01aaaaaaaaaaaaaaaaaaaaaaaa").AssertStatus(http.StatusNotFound)
	owner.PostJSON("/api/v1/datasources/"+source.ULID+"/query", map[string]any{"sql": "SELECT profit FROM orders"}).
		AssertStatus(http.StatusUnprocessableEntity)

	text := client.WithToken("a-long-key").Get(scraped).AssertOK().Body
	for _, line := range []string{
		`mad_dash_widget_renders_total{cache="hit",channel="render"} 1`,
		`mad_dash_widget_renders_total{cache="miss",channel="render"} 1`,
		`mad_dash_widget_render_duration_seconds_count{channel="render"} 2`,
		`mad_dash_http_requests_total{group="render",method="GET",status="2xx"} 2`,
		`mad_dash_http_requests_total{group="widgets",method="GET",status="4xx"} 1`,
		`mad_dash_query_executions_total{engine="sqlite",status="error"} 1`,
		`mad_dash_queue_failed_jobs 0`,
		`mad_dash_queue_pending_jobs{queue="default"} 0`,
	} {
		contains(t, text, line+"\n")
	}
	for _, secret := range []string{widget, source.ULID, ana.Organization.ULID, "Shop", "Sales", "ana@example.com"} {
		if strings.Contains(text, secret) {
			t.Errorf("the metrics say %q", secret)
		}
	}
}

func TestTheSchedulerAndTheWorkersAreSeenWorking(t *testing.T) {
	client := watching(t, map[string]string{"MD_METRICS_QUEUES": "default,reports"})
	operator := client.WithToken("a-long-key")
	contains(t, operator.Get(processes).AssertOK().Body, `"scheduler":{"state":"unknown","lastSeenAt":null,"thresholdSeconds":300}`)

	client.TravelTo(time.Date(2027, 1, 4, 2, 40, 0, 0, time.UTC)) // when old queries are forgotten
	client.Command("schedule:run").AssertSuccessful()
	client.Command("schedule:run").AssertSuccessful() // one beat waits, not two
	contains(t, operator.Get(scraped).Body, `mad_dash_queue_pending_jobs{queue="reports"} 1`+"\n")
	client.Command("queue:work --stop-when-empty --queue=default").AssertSuccessful()

	text := operator.Get(scraped).Body
	contains(t, text, `mad_dash_scheduler_last_run_timestamp_seconds{command="prune-query-runs"} `)
	if strings.Contains(text, "mad_dash_queue_jobs_total{") {
		t.Error("the signs of life count as jobs")
	}
	for name, outcome := range map[string]queue.Outcome{"a": queue.Succeeded, "b": queue.Succeeded, "c": queue.Failed, "d": queue.Retrying} {
		if err := metrics.JobDone(client.Context(), queue.JobProcessed{Job: queue.JobInfo{Name: name}, Outcome: outcome}); err != nil {
			t.Fatal(err)
		}
	}
	text = operator.Get(scraped).Body
	contains(t, text, `mad_dash_queue_jobs_total{status="processed"} 2`+"\n")
	contains(t, text, `mad_dash_queue_jobs_total{status="failed"} 1`+"\n")
	body := operator.Get(processes).AssertOK().Body
	contains(t, body, `"scheduler":{"state":"recent"`)
	contains(t, body, `{"queue":"default","state":"recent"`)
	contains(t, body, `{"queue":"reports","state":"unknown"`)
	client.Travel(11 * time.Minute)
	body = operator.Get(processes).AssertOK().Body
	contains(t, body, `"scheduler":{"state":"stale"`)
	contains(t, body, `{"queue":"default","state":"stale"`)
}

func TestTheBackupIsNeverSaidToBeGoodByMistake(t *testing.T) {
	file := filepath.Join(t.TempDir(), "status.json")
	client := watching(t, map[string]string{"MD_RECOVERY_STATUS_FILE": file})
	now := date.Now(client.Context()).UTC()
	at := func(hours int) string {
		return now.Add(-time.Duration(hours) * time.Hour).Format("2006-01-02T15:04:05Z")
	}
	report := func(created, drill string) string {
		return `{"format":1,"backup_manifest_sha256":"` + strings.Repeat("a", 64) + `","backup_created_at":"` + created + `","checked_at":"` + at(0) + `","drill":` + drill + `}`
	}
	for text, want := range map[string]string{
		"":                               `"state":"unknown","createdAt":null`,
		"{":                              `"state":"unknown","createdAt":null`,
		report(at(-3), "null"):           `"state":"unknown","createdAt":null`, // made tomorrow
		report(at(1), `{"passed":null}`): `"state":"unknown","createdAt":null`,
		report(at(1), "null") + strings.Repeat(" ", 9000):           `"state":"unknown","createdAt":null`,
		report(at(1), "null"):                                       `"state":"recent"`,
		report(at(49), "null"):                                      `"state":"stale"`,
		report(at(5), `{"passed":true,"finished_at":"`+at(2)+`"}`):  `"drill":{"state":"passed"`,
		report(at(5), `{"passed":false,"finished_at":"`+at(2)+`"}`): `"drill":{"state":"failed"`,
	} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		body := client.WithToken("a-long-key").Get(processes).AssertOK().Body
		contains(t, body, want)
		if strings.Contains(body, file) {
			t.Error("it says where the file is")
		}
	}
}
