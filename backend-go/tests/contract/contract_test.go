package contract

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/engine/phpjson"
	"app/engine/reference"
	"app/models"
	"app/tests"
)

// The variable behind each setting the recorded tests change. One that no ported route
// reads maps to "".
var variables = map[string]string{
	"app.url":                                   "APP_URL",
	"auth.defaults.guard":                       "",
	"demo.enabled":                              "MD_DEMO_MODE",
	"demo.max_sessions":                         "MD_DEMO_MAX_SESSIONS",
	"demo.starts_per_minute":                    "MD_DEMO_STARTS_PER_MINUTE",
	"mad-dash.auth.registration_enabled":        "MD_REGISTRATION_ENABLED",
	"mad-dash.notifications.studio_url":         "MD_STUDIO_URL",
	"mad-dash.observability.metrics.enabled":    "MD_METRICS_ENABLED",
	"mad-dash.observability.ready.token":        "MD_PROBE_TOKEN",
	"mad-dash.observability.trusted_ips.0":      "MD_OBSERVABILITY_TRUSTED_IPS",
	"mad-dash.browse.currency":                  "MD_DEFAULT_CURRENCY",
	"mad-dash.browse.preview_rows":              "MD_BROWSE_PREVIEW_ROWS",
	"mad-dash.browse.profile.max_columns":       "MD_BROWSE_PROFILE_MAX_COLUMNS",
	"mad-dash.browse.profile.sample_rows":       "MD_BROWSE_PROFILE_SAMPLE",
	"mad-dash.browse.profile.skip_over_columns": "MD_BROWSE_PROFILE_SKIP_OVER_COLUMNS",
	"mad-dash.limits.preview_rows":              "MD_PREVIEW_ROWS",
	"mad-dash.security.expose_driver_errors":    "MD_EXPOSE_DRIVER_ERRORS",
	"mad-dash.security.sqlite_root":             "MD_SQLITE_ROOT",
	"mad-dash.sso.button_label":                 "MD_OIDC_BUTTON_LABEL",
	"mad-dash.sso.client_id":                    "MD_OIDC_CLIENT_ID",
	"mad-dash.sso.client_secret":                "MD_OIDC_CLIENT_SECRET",
	"mad-dash.sso.issuer":                       "MD_OIDC_ISSUER",
	"mad-dash.sso.saml.show_on_login":           "MD_SAML_SHOW_ON_LOGIN",
	"queue.default":                             "QUEUE_CONNECTION",
}

// better lists the cases where Go does not repeat PHP on purpose, and why.
var better = map[string]string{
	"Feature/GovernanceTest/test-a-widget-cannot-be-verified-7dad6f-01":                                                     "PHP did not say what was wrong",
	"Feature/GovernanceTest/test-a-scope-refuses-more-pins-than-it-can-show-9bae7e-13":                                      "PHP did not say what was wrong",
	"Feature/ClickHouseDataSourceTest/test-test-connection-pings-version-and-then-select-one-c1abc0-01":                     "PHP went on after a host that does not exist, because the test answered for the server",
	"Feature/DataSourceTest/test-test-endpoint-returns-steps-for-sqlite-fixture-88784d-01":                                  "PHP forgot who tested a connection",
	"Feature/ConnectionTestErrorTest/test-a-working-connector-is-unchanged-3a28b1-01":                                       "PHP forgot who tested a connection",
	"Feature/RowPolicyApiTest/test-preview-combines-direct-and-group-grants-and-explains-empty-and-admin-results-c1a29f-07": "without rows, PHP called every column a text",
	"Feature/ScimProvisioningTest/test-deprovisioning-revokes-every-session-and-token-but-keeps-the-content-916afb-02":      "PHP also deleted its cookie sessions, which this server does not have",
	"Feature/RowPolicyApiTest/test-preview-cannot-grant-resource-access-or-select-foreign-inactive-people-267079-03":        "truncatedCells was 0 instead of false when nothing was read",
	"Feature/GovernanceTest/test-list-pages-do-not-issue-a-query-per-card-fe848e-17":                                        "of two changed in the same second, the one created last comes first",
	"Feature/GovernanceTest/test-list-pages-do-not-issue-a-query-per-card-fe848e-18":                                        "of two changed in the same second, the one created last comes first",
	"Feature/CollectionTest/test-list-endpoints-filter-by-collection-and-default-to-everything-2375ab-17":                   "of two changed in the same second, the one created last comes first",
	"Feature/DatasetTest/test-definition-edit-bumps-version-and-hash-but-cosmetic-edits-do-not-580f78-04":                   "the model was stored by PHP, with a key for the schema it does not have",
	"Feature/SemanticCode/SemanticCodeApiTest/test-import-is-admin-only-and-applies-the-archive-e91a4c-02":                  "the model was stored by PHP, with a key for the schema it does not have",
	"Feature/TableMetadataTest/test-a-vanished-column-is-orphaned-and-keeps-its-label-when-it-returns-1064e1-03":            "an object with nothing in it was a list",
	"Feature/TableMetadataTest/test-a-non-admin-may-read-the-map-but-never-write-it-9509c2-02":                              "an object with nothing in it was a list",
	"Feature/TableMetadataTest/test-a-connection-the-member-cannot-see-is-a-404-47ec65-02":                                  "an object with nothing in it was a list",
	"Feature/ScopedBrowseTest/test-preview-and-profile-cache-are-scoped-for-two-people-and-current-assignments-a44843-06":   "without rows, PHP called every column a text",
	"Feature/TableMetadataTest/test-a-model-created-from-a-table-starts-from-the-metadata-3981cd-02":                        "the model is stored with its accents as they are, not as \\u escapes",
	"Feature/TimelineTest/test-deleting-a-timeline-takes-its-events-to-the-trash-and-restore-brings-both-back-cae0c9-03":    "PHP forgot who deleted the events",
	"Feature/TimelineTest/test-restoring-a-timeline-leaves-an-individually-deleted-event-deleted-99ef8a-03":                 "PHP forgot who deleted the events",
	"Feature/SqlSnippetTest/test-names-are-unique-per-organization-8e6ff6-02":                                               "the rule did not say in which organization the name is unique",
	"Feature/SqlSnippetTest/test-names-are-unique-per-organization-8e6ff6-05":                                               "the rule did not say in which organization the name is unique",
}

// unrecorded routes answer what no recording can repeat. Their tests are in tests/feature.
var unrecorded = map[string]string{
	"GET /api/v1/auth/oidc/redirect": "the state and the nonce are other ones each time",
	"GET /api/v1/auth/oidc/callback": "it depends on a provider and on the browser that started",
}

func TestPortedRoutesAnswerAsPHPDid(t *testing.T) {
	dir := reference.Dir(t)
	shapes := ported(t)
	cases := load(t, dir, shapes)

	covered := map[string]int{}
	for _, c := range cases {
		covered[shape(c.Request.Method, c.Route)]++
		t.Run(c.Name, func(t *testing.T) {
			if reason := cmp.Or(better[c.Name], unrecorded[shape(c.Request.Method, c.Route)]); reason != "" {
				t.Skip(reason)
			}
			t.Parallel()
			c.dir = dir
			c.replay(t)
		})
	}
	for name := range shapes {
		if covered[name] == 0 {
			t.Errorf("no recorded case for %s", name)
		}
	}
	t.Logf("%d cases, %d routes", len(cases), len(shapes))
}

func ported(t *testing.T) map[string]bool {
	t.Helper()
	app, err := laravel.New(bootstrap.OptionsFrom(config.NewEnv(map[string]string{
		"APP_ENV": "testing", "DATABASE_URL": "sqlite::memory:", "CACHE_STORE": "array",
	})))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()

	shapes := map[string]bool{}
	for _, route := range app.Routes() {
		for _, method := range route.Methods {
			ours := strings.HasPrefix(route.URI, "/api/v1/") || strings.HasPrefix(route.URI, "/scim/v2/")
			if method != http.MethodHead && ours {
				shapes[shape(method, route.URI)] = true
			}
		}
	}

	return shapes
}

// start is the application as it was before the case.
func (c *recorded) start(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := tests.New(t, c.environment(t)).WithIP("127.0.0.1")
	if err := db.Transaction(client.Context(), c.fill); err != nil {
		t.Fatal(err)
	}
	client.TravelTo(c.Now)
	if c.ClockFrozen {
		client.Freeze()
	}
	if c.Actor != nil && c.Request.Headers["authorization"] == nil {
		user := client.Find[models.User](c.Actor.ID)
		client = client.ActingAs(&user)
	}

	return client
}

func (c *recorded) replay(t *testing.T) {
	c.placeDatabases(t)
	c.sign(t)
	client := c.start(t)
	before := rows(t, client.Context())
	response := client.Do(c.request(t))
	if response.Status != c.Response.Status {
		t.Fatalf("status %d, PHP answered %d\n%s", response.Status, c.Response.Status, response.Body)
	}
	c.compareHeaders(t, response.Header)
	want := ""
	if c.Response.Body != nil {
		want = c.Response.Body.Value
	}
	if tests.Server() != "" {
		want = strings.Replace(want, `"detail":"sqlite"`, `"detail":"pgsql"`, 1) // GET /ready
	}
	if c.Response.Status != http.StatusNoContent && (c.Response.Body == nil || c.Response.Body.Kind != "binary") {
		differ(t, "body", c.comparable(written(want)), c.comparable(written(response.Body)))
	}
	differ(t, "rows", c.recordedChanges(t), c.changes(before, rows(t, client.Context())))
}

// headers a client or a proxy acts on. How many attempts are left is not one of them:
// the limits here refill little by little, not all at once.
var headers = []string{
	"Content-Type", "Content-Disposition", "Location", "Cache-Control", "Etag", "Www-Authenticate",
	"X-Ratelimit-Limit", "Content-Security-Policy", "Access-Control-Allow-Origin", "Mcp-Session-Id",
}

func (c *recorded) compareHeaders(t *testing.T, got http.Header) {
	t.Helper()
	recorded := http.Header{}
	for name, value := range c.Response.Headers {
		recorded.Set(name, fmt.Sprint(value))
	}
	for _, name := range headers {
		want, got := recorded.Get(name), strings.Join(got.Values(name), ", ")
		if name == "Content-Type" {
			want, got = strings.ToLower(want), strings.TrimSuffix(strings.ToLower(got), "; charset=utf-8")
			want = strings.TrimSuffix(want, "; charset=utf-8")
		}
		if want = c.comparable(want); want != c.comparable(got) {
			t.Errorf("PHP answered %s: %q, Go %q", name, want, got)
		}
	}
	if id := recorded.Get("X-Request-Id"); id == fmt.Sprint(c.Request.Headers["x-request-id"]) && got.Get("X-Request-Id") != id {
		t.Errorf("the request came with the id %s and left with %s", id, got.Get("X-Request-Id"))
	}
}

func (c *recorded) environment(t *testing.T) map[string]string {
	environment := map[string]string{}
	for key, value := range c.Config {
		name, known := variables[key]
		if !known {
			t.Fatalf("the test changed %s: say in variables which variable that is", key)
		}
		if name != "" {
			environment[name] = strings.Trim(string(value), `"`)
		}
	}

	return environment
}

func (c *recorded) request(t *testing.T) *http.Request {
	t.Helper()
	content := ""
	if c.Request.Body != nil {
		content = c.Request.Body.Value
	}
	form := c.form(t, &content)
	uri, err := url.Parse(c.Request.URI)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(c.Request.Method, uri.RequestURI(), strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range c.Request.Headers {
		if name != "content-length" {
			request.Header.Set(name, fmt.Sprint(value))
		}
	}
	if form != "" {
		request.Header.Set("Content-Type", form)
	}
	// PHP allows other origins on every answer, Go only on those to a browser that is on
	// one, which always says so.
	request.Header.Set("Origin", "https://elsewhere.example.test")

	return request
}

// form writes a form with the files of the request, if it has any, and returns its type.
func (c *recorded) form(t *testing.T, content *string) string {
	t.Helper()
	var written strings.Builder
	form := multipart.NewWriter(&written)
	files := 0
	for field, value := range c.Request.Files {
		var file upload
		// The recording of a request with JSON has the shape of its body here.
		if json.Unmarshal(value, &file) != nil || file.Name == "" {
			continue
		}
		files++
		part, err := form.CreateFormFile(field, file.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(file.Contents); err != nil {
			t.Fatal(err)
		}
	}
	if files == 0 {
		return ""
	}
	parameters, err := phpjson.Decode(c.Request.Parameters)
	if err != nil {
		t.Fatal(err)
	}
	for field, value := range phpjson.Entries(parameters) {
		if err := form.WriteField(field, fmt.Sprint(value)); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	*content = written.String()

	return form.FormDataContentType()
}

// changes lists the rows that appeared and disappeared, one in each line.
func (c *recorded) changes(before, after map[string][]string) string {
	var lines []string
	add := func(verb string, from, to map[string][]string) {
		for table, rows := range to {
			for _, row := range rows {
				if !slices.Contains(from[table], row) {
					lines = append(lines, c.change(verb, table, row))
				}
			}
		}
	}
	add("added", before, after)
	add("removed", after, before)
	slices.Sort(lines)

	return strings.Join(lines, "\n")
}

func (c *recorded) recordedChanges(t *testing.T) string {
	t.Helper()
	var lines []string
	tables, err := phpjson.Decode(c.Changes)
	if err != nil {
		t.Fatal(err)
	}
	for table, change := range phpjson.Entries(tables) {
		for verb, rows := range phpjson.Entries(change) {
			for _, row := range phpjson.Entries(rows) {
				text, err := json.Marshal(row)
				if err != nil {
					t.Fatal(err)
				}
				lines = append(lines, c.change(verb, table, string(text)))
			}
		}
	}
	slices.Sort(lines)

	return strings.Join(lines, "\n")
}

func (c *recorded) change(verb, table, row string) string {
	return table + " " + verb + " " + c.comparable(written(row))
}

func differ(t *testing.T, what, want, got string) {
	t.Helper()
	if want == got {
		return
	}
	at := 0
	for at < min(len(want), len(got)) && want[at] == got[at] {
		at++
	}
	around := func(text string) string { return text[max(0, at-120):min(len(text), at+400)] }
	t.Errorf("other %s, from byte %d\nPHP: %s\nGo:  %s", what, at, around(want), around(got))
}
