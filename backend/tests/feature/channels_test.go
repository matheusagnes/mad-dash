package feature_test

import (
	"archive/zip"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"io"
	stdmaps "maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/engine/lake"
	"app/exports"
	"app/models"
	"app/tests"
	"app/webhooks"
)

// The customers of the test. The names that start with qx are for nobody but Ana. Eva reads
// the south and Leo the north, and what is of the other one has words and numbers that
// nothing else has.
const customers = `CREATE TABLE customers (id INTEGER, place TEXT, person TEXT, total INTEGER, qxpay INTEGER, qxdoc TEXT, day DATE);
	INSERT INTO customers VALUES
		(1, 'southside', 'Sofia Southern', 110011, 5510001, 'paper-5510', '2026-01-02'),
		(2, 'southside', 'Saul Southern', 220022, 5510002, 'paper-5511', '2026-01-03'),
		(3, 'northside', 'Nina Northern', 440044, 5510003, 'paper-5512', '2026-01-04'),
		(4, 'westside', 'Wanda Western', 880088, 5510004, 'paper-5513', '2026-01-05');
	CREATE TABLE qxvault (id INTEGER, code TEXT);
	INSERT INTO qxvault VALUES (1, 'paper-7700')`

// secrets are what neither may ever get, and what each may not.
var (
	secrets = []string{"qxrich", "qxpaid", "qxgone", "qxpay", "qxdoc", "qxvault", "qxmoney", "qxhalf", "qxcode", "secret label", "secret total", "55100", "paper-", "western", "westside", "880088", "1650165"}
	ofSouth = []string{"southside", "southern", "110011", "220022", "330033"}
	ofNorth = []string{"northside", "northern", "440044"}
)

func customerModel() map[string]any {
	field := func(name, kind string) map[string]any {
		return map[string]any{"name": name, "type": kind, "table": "c", "column": name}
	}
	pay := field("qxpay", "number")
	pay["label"] = "Secret label"

	return map[string]any{
		"primary": "c", "tables": []any{map[string]any{"alias": "c", "name": "customers"}},
		"fields": []any{
			field("place", "string"), field("person", "string"), field("total", "number"), field("day", "date"), pay, field("qxdoc", "string"),
			map[string]any{"name": "qxhalf", "type": "number", "expression": "qxpay / 2"},
		},
		"metrics": []any{
			map[string]any{"name": "revenue", "agg": "sum", "field": "total"},
			map[string]any{"name": "people", "agg": "count", "field": "place"},
			map[string]any{"name": "qxmoney", "label": "Secret total", "agg": "sum", "field": "qxhalf"},
			map[string]any{"name": "qxpaid", "agg": "count", "field": "place", "filter": []any{map[string]any{"segment": "qxrich"}}},
		},
		"segments": []any{
			map[string]any{"name": "busy", "filter": []any{map[string]any{"field": "total", "op": ">", "value": 1}}},
			map[string]any{"name": "qxrich", "filter": []any{map[string]any{"field": "qxpay", "op": ">", "value": 1}}},
		},
	}
}

type market struct {
	t             *testing.T
	client        *laraveltest.Client
	model         *mind
	ana, eva, leo tests.Person
	source        models.DataSource
	dataset       string
	boxes         string            // a model of a table that has no rule
	raw           string            // a model made of SQL
	places        map[string]string // in the addresses: their ULIDs
	packed        string            // a dashboard that can be exported: nothing on it reads two sources
	cards         map[string]string
	board         string
	hook          *receiver
	secrets       []string // what is only for Ana
	connection    string   // to another service, which Ana made
	account       string   // what is read through it
}

func TestNoChannelGivesWhatARuleHides(t *testing.T) {
	m := openMarket(t, nil)
	// It hears of all that the other parts do.
	system := listen(t)
	hook := system.tell(t, m.client, m.ana.Token, webhooks.Events...)

	t.Run("reads", m.reads)
	t.Run("questions", m.questions)
	t.Run("names", m.names)
	t.Run("saved questions", m.readers)
	t.Run("tools", m.agents)
	t.Run("assistant", m.assistant)
	t.Run("deliveries", m.deliveries)
	t.Run("files", m.files)
	t.Run("outside", m.outside)
	t.Run("webhooks", func(t *testing.T) { m.webhooks(t, system, hook) })
}

var (
	anyULID   = regexp.MustCompile(`[0-9A-HJKMNP-TV-Z]{26}`)
	lowerULID = regexp.MustCompile(`\b[0-7][0-9a-hjkmnp-tv-z]{25}\b`)
)

// webhooks go to another system, where nobody knows who reads them: no message may have what a
// rule hides from anybody, not even when it was Ana who did it. What is stored is what is sent.
func (m *market) webhooks(t *testing.T, system *listener, hook madeHook) {
	hidden := slices.Concat(secrets, ofSouth, ofNorth)
	clean := func(what, body string) {
		t.Helper()
		body = strings.ToLower(anyULID.ReplaceAllString(body, "")) // which could have any number
		for _, word := range hidden {
			if at := strings.Index(body, word); at >= 0 {
				t.Errorf("%s has %q: …%s…", what, word, body[max(0, at-160):min(len(body), at+80)])

				return
			}
		}
	}
	heard := map[string]bool{}
	for _, one := range system.all() {
		heard[one.Event] = true
		clean("a message about "+one.Event, one.body)
	}
	stored, err := model.Query[models.WebhookDelivery]().Get(m.client.Context())
	if err != nil || len(stored) == 0 {
		t.Fatalf("%d messages are stored (%v)", len(stored), err)
	}
	for i := range stored {
		clean("the stored message about "+stored[i].Event, stored[i].Body)
	}
	for _, event := range []string{
		webhooks.DashboardPublished, webhooks.DashboardViewed, webhooks.FileReady, webhooks.FileDownloaded, webhooks.SubscriptionSent, webhooks.AlertTriggered,
	} {
		if !heard[event] {
			t.Errorf("nothing was told of %s, so the test proves nothing about it", event)
		}
	}
	for _, address := range []string{hooks + "/" + hook.ULID, hooks + "/" + hook.ULID + "/deliveries"} {
		clean(address, m.client.WithToken(m.ana.Token).Get(address).AssertOK().Body)
		for _, person := range []tests.Person{m.eva, m.leo} {
			refused(t, m.client.WithToken(person.Token).Get(address), http.StatusForbidden, "auth.forbidden")
		}
	}
}

func openMarket(t *testing.T, more map[string]string) *market {
	t.Helper()
	m := &market{t: t, model: speaks(t), hook: receive(t), cards: map[string]string{}, secrets: secrets}
	settings := map[string]string{"MD_NOTIFY_BACKOFF_MS": "1", "MD_NOTIFY_ATTEMPTS": "1", "MD_SQLITE_ROOT": filepath.Dir(t.TempDir()), "MD_CONNECTORS_PRIVATE_NETWORKS": "true"}
	stdmaps.Copy(settings, more)
	m.client = assisted(t, m.model, settings)
	m.ana = tests.Join(t, m.client, "ana@example.com", models.Owner, nil)
	m.eva = tests.Join(t, m.client, "eva@example.com", models.Editor, &m.ana.Organization)
	m.leo = tests.Join(t, m.client, "leo@example.com", models.Viewer, &m.ana.Organization)
	m.source = connect(t, m.client, m.ana, nil)
	(&told{t: t, source: m.source}).exec(customers)

	owner := m.client.WithToken(m.ana.Token)
	made := func(address string, body any) string {
		t.Helper()

		return ulidOf(t, owner.PostJSON(address, body).AssertStatus(http.StatusCreated).Body)
	}
	_, dataset := modeled(t, m.client, m.ana, m.source, customerModel())
	m.dataset = dataset.ULID
	card := func(name, kind string, spec map[string]any) {
		body := map[string]any{"name": name, "kind": kind, "spec": spec, "datasetUlid": m.dataset}
		if kind == "sql" {
			delete(body, "datasetUlid")
			body["dataSourceUlid"] = m.source.ULID
		}
		m.cards[name] = made(widgets, body)
	}
	by := func(field, metric string) map[string]any {
		return map[string]any{
			"query":   map[string]any{"dimensions": []any{map[string]any{"field": field}}, "metrics": []string{metric}},
			"display": map[string]any{"type": "table"},
		}
	}
	card("open", "model", by("place", "revenue"))
	card("persons", "model", by("person", "revenue"))
	card("closed", "model", by("place", "qxmoney"))
	// Its author opened what is hidden from the others now.
	clicked := by("place", "revenue")
	clicked["display"] = map[string]any{
		"type": "table",
		"drill": map[string]any{
			"enabled": true, "mode": "levels", "levels": []string{"qxdoc", "person"},
			"columns": map[string]any{"revenue": map[string]any{"mode": "filter", "emit": []any{map[string]any{"from": "place", "as": "where"}}}},
		},
		"points": map[string]any{"by": []string{"qxdoc", "day"}, "records": []string{"qxpay", "qxdoc", "place"}, "outside": []string{"by", "records", "zoom", "filter"}},
	}
	card("clicked", "model", clicked)
	card("steps", "model", inSteps("person", "total", map[string]any{"filters": []any{map[string]any{"field": "x", "op": ">", "value": 1}}}))
	card("three steps", "model", inSteps("person", "total", map[string]any{}, map[string]any{
		"dimensions": []string{"person"}, "measures": []any{map[string]any{"name": "y", "agg": "max", "field": "x"}}, "metrics": []string{"y"},
	}))
	card("closed steps", "model", inSteps("place", "qxpay", map[string]any{}, map[string]any{}))
	card("closed in the last step", "model", inSteps("qxdoc", "total", map[string]any{}, map[string]any{
		"columns": []any{map[string]any{"name": "z", "type": "string", "expression": "upper(qxdoc)"}},
	}))
	joined := func(source map[string]any, by, field string) map[string]any {
		return map[string]any{"display": map[string]any{"type": "table"}, "query": map[string]any{
			"joins":      []any{map[string]any{"name": "o", "source": source, "on": []any{map[string]any{"left": by, "right": by}}}},
			"dimensions": []string{"o__" + field}, "metrics": []string{"revenue"},
		}}
	}
	card("joined", "model", joined(map[string]any{"table": "customers"}, "place", "person"))
	card("joined to an answer", "model", joined(map[string]any{"widget": m.cards["persons"]}, "person", "person"))
	card("joined to what is hidden", "model", joined(map[string]any{"table": "customers"}, "place", "qxdoc"))
	card("joined to a hidden answer", "model", joined(map[string]any{"widget": m.cards["closed"]}, "place", "qxmoney"))
	card("rich", "model", tableOf("place", "revenue"))
	owner.PatchJSON(widgets+"/"+m.cards["rich"], map[string]any{"spec": within("qxrich")}).AssertOK()
	// What they were once has names that they do not have now.
	card("changed", "model", by("place", "qxmoney"))
	owner.PatchJSON(widgets+"/"+m.cards["changed"], map[string]any{"spec": within("busy")}).AssertOK()
	once := customerModel()
	once["metrics"] = append(once["metrics"].([]any), map[string]any{"name": "qxgone", "agg": "max", "field": "qxpay"})
	owner.PatchJSON("/api/v1/datasets/"+m.dataset, map[string]any{"definition": once}).AssertOK()
	owner.PatchJSON("/api/v1/datasets/"+m.dataset, map[string]any{"definition": customerModel()}).AssertOK()
	// What it draws names columns that are not in its question any more.
	styled := by("place", "revenue")
	styled["display"] = map[string]any{"type": "table", "style": map[string]any{
		"conditions": []any{map[string]any{"col": "qxmoney", "kind": "scale"}},
		"goals":      []any{map[string]any{"col": "qxmoney", "of": "revenue"}},
		"formats":    map[string]any{"qxdoc": map[string]any{"kind": "number"}},
	}}
	card("styled", "model", styled)
	m.dataset = made("/api/v1/datasets", map[string]any{"name": "Boxes", "dataSourceUlid": m.source.ULID, "definition": map[string]any{
		"primary": "v", "tables": []any{map[string]any{"alias": "v", "name": "qxvault"}},
		"fields":  []any{map[string]any{"name": "qxcode", "type": "string", "table": "v", "column": "code"}},
		"metrics": []any{map[string]any{"name": "boxes", "agg": "count", "field": "qxcode"}},
	}})
	card("boxes", "model", by("qxcode", "boxes"))
	m.boxes, m.dataset = m.dataset, dataset.ULID
	// The search finds names that not everybody reads, and codes that are hidden.
	for ulid, field := range map[string]string{m.dataset: "person", m.boxes: "qxcode"} {
		owner.PatchJSON("/api/v1/datasets/"+ulid, map[string]any{"searchField": field}).AssertOK()
	}
	owner.PatchJSON("/api/v1/datasets/"+m.dataset+"/metrics/revenue", map[string]any{"dimensions": []string{"qxdoc", "place"}, "library": true}).AssertOK()
	owner.PatchJSON("/api/v1/datasets/"+m.dataset+"/metrics/qxmoney", map[string]any{"library": true}).AssertOK()
	// The label of a hidden column would head the table, and its values would name the series.
	split := func(second string) map[string]any {
		spec := by("place", "revenue")
		spec["query"].(map[string]any)["dimensions"] = []any{map[string]any{"field": "place"}, map[string]any{"field": second}}
		spec["display"] = map[string]any{"type": "bars"}

		return spec
	}
	card("split", "model", split("person"))
	card("split by what is hidden", "model", split("qxdoc"))
	filtered := []any{
		map[string]any{"name": "least", "type": "number", "column": "qxpay", "op": ">", "default": 5510000},
		map[string]any{"name": "spots", "type": "string", "multiple": true},
	}
	m.raw = made("/api/v1/datasets", map[string]any{"name": "In SQL", "dataSourceUlid": m.source.ULID, "definition": map[string]any{
		"base": "sql", "sql": "SELECT * FROM customers WHERE :least [[AND place IN (:spots)]]", "params": filtered,
		"fields":  []any{map[string]any{"name": "place", "type": "string", "column": "place"}},
		"metrics": []any{map[string]any{"name": "lines", "agg": "count", "field": "*"}},
	}})
	m.dataset = m.raw
	card("of SQL", "model", by("place", "lines"))
	m.dataset = dataset.ULID
	card("asked", "sql", map[string]any{
		"sql":     "SELECT place, qxpay FROM customers WHERE :least [[AND place IN (:spots)]] [[AND qxdoc = :qxdoc]]",
		"params":  append(slices.Clone(filtered), map[string]any{"name": "qxdoc", "label": "Secret label", "type": "string"}),
		"display": map[string]any{"type": "table"},
	})
	card("raw", "sql", map[string]any{"sql": "SELECT place, qxpay FROM customers", "display": map[string]any{"type": "table"}})

	m.packed = strings.TrimPrefix(arranged(t, m.client, m.ana, "Packed", m.cards["open"], m.cards["closed"], m.cards["boxes"], m.cards["styled"]), dashboards+"/")
	m.board = arranged(t, m.client, m.ana, "Customers")
	layout := showing(m.cards["open"], m.cards["steps"], m.cards["three steps"], m.cards["closed steps"], m.cards["closed in the last step"],
		m.cards["joined"], m.cards["joined to an answer"], m.cards["joined to what is hidden"], m.cards["joined to a hidden answer"], m.cards["persons"], m.cards["closed"], m.cards["boxes"], m.cards["raw"], m.cards["styled"], m.cards["rich"], m.cards["changed"],
		m.cards["split"], m.cards["split by what is hidden"], m.cards["of SQL"], m.cards["asked"], m.cards["clicked"])
	layout["items"].([]any)[0].(map[string]any)["bindings"] = map[string]any{
		"where": map[string]string{"target": "field", "field": "place", "op": "="},
		"paper": map[string]string{"target": "field", "field": "qxdoc", "op": "="},
	}
	owner.PatchJSON(m.board, map[string]any{"layout": layout, "filters": []any{
		map[string]any{"key": "where", "label": "Where", "type": "select", "optionsSource": map[string]any{"dataset": m.dataset, "field": "place", "by": map[string]string{"paper": "qxdoc"}}},
		map[string]any{"key": "paper", "label": "Paper", "type": "select", "optionsSource": map[string]any{"dataset": m.dataset, "field": "qxdoc"}},
		map[string]any{"key": "spots", "label": "Spots", "type": "select", "multiple": true, "optionsSource": map[string]any{"dataset": m.raw, "field": "place"}},
	}}).AssertOK()
	owner.PostJSON(m.board+"/publish", nil).AssertOK()
	link := owner.PostJSON(m.board+"/public-link", nil).AssertStatus(http.StatusCreated).Body
	var shared struct{ Data struct{ Token string } }
	if err := json.Unmarshal([]byte(link), &shared, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	made("/api/v1/datasets/"+m.dataset+"/rollups", map[string]any{
		"name": "Daily", "schedule": daily, "definition": map[string]any{
			"dimensions": []string{"place", "qxdoc"}, "metrics": []string{"revenue", "qxmoney"}, "timeDimension": nil, "filters": []any{},
		},
	})

	goal := made(goals, map[string]any{"name": "Wanted", "dataset": m.dataset, "metric": "qxmoney", "field": "day"})
	owner.PutJSON(goals+"/"+goal+"/values", amounts("year", "2026-01-01", 5510009, "year", "2027-01-01", 5510009)).AssertOK()

	board := strings.TrimPrefix(m.board, dashboards+"/")
	token, _ := issued(t, m.client, m.ana, board, map[string]any{"ttl": 40 * 24 * 3600})
	channel := made(channels, map[string]any{"type": "webhook", "name": "Ops", "config": map[string]any{"url": m.hook.url}})

	m.connection, m.account = m.connects()

	group := made("/api/v1/organizations/current/groups", map[string]any{"name": "Sales", "userIds": []string{m.eva.User.ULID, m.leo.User.ULID}, "description": ""})
	owner.PutJSON("/api/v1/organizations/members/"+m.leo.User.ULID+"/attributes", map[string]any{
		"attributes": []any{map[string]any{"name": "area", "values": []string{"northside"}}},
	}).AssertOK()
	rules := policy{t, owner, "/api/v1/datasources/" + m.source.ULID + "/row-policy"}
	rules.save([]map[string]any{{
		"name": "customers", "mode": "filter", "column": "place", "attribute": "area",
		"grants": []map[string]any{to("user", m.eva.User.ULID, "southside")},
		"hidden": []map[string]any{
			{"column": "qxpay", "everyone": false, "groups": []string{group}},
			{"column": "qxdoc", "everyone": true, "groups": []string{}},
		},
	}})
	// Ana reads everything first, so what is kept has it all.
	for _, one := range m.cards {
		owner.Get(widgets + "/" + one + "/render").AssertOK()
	}
	owner.PutJSON(rules.url+"/protection", map[string]any{"mode": "rules", "baseline": rules.baseline(), "open": []any{}}).AssertOK()

	m.places = map[string]string{"dashboard": board, "token": shared.Data.Token, "embed": token, "channel": channel, "goal": goal, "copy": m.copied()}
	if t.Failed() {
		t.FailNow() // nothing below would mean anything
	}

	return m
}

// connects reads the table of another service, whose names are hidden too.
func (m *market) connects() (connection, account string) {
	m.t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `[{"id": 1, "qxpay": 5510001, "place": "westside"}]`)
	}))
	m.t.Cleanup(server.Close)
	owner := m.client.WithToken(m.ana.Token)
	connection = ulidOf(m.t, owner.PostJSON(connecting+"/connections", map[string]any{
		"connector": "rest", "fields": map[string]any{"url": server.URL, "auth": "none"},
	}).AssertStatus(http.StatusCreated).Body)
	added := owner.PostJSON(connecting+"/accounts", map[string]any{
		"connection": connection, "hours": 24, "dataSourceName": "Elsewhere", "accounts": []any{map[string]any{"name": "Client qxclient", "options": linkedTable}},
	}).AssertStatus(http.StatusCreated).Body

	return connection, regexp.MustCompile(`"ulid":"([^"]+)"`).FindStringSubmatch(added)[1]
}

const connecting = "/api/v1/connectors"

var linkedTable = map[string]any{"table": "sales", "path": "sales", "columns": []any{
	map[string]any{"name": "id", "from": "id", "type": "integer"}, map[string]any{"name": "qxpay", "from": "qxpay", "type": "integer"},
}}

// copied is a table that was in the lake before it had rules. The number of its rows is one of
// the secrets too.
func (m *market) copied() string {
	m.t.Helper()
	ctx, run := m.client.Context(), &models.LakeRun{
		OrganizationID: m.ana.Organization.ID, DataSourceID: m.source.ID, Kind: models.LakeWhole, Status: models.LakePublished, RowsRead: 880088,
		ReadyAt: date.Now(m.client.Context()),
	}
	table := &models.LakeTable{
		OrganizationID: m.ana.Organization.ID, DataSourceID: m.source.ID, SourceTable: "customers", Name: "customers", Label: "Customers",
		Mode: models.LakeWhole, Rows: new(int64(880088)), Columns: db.JSON[[]lake.Column]{V: []lake.Column{{Name: "qxpay", Type: lake.Integer}}},
		Key: db.JSON[[]string]{V: []string{}}, Checks: db.JSON[[]lake.Check]{V: []lake.Check{}},
	}
	if err := model.Create(ctx, table); err != nil {
		m.t.Fatal(err)
	}
	run.LakeTableID = table.ID
	if err := model.Create(ctx, run); err != nil {
		m.t.Fatal(err)
	}

	return table.ULID
}

// check fails when a person gets what they may not. It tells whether what they got has
// anything that only Ana may read.
func (m *market) check(t *testing.T, name string, person *tests.Person, body string) (tells bool) {
	t.Helper()
	body = lowerULID.ReplaceAllString(strings.ToLower(body), "") // which could have any two letters
	hidden := slices.Clone(m.secrets)
	switch person {
	case &m.eva:
		hidden = append(hidden, ofNorth...)
	case &m.leo:
		hidden = append(hidden, ofSouth...)
	}
	for _, word := range hidden {
		at := strings.Index(body, word)
		if at < 0 {
			continue
		}
		tells = true
		if person != &m.ana {
			t.Errorf("%s gives %q to %s: …%s…", name, word, person.User.Name, body[max(0, at-160):min(len(body), at+80)])

			return true
		}
	}

	return tells
}

func (m *market) people() []*tests.Person { return []*tests.Person{&m.ana, &m.eva, &m.leo} }

// loud are the routes that must have something to hide, or the test looks at nothing.
var loud = strings.Fields(`
	/api/v1/browse/tables /api/v1/browse/tables/preview /api/v1/browse/tables/profile /api/v1/browse/business-kits/fields
	/api/v1/dashboards/{ulid} /api/v1/dashboards/{ulid}/versions/{version} /api/v1/datasets /api/v1/datasets/{ulid}
	/api/v1/datasets/{ulid}/versions /api/v1/datasets/{ulid}/versions/{version} /api/v1/lineage/datasets/{ulid}/usage
	/api/v1/datasets/metrics /api/v1/datasets/{ulid}/metrics/{metric} /api/v1/browse/tables/dictionary /api/v1/search/records
	/api/v1/widgets/{ulid}/versions/{version} /api/v1/datasets/{ulid}/field-values /api/v1/datasets/{ulid}/rollups /api/v1/datasources/{ulid}/schema
	/api/v1/lineage/graph /api/v1/questions/source /api/v1/metadata/datasources/{ulid}/tables /api/v1/metadata/datasources/{ulid}/columns
	/api/v1/connectors/accounts /api/v1/connectors/accounts/{account} /api/v1/query-runs/{queryRun} /api/v1/semantic-code/archive /api/v1/solution-packages/export /api/v1/widgets/{ulid}
	/api/v1/widgets/{ulid}/render /api/v1/widgets/{ulid}/summary /api/v1/widgets/{ulid}/question /api/v1/datasources/{ulid}/row-policy
	/api/v1/goals /api/v1/goals/{goal} /api/v1/goals/{goal}/now
	/api/v1/lake/tables /api/v1/lake/tables/{ulid} /api/v1/lake/tables/{ulid}/runs`)

// quiet are the routes with a part to fill in that have nothing of the customers, or that
// another part of the test looks at. A new route is tried by itself when it is about a
// connection, a model, a card or a dashboard. Any other fails the test until it is here.
// What is written needs a database that is a server: writes_test.go has the rules on one.
var quiet = strings.Fields(`
	/api/v1/ai/conversations/{conversation} /api/v1/ai/reviews/{conversation} /api/v1/ai/studies/{ulid} /api/v1/ai/studies/{ulid}/file
	/api/v1/exports/{ulid} /api/v1/exports/{ulid}/file /api/v1/live
	/api/v1/widgets/{widget}/closed-reports /api/v1/widgets/{widget}/closed-reports/{report}/file
	/api/v1/widgets/{widget}/documents /api/v1/widgets/{widget}/documents/fields /api/v1/widgets/{widget}/documents/starter
	/api/v1/widgets/{widget}/documents/{document}/file

	/api/v1/auth/saml/{connection}/login /api/v1/auth/saml/{connection}/metadata /api/v1/auth/saml/{connection}/logout
	/api/v1/auth/social/{provider}/callback /api/v1/auth/social/{provider}/redirect /api/v1/invitations/{token}
	/api/v1/me/llm-keys/{provider}/models /api/v1/mcp/tokens/{id}/logs /api/v1/organizations/current/api-keys/{id}/opened
	/api/v1/organizations/current/api-keys/{id}/usage /api/v1/webhooks/{ulid} /api/v1/webhooks/{ulid}/deliveries
	/api/v1/organizations/members/{userUlid}/attributes /api/v1/organizations/members/{userUlid}/second-factor
	/api/v1/organizations/members/{userUlid}/sessions /api/v1/notification-channels/{channel}/whatsapp
	/api/v1/organizations/current/translations/{locale}
	/api/v1/collections/{ulid} /api/v1/collections/{ulid}/access /api/v1/customers/{ulid} /api/v1/templates/{ulid} /api/v1/governance/verifications/{type}/{ulid}
	/api/v1/dashboards/{ulid}/pictures/{picture} /api/v1/dashboards/{ulid}/live/{item}
	/api/v1/browse/xray/{ulid} /api/v1/timelines/{ulid} /api/v1/snippets/{ulid}
	/api/v1/transforms/{ulid} /api/v1/transforms/{ulid}/runs /api/v1/transform-plans/{ulid} /api/v1/transforms/{ulid}/inspection
	/api/v1/timelines/{ulid}/links /api/v1/timelines/{ulid}/embed/sites
	/api/v1/writes/{ulid} /api/v1/writes/{ulid}/records /api/v1/writes/{ulid}/changes
	/api/v1/connectors/accounts/{account}/health /api/v1/campaigns/changes/{change} /api/v1/campaigns/accounts/{account}/campaigns /api/v1/campaigns/accounts/{account}/creatives /api/v1/campaigns/logins/{login}/accounts
	/api/v1/posts/{post} /api/v1/posts/files/{file}/content /api/v1/posts/logins/{login}/profiles /api/v1/posts/logins/{login}/files /api/v1/posts/profiles/{profile}/choices
	/api/v1/transforms/{ulid}/versions`)

// refusing are the ones that have no answer here: nobody can be let out of the organization
// to read what has rules, nor copy it or expect one number of it, a card in SQL asks nothing that the explorer knows, and
// the rest is not turned on.
var refusing = strings.Fields(`
	/api/v1/dashboards/{ulid}/public-link /api/v1/dashboards/{ulid}/integration /api/v1/metrics /api/v1/metrics/processes /api/v1/mcp/authorization
	/api/v1/auth/oidc/redirect /api/v1/organizations/current/operational-diagnostics /api/v1/widgets/{ulid}/question
	/api/v1/lake/datasources/{ulid}/table /api/v1/lake/datasources/{ulid}/pace /api/v1/ai/reviews /api/v1/referrals
	/api/v1/datasets/{ulid}/tests`)

// queries are what some routes need to be asked for.
func (m *market) queries() map[string][]string {
	table := "datasource=" + m.source.ULID + "&table="
	board := "dash=" + m.places["dashboard"]

	return map[string][]string{
		"/api/v1/browse/business-kits/fields":         {table + "customers"},
		"/api/v1/browse/tables":                       {"datasource=" + m.source.ULID},
		"/api/v1/browse/tables/preview":               {table + "customers", table + "qxvault"},
		"/api/v1/browse/tables/profile":               {table + "customers", table + "qxvault"},
		"/api/v1/browse/tables/dictionary":            {table + "customers", table + "qxvault"},
		"/api/v1/search/records":                      {"q=ern", "q=paper"},
		"/api/v1/dashboards/{ulid}":                   {"", "mode=draft"},
		"/api/v1/datasets/{ulid}/field-values":        {"field=place", "field=person", "field=place&search=side"},
		"/api/v1/lake/datasources/{ulid}/table":       {"table=customers", "table=qxvault"},
		"/api/v1/lake/tables/{ulid}/period":           {"column=qxpay&from=2026-01-01&to=2026-01-02"},
		"/api/v1/lineage/counts":                      {"type=dataset", "type=widget"},
		"/api/v1/lineage/graph":                       {"node=dataset:" + m.dataset, "node=widget:" + m.cards["closed"], "node=widget:" + m.cards["boxes"], "node=datasource:" + m.source.ULID},
		"/api/v1/lineage/impact":                      {"node=dataset:" + m.dataset},
		"/api/v1/metadata/datasources/{ulid}/columns": {"table=customers", "table=qxvault"},
		"/api/v1/operations/content":                  {"problem=failing", "problem=duplicated", "problem=broken"},
		"/api/v1/questions/joins":                     {"model=" + m.dataset, "model=" + m.boxes, "widget=" + m.cards["closed"]},
		"/api/v1/questions/source":                    {"model=" + m.dataset, "widget=" + m.cards["closed"], "widget=" + m.cards["persons"], "table=customers&dataSource=" + m.source.ULID},
		"/api/v1/search":                              {"q=qx", "q=customers", "q=qx&limit=50", "types=widgets&verified=0"},
		"/api/v1/solution-packages/export":            {"dashboard=" + m.packed},
		"/api/v1/widgets/{ulid}/render":               {"", board, board + "&points=1", board + "&reading=" + url.QueryEscape(`{"size":1}`), board + "&filters=" + url.QueryEscape(`{"spots":"westside,northside"}`)},
		"/api/v1/widgets/{ulid}/summary":              {"reading={}&column=revenue", board + "&reading={}&column=place", "reading={}&column=person"},
	}
}

// TestNobodyBringsBackWhatIsHiddenFromThem is about a model and a card that have nothing hidden
// now, and had.
func TestNobodyBringsBackWhatIsHiddenFromThem(t *testing.T) {
	m := openMarket(t, nil)
	owner, eva := m.client.WithToken(m.ana.Token), m.client.WithToken(m.eva.Token)
	was, is := customerModel(), customerModel()
	was["fields"], was["metrics"], was["segments"] = was["fields"].([]any)[:5], []any{
		was["metrics"].([]any)[0], map[string]any{"name": "qxsum", "agg": "sum", "field": "qxpay"},
	}, was["segments"].([]any)[:1]
	is["fields"], is["metrics"], is["segments"] = is["fields"].([]any)[:4], is["metrics"].([]any)[:1], is["segments"].([]any)[:1]
	model := "/api/v1/datasets/" + ulidOf(t, owner.PostJSON("/api/v1/datasets", map[string]any{"name": "Small", "dataSourceUlid": m.source.ULID, "definition": was}).AssertStatus(http.StatusCreated).Body)
	card := widgets + "/" + ulidOf(t, owner.PostJSON(widgets, map[string]any{
		"name": "Small", "kind": "model", "datasetUlid": strings.TrimPrefix(model, "/api/v1/datasets/"), "spec": tableOf("place", "qxsum"),
	}).AssertStatus(http.StatusCreated).Body)
	owner.PatchJSON(card, map[string]any{"spec": tableOf("place", "revenue")}).AssertOK()
	owner.PatchJSON(model, map[string]any{"definition": is}).AssertOK()

	const code = "auth.forbidden"
	for _, one := range []string{model, card} {
		contains(t, eva.Get(one+"/versions/2").AssertOK().Body, "revenue")
		refused(t, eva.Get(one+"/versions/1"), http.StatusForbidden, code)
		refused(t, eva.PostJSON(one+"/versions/1/restore", map[string]any{"anyway": true}), http.StatusForbidden, code)
		if body := eva.Get(one + "/versions").AssertOK().Body; strings.Contains(body, "qx") {
			t.Errorf("the list of versions names what is hidden: %s", body)
		}
		contains(t, owner.Get(one+"/versions/1").AssertOK().Body, "qxsum")
	}
	contains(t, eva.Get(model+"/versions?name=qxsum").AssertOK().Body, `"total":0`)
	contains(t, owner.Get(model+"/versions?name=qxsum").AssertOK().Body, `"total":1`)
	refused(t, eva.PostJSON(model+"/versions/1/restore", map[string]any{"name": "qxsum", "anyway": true}), http.StatusForbidden, code)
	eva.PostJSON(model+"/versions/2/restore", nil).AssertOK()
}

func ofSalaries(source string) map[string]any {
	return map[string]any{"dataSourceUlid": source, "block": "qxsalaries", "flow": map[string]any{
		"result": "qxsalaries", "blocks": []any{map[string]any{"id": "qxsalaries", "kind": "table", "from": []any{}}},
	}}
}

var toFill = regexp.MustCompile(`\{[^}]+\}`)

// fill gives the addresses of a route: the one of each thing that it can be about.
func (m *market) fill(uri string) []string {
	about := map[string][]string{
		"/dashboards/{": {m.places["dashboard"]}, "/datasets/{": {m.dataset, m.boxes, m.raw}, "/datasources/{": {m.source.ULID},
		"/widgets/{": slices.Sorted(stdmaps.Values(m.cards)), "/query-runs/{": m.runs(), "/lake/tables/{": {m.places["copy"]}, "/lake/plans/{": {m.places["plan"]},
		"/goals/{": {m.places["goal"]}, "/connections/{connection": {m.connection}, "/accounts/{account": {m.account},
	}
	if !strings.Contains(uri, "{") {
		return []string{uri}
	}
	if strings.Contains(uri, "{metric}") {
		return m.metrics(uri)
	}
	if of, isOfCard := strings.CutSuffix(uri, "/notices/cards/{widget}"); isOfCard {
		var filled []string
		for _, card := range slices.Sorted(stdmaps.Values(m.cards)) {
			filled = append(filled, m.fill(of)[0]+"/notices/cards/"+card)
		}

		return filled
	}
	for before, values := range about {
		at := strings.Index(uri, before)
		if at < 0 {
			continue
		}
		filled := []string{}
		for _, value := range values {
			if value == "" { // this market has none
				continue
			}
			address := uri[:at] + toFill.ReplaceAllString(uri[at:at+strings.Index(uri[at:], "}")+1], value) + uri[at+strings.Index(uri[at:], "}")+1:]
			address = strings.NewReplacer("{version}", "1", "/{table}/rows", "/sales/rows").Replace(address)
			for _, filter := range []string{"where", "paper", "spots"} {
				if one := strings.ReplaceAll(address, "{key}", filter); !slices.Contains(filled, one) {
					filled = append(filled, one)
				}
			}
		}

		return filled
	}

	return nil
}

// metrics gives the address of each metric of each model.
func (m *market) metrics(uri string) []string {
	datasets, err := model.Query[models.Dataset]().WhereIn("ulid", []string{m.dataset, m.boxes, m.raw}).Get(m.client.Context())
	if err != nil {
		m.t.Fatal(err)
	}
	addresses := []string{}
	for i := range datasets {
		var definition struct {
			Metrics []struct {
				Name string `json:"name"`
			} `json:"metrics"`
		}
		if err := json.Unmarshal([]byte(datasets[i].Definition), &definition); err != nil {
			m.t.Fatal(err)
		}
		for _, metric := range definition.Metrics {
			addresses = append(addresses, strings.NewReplacer("{ulid}", datasets[i].ULID, "{metric}", metric.Name).Replace(uri))
		}
	}

	return addresses
}

func (m *market) runs() []string {
	runs, err := db.Table("query_runs").Pluck[int64](m.client.Context(), "id")
	if err != nil {
		m.t.Fatal(err)
	}
	ids := make([]string, len(runs))
	for i, run := range runs {
		ids[i] = fmt.Sprint(run)
	}

	return ids
}

func (m *market) reads(t *testing.T) {
	m.client.WithToken(m.ana.Token).PutJSON(assistantSettings, map[string]any{"readable": true}).AssertOK()
	// What each one ran is in the history, and only there for them.
	for _, person := range m.people() {
		m.client.WithToken(person.Token).Get(widgets + "/" + m.cards["open"] + "/render")
	}
	// Each one does read their own part.
	for person, sum := range map[*tests.Person]string{&m.eva: `"revenue":330033`, &m.leo: `"revenue":440044`} {
		contains(t, m.client.WithToken(person.Token).Get(widgets+"/"+m.cards["open"]+"/render").AssertOK().Body, sum)
		contains(t, m.client.WithToken(person.Token).Get(widgets+"/"+m.cards["closed"]+"/render").Body, "This needs a permission that you do not have.")
	}
	// A filter of SQL is refused with the SQL, and its options are not there.
	for _, person := range []*tests.Person{&m.eva, &m.leo} {
		as := m.client.WithToken(person.Token)
		for _, name := range []string{"asked", "of SQL"} {
			refused(t, as.Get(widgets+"/"+m.cards[name]+"/render?dash="+m.places["dashboard"]+"&filters="+url.QueryEscape(`{"spots":"southside"}`)), http.StatusForbidden, "auth.forbidden")
			contains(t, as.Get(widgets+"/"+m.cards[name]).AssertOK().Body, `"params":[]`)
		}
		if got, none := as.Get(m.board+"/filters/spots/options"), as.Get(m.board+"/filters/nothing/options"); got.Status != none.Status || got.Body != none.Body {
			t.Errorf("the options that come from SQL are told apart: %s and %s", got.Body, none.Body)
		}
	}
	// A click opens what the author chose, but for what is hidden, which nobody hears of.
	clicked := func(person *tests.Person, step string) string {
		m.client.Travel(61 * time.Second)

		return m.client.WithToken(person.Token).Get(widgets + "/" + m.cards["clicked"] + "/render?points=1&reading=" + url.QueryEscape(`{"path":[`+step+`]}`)).AssertOK().Body
	}
	contains(t, clicked(&m.ana, ""), `"level":{"field":"qxdoc"`)
	contains(t, clicked(&m.ana, `{"at":{},"records":"revenue"}`), "5510001")
	for _, person := range []*tests.Person{&m.eva, &m.leo} {
		first, records := clicked(person, ""), clicked(person, `{"at":{},"records":"revenue"}`)
		contains(t, first, `"level":{"field":"person"`)
		contains(t, first, `"by":[{"field":"day"`)
		contains(t, records, `"key":"place"`)
		for _, body := range []string{first, records, clicked(person, `{"at":{},"by":{"field":"person"}}`)} {
			m.check(t, "a click", person, body)
		}
	}
	m.everywhere(t, m.queries(), loud)
}

// everywhere asks each one with every route that reads.
func (m *market) everywhere(t *testing.T, queries map[string][]string, loud []string) {
	t.Helper()
	heard := map[string]bool{}
	eachRoute(t, "/api/v1/", func(name, _, _ string) {
		uri, isRead := strings.CutPrefix(name, "GET ")
		if !isRead || slices.Contains(quiet, uri) {
			return
		}
		addresses := m.fill(uri)
		if addresses == nil || len(addresses) > 0 && strings.Contains(addresses[0], "{") {
			t.Errorf("%s is a new way to read: say in the test how, or that it has nothing of the customers", uri)
		}
		asked, isAsked := queries[uri]
		if !isAsked {
			asked = []string{""}
		}
		for _, address := range addresses {
			for _, query := range asked {
				for _, person := range m.people() {
					m.client.Travel(61 * time.Second) // there is a limit of requests
					answer := m.client.WithToken(person.Token).Get(address + "?" + query)
					if person == &m.ana && answer.Status >= 400 && !slices.Contains(refusing, uri) && !strings.Contains(query, "column=") && !strings.HasPrefix(query, "field=") {
						t.Errorf("%s?%s answers %d to an owner: %s", address, query, answer.Status, answer.Body)
					}
					body := unpacked(t, answer)
					if answer.Status >= 400 {
						// The error of a name that is not there repeats what was asked, and says nothing else.
						for _, values := range parsed(t, query) {
							body = strings.ReplaceAll(body, values[0], "")
						}
					}
					if m.check(t, address+"?"+query, person, body) {
						heard[uri] = true
					}
				}
			}
		}
	})
	for _, uri := range loud {
		if !heard[uri] {
			t.Errorf("%s says nothing that is hidden from anybody, so the test proves nothing about it", uri)
		}
	}
}

func parsed(t *testing.T, query string) url.Values {
	t.Helper()
	values, err := url.ParseQuery(query)
	if err != nil {
		t.Fatal(err)
	}

	return values
}

// unpacked is the text of an answer, even of the files inside a ZIP.
func unpacked(t *testing.T, answer *webtest.Response) string {
	t.Helper()
	if !strings.HasPrefix(answer.Body, "PK") {
		return answer.Body
	}
	files, err := zip.NewReader(strings.NewReader(answer.Body), int64(len(answer.Body)))
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, file := range files.File {
		opened, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(opened)
		if err != nil {
			t.Fatal(err)
		}
		all.WriteString(file.Name + "\n")
		all.Write(content)
	}

	return all.String()
}

// writes are the routes that change something and answer with nothing of the customers, or
// with what a route that reads gives, which is looked at there. A new route that is not a
// DELETE has to be here or in questions.
var writes = strings.Fields(`
	POST /api/v1/auth/login POST /api/v1/auth/login/code POST /api/v1/auth/logout POST /api/v1/auth/passkey
	POST /api/v1/auth/passkey/question POST /api/v1/auth/password/forgot POST /api/v1/auth/password/reset
	POST /api/v1/auth/register POST /api/v1/auth/saml/{connection}/acs POST /api/v1/auth/saml/{connection}/logout
	POST /api/v1/invitations/{token}/accept
	POST /api/v1/auth/host POST /api/v1/sso/host-logins PUT /api/v1/sso/host-logins/{ulid}
	POST /api/v1/demo/reset POST /api/v1/demo/sessions
	PUT /api/v1/ai/settings PUT /api/v1/ai/slack POST /api/v1/ai/slack/me/code POST /api/v1/referrals PUT /api/v1/ai/conversations/{conversation}/messages/{message}/rating
	POST /api/v1/ai/org-keys/{provider}/test POST /api/v1/me/llm-keys/{provider}/test
	POST /api/v1/ai/studies POST /api/v1/ai/studies/{ulid}/start POST /api/v1/ai/studies/{ulid}/stop
	PUT /api/v1/ai/org-keys/{provider} PUT /api/v1/me/llm-keys/{provider} POST /api/v1/mcp/tokens PATCH /api/v1/mcp/tokens/{id}
	PUT /api/v1/mcp/config POST /api/v1/mcp/authorization
	POST /api/v1/me/passkeys POST /api/v1/me/passkeys/question POST /api/v1/me/providers/{provider} PUT /api/v1/me/password PUT /api/v1/me/emails PUT /api/v1/me/language POST /api/v1/me/second-factor
	POST /api/v1/me/second-factor/confirm POST /api/v1/me/second-factor/recovery-codes POST /api/v1/me/second-factor/remove
	POST /api/v1/onboarding/intent POST /api/v1/onboarding/reset POST /api/v1/onboarding/sample-data POST /api/v1/onboarding/skip
	POST /api/v1/browse/business-kits/example
	POST /api/v1/onboarding/start POST /api/v1/onboarding/steps/{step}
	PATCH /api/v1/organizations/current POST /api/v1/organizations/current/api-keys POST /api/v1/organizations/current/api-keys/{id}/secret POST /api/v1/organizations/current/groups
	PUT /api/v1/organizations/current/groups/{ulid} PUT /api/v1/organizations/current/groups/{ulid}/members POST /api/v1/organizations/current/invitations
	POST /api/v1/organizations/current/invitations/{ulid}/resend PUT /api/v1/organizations/current/sign-in-rules
	POST /api/v1/spaces POST /api/v1/spaces/{ulid}/enter POST /api/v1/spaces/{ulid}/plan POST /api/v1/spaces/{ulid}/bring
	PUT /api/v1/organizations/current/own-code POST /api/v1/organizations/current/own-code/asked POST /api/v1/organizations/current/own-code/allowed
	PUT /api/v1/organizations/current/mail POST /api/v1/organizations/current/mail/test
	POST /api/v1/organizations/members PATCH /api/v1/organizations/members/{userUlid}
	PUT /api/v1/organizations/members/{userUlid}/attributes PUT /api/v1/organizations/members/{userUlid}/operational-monitoring
	POST /api/v1/webhooks PATCH /api/v1/webhooks/{ulid} POST /api/v1/webhooks/{ulid}/secret POST /api/v1/webhooks/{ulid}/test
	POST /api/v1/webhooks/{ulid}/deliveries/{delivery}/resend
	POST /api/v1/organizations/switch PUT /api/v1/sso/connection POST /api/v1/sso/connection/keypair
	POST /api/v1/sso/connection/metadata POST /api/v1/sso/connection/test POST /api/v1/sso/scim/tokens

	POST /api/v1/collections/mine POST /api/v1/collections/move POST /api/v1/collections/trash
	POST /api/v1/customers PATCH /api/v1/customers/{ulid} POST /api/v1/customers/{ulid}/archive POST /api/v1/customers/{ulid}/reopen
	POST /api/v1/customers/{ulid}/resume PUT /api/v1/customers/{ulid}/team POST /api/v1/customers/{ulid}/people
	PUT /api/v1/datasources/{ulid}/databases PUT /api/v1/customers/overview/indicators
	PUT /api/v1/templates/{ulid} POST /api/v1/templates/{ulid}/plan POST /api/v1/templates/{ulid}/copies
	POST /api/v1/collections PATCH /api/v1/collections/{ulid} PUT /api/v1/collections/{ulid}/access
	PUT /api/v1/governance/favorites/{type}/{ulid} PUT /api/v1/governance/pins/{type}/{ulid} POST /api/v1/governance/pins/order
	PUT /api/v1/governance/verifications/{type}/{ulid} POST /api/v1/trash/{type}/{ulid}/restore
	POST /api/v1/glossary PATCH /api/v1/glossary/{ulid} POST /api/v1/goals POST /api/v1/goals/spreadsheet PATCH /api/v1/goals/{goal} PUT /api/v1/goals/{goal}/values
	POST /api/v1/regions PATCH /api/v1/regions/{ulid} POST /api/v1/letterheads PATCH /api/v1/letterheads/{ulid} POST /api/v1/snippets PATCH /api/v1/snippets/{ulid} POST /api/v1/snippets/{ulid}/write POST /api/v1/timelines PATCH /api/v1/timelines/{ulid}
	POST /api/v1/timelines/{ulid}/events POST /api/v1/timelines/{ulid}/import PATCH /api/v1/timelines/events/{ulid}
	POST /api/v1/timelines/{ulid}/links/public PUT /api/v1/timelines/{ulid}/embed/sites POST /api/v1/timelines/{ulid}/embed/token
	POST /api/v1/notification-channels/whatsapp/templates
	POST /api/v1/notification-channels PATCH /api/v1/notification-channels/{channel} POST /api/v1/notification-channels/{channel}/test
	POST /api/v1/me/devices PUT /api/v1/me/devices/{id} POST /api/v1/me/devices/{id}/test POST /api/v1/sheets/calculate
	POST /api/v1/uploads/csv POST /api/v1/uploads/preview POST /api/v1/uploads/spreadsheet

	POST /api/v1/posts PATCH /api/v1/posts/{post} POST /api/v1/posts/caption POST /api/v1/posts/snippets PATCH /api/v1/posts/snippets/{snippet}
	POST /api/v1/posts/files POST /api/v1/posts/logins POST /api/v1/posts/logins/finish POST /api/v1/posts/logins/{login}/files PUT /api/v1/posts/apps/{app}
	POST /api/v1/posts/profiles PATCH /api/v1/posts/profiles/{profile} POST /api/v1/posts/{post}/cancel POST /api/v1/posts/{post}/confirm
	POST /api/v1/campaigns/changes POST /api/v1/campaigns/changes/{change}/refresh POST /api/v1/campaigns/changes/{change}/confirm
	POST /api/v1/campaigns/changes/{change}/look POST /api/v1/campaigns/changes/{change}/resolve
	POST /api/v1/campaigns/boosts POST /api/v1/campaigns/accounts PATCH /api/v1/campaigns/accounts/{account}
	POST /api/v1/posts/links PATCH /api/v1/posts/links/{link}
	POST /api/v1/posts/{post}/notes POST /api/v1/posts/{post}/places/{place}/look POST /api/v1/posts/{post}/places/{place}/resolve
	PUT /api/v1/connectors/apps/{app} POST /api/v1/connectors/links POST /api/v1/connectors/connections POST /api/v1/connectors/logins POST /api/v1/connectors/logins/finish
	PUT /api/v1/lake/datasources/{ulid}/pace POST /api/v1/lake/tables PUT /api/v1/lake/tables/{ulid} POST /api/v1/lake/tables/{ulid}/changes POST /api/v1/lake/tables/{ulid}/runs
	POST /api/v1/lake/tables/{ulid}/runs/{run}/cancel POST /api/v1/lake/tables/{ulid}/runs/{run}/publish
	POST /api/v1/lake/tables/{ulid}/runs/{run}/discard POST /api/v1/lake/tables/{ulid}/runs/{run}/back
	PUT /api/v1/organizations/current/python
	POST /api/v1/transforms PUT /api/v1/transforms/{ulid} POST /api/v1/transforms/{ulid}/runs POST /api/v1/transforms/{ulid}/runs/{run}/cancel POST /api/v1/transforms/try
	POST /api/v1/transforms/flow POST /api/v1/transforms/flow/sql
	POST /api/v1/transform-plans/{ulid}/refuse POST /api/v1/transform-plans/{ulid}/approve
	POST /api/v1/transforms/from-model POST /api/v1/transforms/{ulid}/model POST /api/v1/transforms/{ulid}/versions/{version}/restore PUT /api/v1/transforms/{ulid}/opening
	POST /api/v1/transform-schedules PUT /api/v1/transform-schedules/{ulid} POST /api/v1/transform-schedules/{ulid}/runs
	POST /api/v1/datasets/{ulid}/tests PUT /api/v1/datasets/{ulid}/tests/{test} POST /api/v1/datasets/{ulid}/tests/{test}/runs
	POST /api/v1/lake/plans/{ulid}/refuse POST /api/v1/lake/plans/{ulid}/approve
	POST /api/v1/lake/people/search POST /api/v1/lake/erasures POST /api/v1/lake/erasures/{ulid}/again
	POST /api/v1/datasources POST /api/v1/datasources/test PATCH /api/v1/datasources/{ulid} PUT /api/v1/datasources/{ulid}/access
	PUT /api/v1/datasources/{ulid}/writing POST /api/v1/datasources/{ulid}/writing/test POST /api/v1/writes PUT /api/v1/writes/{ulid}
	POST /api/v1/writes/{ulid}/calls POST /api/v1/writes/{ulid}/changes POST /api/v1/writes/{ulid}/changes/{change}/undo
	POST /api/v1/organizations/current/pictures PUT /api/v1/organizations/current/brand PUT /api/v1/organizations/current/translations/{locale}
	POST /api/v1/organizations/current/brand/files POST /api/v1/organizations/current/themes
	POST /api/v1/organizations/current/themes/check PUT /api/v1/organizations/current/themes/{theme}
	PUT /api/v1/datasources/{ulid}/row-policy POST /api/v1/datasources/{ulid}/row-policy/preview
	PUT /api/v1/datasources/{ulid}/row-policy/protection POST /api/v1/datasources/{ulid}/row-policy/review
	PUT /api/v1/metadata/datasources/{ulid} PUT /api/v1/cache/dashboards/{ulid} PUT /api/v1/cache/datasources/{ulid}
	PUT /api/v1/cache/organization POST /api/v1/cache/organization/clear POST /api/v1/cache/datasources/{ulid}/clear
	POST /api/v1/cache/dashboards/{ulid}/clear PUT /api/v1/dashboards/{ulid}/share POST /api/v1/dashboards/{ulid}/versions/{version}/rollback
	PUT /api/v1/datasets/{ulid}/rollups/{rollup} PATCH /api/v1/datasets/{ulid}/metrics/{metric} PUT /api/v1/datasets/{ulid}/metrics/{metric}/verification
	POST /api/v1/datasets/{ulid}/rollups/{rollup}/refresh POST /api/v1/semantic-code/import POST /api/v1/semantic-code/plan
	POST /api/v1/datasources/{ulid}/replacement POST /api/v1/datasources/{ulid}/replacement/plan
	POST /api/v1/content-code/plan POST /api/v1/content-code/import PUT /api/v1/content-code/repository
	POST /api/v1/content-code/repository/plan POST /api/v1/content-code/repository/import POST /api/v1/content-code/repository/propose
	POST /api/v1/solution-packages/apply POST /api/v1/solution-packages/inspect POST /api/v1/solution-packages/plan

	PATCH /api/v1/widgets/{widget}/outlets/{outlet} POST /api/v1/widgets/{widget}/outlets POST /api/v1/widgets/{widget}/outlets/{outlet}/send
	PATCH /api/v1/widgets/{widget}/alerts/{alert} PATCH /api/v1/dashboards/{dashboard}/subscriptions/{subscription}
	PUT /api/v1/dashboards/{dashboard}/notices/subscription POST /api/v1/dashboards/{dashboard}/notices/alerts PATCH /api/v1/dashboards/{dashboard}/notices/alerts/{alert}
	POST /api/v1/widgets/{widget}/alerts POST /api/v1/dashboards/{dashboard}/subscriptions POST /api/v1/widgets/{ulid}/exports POST /api/v1/exports/{ulid}/close
	POST /api/v1/widgets/{widget}/documents PATCH /api/v1/widgets/{widget}/documents/{document}
	POST /api/v1/dashboards/{ulid}/exports POST /api/v1/dashboards/{dashboard}/subscriptions/{subscription}/send
	POST /api/v1/formulas/check POST /api/v1/formulas/draft
	POST /api/v1/dashboards/{ulid}/comments PATCH /api/v1/dashboards/{ulid}/comments/{comment}
	POST /api/v1/ai/chat POST /api/v1/ai/ask PUT /api/v1/dashboards/{ulid}/chosen-filters`)

type inquiry struct {
	route, address string
	body           any
}

// table is a card with one dimension and one metric, or none.
func tableOf(dimension, metric string) map[string]any {
	query := map[string]any{"dimensions": []any{map[string]any{"field": dimension}}}
	if metric != "" {
		query["metrics"] = []string{metric}
	}

	return map[string]any{"query": query, "display": map[string]any{"type": "table"}}
}

// inSteps groups the largest of a field, as x, and then goes on with the answer.
func inSteps(dimension, field string, steps ...map[string]any) map[string]any {
	return map[string]any{"display": map[string]any{"type": "table"}, "query": map[string]any{
		"dimensions": []string{dimension}, "metrics": []string{"x"},
		"measures": []any{map[string]any{"name": "x", "agg": "max", "field": field}}, "steps": steps,
	}}
}

// within asks for the rows of a segment.
func within(segment string) map[string]any {
	spec := tableOf("place", "revenue")
	spec["query"].(map[string]any)["filters"] = []any{map[string]any{"segment": segment}}

	return spec
}

func (m *market) questions(t *testing.T) {
	source, dataset, board := m.source.ULID, "/api/v1/datasets/"+m.dataset, "/api/v1/dashboards/"+m.places["dashboard"]
	table := map[string]any{"datasource": source, "table": "customers"}
	kit := map[string]any{
		"datasource": source, "table": "customers", "kit": "sales", "name": "Sales", "mapping": map[string]any{"date": "day", "value": "total", "group": "place"},
	}
	visible := customerModel()
	visible["fields"], visible["metrics"] = visible["fields"].([]any)[:4], visible["metrics"].([]any)[:2]
	visible["segments"] = visible["segments"].([]any)[:1]
	asked := []inquiry{
		{"POST /api/v1/datasets/{ulid}/preview", dataset + "/preview", map[string]any{"query": tableOf("person", "revenue")["query"]}},
		{"POST /api/v1/datasets/{ulid}/preview", dataset + "/preview", map[string]any{"query": tableOf("place", "people")["query"], "definition": visible}},
		{"POST /api/v1/datasets/probe", "/api/v1/datasets/probe", map[string]any{"dataSourceUlid": source, "sql": "SELECT * FROM customers"}},
		{"POST /api/v1/datasources/{ulid}/query", "/api/v1/datasources/" + source + "/query", map[string]any{"sql": "SELECT * FROM customers"}},
		{"POST /api/v1/datasources/{ulid}/query", "/api/v1/datasources/" + source + "/query", map[string]any{
			"sql": "SELECT * FROM customers WHERE :spots", "params": []any{
				map[string]any{"name": "spots", "type": "string", "multiple": true, "column": "place", "default": []string{"westside", "northside"}},
			},
		}},
		{"POST /api/v1/datasources/{ulid}/query", "/api/v1/datasources/" + source + "/query", map[string]any{
			"sql": "SELECT * FROM :people p", "reads": []any{map[string]any{"name": "people", "model": m.dataset}},
		}},
		{"POST /api/v1/datasources/{ulid}/query", "/api/v1/datasources/" + source + "/query", map[string]any{
			"sql": "SELECT * FROM :people p", "params": []any{
				map[string]any{"name": "people", "type": "table", "options": []string{"customers"}, "default": "customers"},
			},
		}},
		{"POST /api/v1/datasources/{ulid}/draft", "/api/v1/datasources/" + source + "/draft", map[string]any{"ask": "everybody"}},
		{"POST /api/v1/widgets/sql", "/api/v1/widgets/sql", map[string]any{"kind": "model", "datasetUlid": m.dataset, "spec": tableOf("person", "revenue")}},
		{"POST /api/v1/widgets/preview", "/api/v1/widgets/preview", map[string]any{"kind": "sql", "dataSourceUlid": source, "spec": map[string]any{
			"sql": "SELECT * FROM :people p", "display": map[string]any{"type": "table"}, "reads": []any{map[string]any{"name": "people", "model": m.dataset}},
		}}},
		{"POST /api/v1/datasources/{ulid}/test", "/api/v1/datasources/" + source + "/test", nil},
		{"POST /api/v1/widgets/preview", "/api/v1/widgets/preview", map[string]any{"kind": "model", "datasetUlid": m.dataset, "spec": tableOf("person", "revenue")}},
		{"POST /api/v1/widgets/preview", "/api/v1/widgets/preview", map[string]any{
			"kind": "model", "datasetUlid": m.dataset, "spec": tableOf("person", "revenue"), "reading": map[string]any{"size": 1},
		}},
		{"POST /api/v1/datasets/{ulid}/preview", dataset + "/preview", map[string]any{"query": inSteps("person", "total", map[string]any{})["query"]}},
		{"POST /api/v1/widgets/preview", "/api/v1/widgets/preview", map[string]any{
			"kind": "model", "datasetUlid": m.dataset, "spec": inSteps("person", "total", map[string]any{}, map[string]any{}), "reading": map[string]any{"size": 10},
		}},
		{"POST /api/v1/widgets/preview", "/api/v1/widgets/preview", map[string]any{"kind": "sql", "dataSourceUlid": source, "spec": map[string]any{
			"sql": "SELECT * FROM customers", "display": map[string]any{"type": "table"},
		}}},
		{"POST /api/v1/widgets/preview/report", "/api/v1/widgets/preview/report", map[string]any{"kind": "model", "datasetUlid": m.dataset, "spec": tableOf("person", "revenue")}},
		{"POST /api/v1/browse/business-kits/preview", "/api/v1/browse/business-kits/preview", kit},
		{"POST /api/v1/browse/business-kits", "/api/v1/browse/business-kits", kit},
		{"POST /api/v1/browse/xray", "/api/v1/browse/xray", table},
		{"POST /api/v1/browse/xray", "/api/v1/browse/xray", map[string]any{"dataset": m.dataset}},
		{"POST /api/v1/browse/models", "/api/v1/browse/models", table},
		{"POST /api/v1/browse/datasources/{ulid}/sync", "/api/v1/browse/datasources/" + source + "/sync", nil},
		{"POST /api/v1/datasets", "/api/v1/datasets", map[string]any{"name": "Mine", "dataSourceUlid": source, "definition": visible}},
		{"PATCH /api/v1/datasets/{ulid}", dataset, map[string]any{"name": "Customers"}},
		{"POST /api/v1/datasets/{ulid}/versions/{version}/restore", dataset + "/versions/1/restore", nil},
		{"POST /api/v1/widgets/{ulid}/versions/{version}/restore", "/api/v1/widgets/" + m.cards["persons"] + "/versions/1/restore", nil},
		{"POST /api/v1/datasets/{ulid}/rollups", dataset + "/rollups", map[string]any{"name": "Other", "schedule": daily, "definition": map[string]any{
			"dimensions": []string{"place"}, "metrics": []string{"revenue"}, "timeDimension": nil, "filters": []any{},
		}}},
		{"PUT /api/v1/datasets/{ulid}/materialization", dataset + "/materialization", map[string]any{"mode": "table", "schedule": daily}},
		{"POST /api/v1/datasets/{ulid}/materialize", dataset + "/materialize", nil},
		{"POST /api/v1/widgets", "/api/v1/widgets", map[string]any{"name": "Mine", "kind": "model", "datasetUlid": m.dataset, "spec": tableOf("place", "revenue")}},
		{"POST /api/v1/dashboards", "/api/v1/dashboards", map[string]any{"name": "Mine"}},
		{"POST /api/v1/dashboards/{ulid}/copies", board + "/copies", map[string]any{"name": "Copy"}},
		{"POST /api/v1/dashboards/{ulid}/copies", board + "/copies", map[string]any{"name": "Copy", "copyCards": true}},
		{"POST /api/v1/widgets/copies", "/api/v1/widgets/copies", map[string]any{"widgets": slices.Sorted(stdmaps.Values(m.cards))}},
		{"PATCH /api/v1/dashboards/{ulid}", board, map[string]any{"name": "Customers"}},
		{"POST /api/v1/dashboards/{ulid}/publish", board + "/publish", nil},
		{"POST /api/v1/cache/dashboards/{ulid}/warm", "/api/v1/cache/dashboards/" + m.places["dashboard"] + "/warm", nil},
		{"POST /api/v1/dashboards/{ulid}/embed-token", board + "/embed-token", map[string]any{"ttl": 3600}},
		{"POST /api/v1/dashboards/{ulid}/public-link", board + "/public-link", nil},
		{"POST /api/v1/downloads", "/api/v1/downloads", map[string]any{"dashboard": m.places["dashboard"], "widget": m.cards["closed"], "format": "csv"}},
		{"POST /api/v1/downloads", "/api/v1/downloads", map[string]any{"widget": m.cards["raw"], "format": "csv"}},
		{"POST /api/v1/dashboards/{ulid}/integration-preview", board + "/integration-preview", nil},
		{"POST /api/v1/lake/plans", "/api/v1/lake/plans", map[string]any{"dataSourceUlid": source, "sourceTable": "customers"}},
		{"POST /api/v1/lake/plans", "/api/v1/lake/plans", map[string]any{"tableUlid": m.places["copy"], "mode": "whole"}},
		{"POST /api/v1/transform-plans", "/api/v1/transform-plans", map[string]any{"dataSourceUlid": source, "name": "mine", "label": "Mine", "mode": "whole", "sql": "SELECT * FROM qxsalaries"}},
		{"POST /api/v1/transforms/flow/preview", "/api/v1/transforms/flow/preview", ofSalaries(source)},
		{"POST /api/v1/transforms/flow/counts", "/api/v1/transforms/flow/counts", ofSalaries(source)},
		{"POST /api/v1/dashboards/{dashboard}/subscriptions/summary", board + "/subscriptions/summary", map[string]any{"summary": "{{revenue}} {{dashboard}}"}},
	}
	through, read := connecting+"/connections/"+m.connection, connecting+"/accounts/"+m.account
	asked = append(asked,
		inquiry{"POST /api/v1/connectors/connections/{connection}/explore", through + "/explore", map[string]any{"options": map[string]any{"path": "sales"}}},
		inquiry{"POST /api/v1/connectors/connections/{connection}/check", through + "/check", nil},
		inquiry{"PATCH /api/v1/connectors/connections/{connection}", through, map[string]any{"name": "API"}},
		inquiry{"POST /api/v1/connectors/accounts", connecting + "/accounts", map[string]any{
			"connection": m.connection, "hours": 24, "dataSourceName": "Mine", "accounts": []any{map[string]any{"name": "Mine", "options": linkedTable}},
		}},
		inquiry{"PATCH /api/v1/connectors/accounts/{account}", read, map[string]any{"hours": 12}},
		inquiry{"POST /api/v1/connectors/accounts/{account}/dashboard", read + "/dashboard", nil},
		inquiry{"POST /api/v1/connectors/accounts/{account}/sync", read + "/sync", nil},
		inquiry{"POST /api/v1/connectors/accounts/{account}/redo", read + "/redo", map[string]any{"from": "2026-01-01", "to": "2026-01-02"}},
		inquiry{"POST /api/v1/connectors/accounts/{account}/cancel", read + "/cancel", nil},
	)
	for _, name := range slices.Sorted(stdmaps.Keys(m.cards)) {
		card := "/api/v1/widgets/" + m.cards[name]
		asked = append(asked, inquiry{"PATCH /api/v1/widgets/{ulid}", card, map[string]any{"name": name}},
			inquiry{"POST /api/v1/widgets/{widget}/alerts/preview", card + "/alerts/preview", map[string]any{
				"metricPath": "revenue", "operator": "gt", "threshold": 1, "aggregation": "sum",
			}})
	}

	known := map[string]bool{}
	for _, one := range asked {
		known[one.route] = true
		method, _, _ := strings.Cut(one.route, " ")
		for _, person := range m.people() {
			// Ana makes no cards from a table: they are named after its columns, and the names
			// of the content are for everybody who sees it.
			if person == &m.ana && strings.HasPrefix(one.address, "/api/v1/browse/") {
				continue
			}
			answer := m.send(person, method, one.address, one.body)
			if answer.Status >= 500 && !strings.Contains(answer.Body, `"code":"lake.off"`) { // there is none here
				t.Errorf("%s answers %d to %s: %s", one.address, answer.Status, person.User.Name, answer.Body)
			}
			m.check(t, one.route, person, answer.Body)
		}
	}
	routes := strings.Join(writes, " ")
	eachRoute(t, "/api/v1/", func(name, method, _ string) {
		if method != http.MethodGet && method != http.MethodDelete && !known[name] && !strings.Contains(routes+" ", name+" ") {
			t.Errorf("%s is new: ask it here, or say that it only writes", name)
		}
	})
}

func (m *market) send(person *tests.Person, method, address string, body any) *webtest.Response {
	m.client.Travel(61 * time.Second) // there is a limit of requests
	as := m.client.WithToken(person.Token)
	switch method {
	case http.MethodPost:
		return as.PostJSON(address, body)
	case http.MethodPut:
		return as.PutJSON(address, body)
	case http.MethodPatch:
		return as.PatchJSON(address, body)
	}

	return as.Get(address)
}

// names tries to learn what is hidden by asking for it by hand. The answer has to be the
// one of a name that nothing has.
func (m *market) names(t *testing.T) {
	dataset, card, source := "/api/v1/datasets/"+m.dataset, "/api/v1/widgets/"+m.cards["open"], m.source.ULID
	clicked := "/api/v1/widgets/" + m.cards["clicked"] + "/render?dash=" + m.places["dashboard"] + "&points=1&reading="
	click := func(step string) string { return clicked + url.QueryEscape(`{"path":[{"at":{},`+step+`}]}`) }
	board := "?dash=" + m.places["dashboard"]
	reading := func(written string) string { return card + "/render" + board + "&reading=" + url.QueryEscape(written) }
	defined := func(change func(definition map[string]any)) map[string]any {
		definition := customerModel()
		definition["fields"], definition["metrics"] = definition["fields"].([]any)[:3], definition["metrics"].([]any)[:1]
		definition["segments"] = definition["segments"].([]any)[:1]
		change(definition)

		return map[string]any{"name": "Mine", "dataSourceUlid": source, "definition": definition}
	}
	field := func(column string) func(map[string]any) {
		return func(definition map[string]any) {
			definition["fields"] = append(slices.Clone(definition["fields"].([]any)), map[string]any{"name": "x", "type": "string", "table": "c", "column": column})
		}
	}
	const name = "QXNAME"
	filtered := tableOf("place", "revenue")
	filtered["query"].(map[string]any)["filters"] = []any{map[string]any{"field": name, "op": "=", "value": 1}}
	ordered := tableOf("place", "revenue")
	ordered["query"].(map[string]any)["orderBy"] = []any{map[string]any{"ref": name, "dir": "asc"}}

	written := func(expression string) map[string]any {
		return map[string]any{"columns": []any{map[string]any{"name": "z", "type": "number", "expression": expression}}}
	}
	twice := inSteps("place", "total", map[string]any{}, map[string]any{"dimensions": []string{name}})
	pivoted := map[string]any{"display": map[string]any{"type": "pivot"}, "pivot": map[string]any{
		"rows": []string{"place"}, "values": []string{"y"}, "from": inSteps("place", "total")["query"],
		"measures": []any{map[string]any{"name": "y", "agg": "max", "field": name}},
	}}
	columns, tables, segments := []string{"qxpay", "qxdoc", "qxhalf", "qxmoney"}, []string{"qxvault"}, []string{"qxrich"}
	for _, probe := range []struct {
		method, address string
		body            any
		hidden          []string
	}{
		{"GET", dataset + "/field-values?field=" + name, nil, columns},
		{"GET", dataset + "/versions?name=" + name, nil, append([]string{"qxgone", "qxrich"}, columns...)},
		{"GET", "/api/v1/lineage/graph?node=segment:" + m.dataset + ":" + name, nil, segments},
		{"POST", dataset + "/preview", map[string]any{"query": within(name)["query"]}, segments},
		{"POST", "/api/v1/widgets/preview", map[string]any{"kind": "model", "datasetUlid": m.dataset, "spec": within(name)}, segments},
		{"POST", "/api/v1/widgets", map[string]any{"name": "Mine", "kind": "model", "datasetUlid": m.dataset, "spec": within(name)}, segments},
		{"GET", card + "/summary" + board + "&reading={}&column=" + name, nil, columns},
		{"GET", reading(`{"sort":{"column":"` + name + `","dir":"asc"}}`), nil, columns},
		{"GET", reading(`{"where":[{"column":"` + name + `","op":">","value":1}]}`), nil, columns},
		{"GET", click(`"by":{"field":"` + name + `"}`), nil, columns},
		{"GET", click(`"by":{"field":"` + name + `","bucket":"month"}`), nil, columns},
		{"GET", click(`"records":"` + name + `"`), nil, columns},
		{"GET", click(`"rest":{"field":"` + name + `"}`), nil, columns},
		{"GET", clicked + url.QueryEscape(`{"path":[{"at":{"#":"`+name+`"},"by":{"field":"person"}}]}`), nil, columns},
		{"GET", clicked + url.QueryEscape(`{"path":[{"at":{},"by":{"field":"person"}}],"sort":{"column":"`+name+`","dir":"asc"}}`), nil, columns},
		{"POST", dataset + "/preview", map[string]any{"query": tableOf(name, "revenue")["query"]}, columns},
		{"POST", dataset + "/preview", map[string]any{"query": tableOf("place", name)["query"]}, columns},
		{"POST", dataset + "/preview", map[string]any{"query": filtered["query"]}, columns},
		{"POST", dataset + "/preview", map[string]any{"query": ordered["query"]}, columns},
		{"POST", "/api/v1/widgets/preview", map[string]any{"kind": "model", "datasetUlid": m.dataset, "spec": tableOf(name, "revenue")}, columns},
		{"POST", "/api/v1/widgets/preview", map[string]any{"kind": "model", "datasetUlid": m.dataset, "spec": filtered}, columns},
		{"POST", "/api/v1/widgets", map[string]any{"name": "Mine", "kind": "model", "datasetUlid": m.dataset, "spec": tableOf("place", name)}, columns},
		{"PATCH", card, map[string]any{"spec": ordered}, columns},
		{"POST", dataset + "/preview", map[string]any{"query": inSteps("place", name, map[string]any{})["query"]}, columns},
		{"POST", dataset + "/preview", map[string]any{"query": inSteps(name, "total", map[string]any{}, map[string]any{})["query"]}, columns},
		{"POST", dataset + "/preview", map[string]any{"query": inSteps("place", "total", written(name+" + 1"))["query"]}, columns},
		{"POST", dataset + "/preview", map[string]any{"query": twice["query"]}, columns},
		{"POST", dataset + "/preview", map[string]any{"query": inSteps("place", "total", within(name)["query"].(map[string]any))["query"]}, segments},
		{"POST", "/api/v1/widgets/preview", map[string]any{"kind": "model", "datasetUlid": m.dataset, "spec": twice}, columns},
		{"POST", "/api/v1/widgets/preview", map[string]any{"kind": "pivot", "datasetUlid": m.dataset, "spec": pivoted}, columns},
		{"POST", "/api/v1/widgets", map[string]any{"name": "Mine", "kind": "model", "datasetUlid": m.dataset, "spec": inSteps("place", name)}, columns},
		{"POST", "/api/v1/datasets", defined(field(name)), columns},
		{"POST", "/api/v1/datasets", defined(func(d map[string]any) { d["tables"] = []any{map[string]any{"alias": "c", "name": name}} }), tables},
		{"GET", "/api/v1/browse/tables/preview?datasource=" + source + "&table=" + name, nil, tables},
		{"GET", "/api/v1/browse/tables/profile?datasource=" + source + "&table=" + name, nil, tables},
		{"GET", "/api/v1/browse/tables?datasource=" + source + "&q=" + name, nil, append(columns, tables...)},
		{"GET", "/api/v1/browse/tables/dictionary?datasource=" + source + "&table=" + name, nil, tables},
		{"GET", dataset + "/metrics/" + name, nil, []string{"qxmoney", "qxpaid"}},
		{"GET", "/api/v1/datasets/metrics?search=" + name, nil, []string{"qxmoney", "qxpaid"}},
		{"PATCH", dataset + "/metrics/revenue", map[string]any{"dimensions": []string{name}}, columns},
		{"PATCH", dataset, map[string]any{"searchField": name}, columns},
		{"GET", "/api/v1/browse/business-kits/fields?datasource=" + source + "&table=" + name, nil, tables},
		{"GET", "/api/v1/metadata/datasources/" + source + "/columns?table=" + name, nil, tables},
		{"POST", "/api/v1/browse/xray", map[string]any{"datasource": source, "table": name}, tables},
		{"POST", "/api/v1/browse/business-kits/preview", map[string]any{
			"datasource": source, "table": "customers", "kit": "sales", "name": "Sales", "mapping": map[string]any{"date": "day", "value": name},
		}, columns[:2]},
		{"GET", "/api/v1/lineage/graph?node=table:" + source + ":main." + name, nil, tables},
		{"GET", "/api/v1/lineage/graph?node=field:" + m.dataset + ":" + name, nil, columns},
		{"GET", "/api/v1/lineage/graph?node=metric:" + m.dataset + ":" + name, nil, columns},
		{"GET", "/api/v1/search?q=" + name, nil, append(columns, tables...)},
	} {
		written, err := json.Marshal(probe.body)
		if err != nil {
			t.Fatal(err)
		}
		ask := func(person *tests.Person, hidden string) string {
			var body any
			if err := json.Unmarshal([]byte(strings.ReplaceAll(string(written), name, hidden)), &body); err != nil {
				t.Fatal(err)
			}
			answer := m.send(person, probe.method, strings.ReplaceAll(probe.address, name, hidden), body)

			m.check(t, probe.address, person, strings.ReplaceAll(answer.Body, hidden, name))
			// The name that is most like it is one that they see, which check has looked at.
			said := regexp.MustCompile(`,"suggestion":"[^"]*"`).ReplaceAllString(answer.Body, "")

			said = strings.ReplaceAll(said, hidden, name)
			// The names in an answer come in any order.
			var value any
			if json.Unmarshal([]byte(said), &value) == nil {
				ordered, err := json.Marshal(value, json.Deterministic(true))
				if err != nil {
					t.Fatal(err)
				}
				said = string(ordered)
			}

			return fmt.Sprint(answer.Status, " ", said)
		}
		for _, person := range []*tests.Person{&m.eva, &m.leo} {
			nothing := ask(person, "qxnone")
			for _, hidden := range probe.hidden {
				if got := ask(person, hidden); got != nothing {
					t.Errorf("%s %s %s: %s hears of %s\n\t%s\nand of nothing\n\t%s", probe.method, probe.address, written, person.User.Name, hidden, got, nothing)
				}
			}
		}
	}
}

// readers asks with a saved question that has what is hidden, whose names they did not write.
func (m *market) readers(t *testing.T) {
	for _, name := range []string{"closed", "closed steps", "joined to what is hidden", "joined to a hidden answer"} {
		of := map[string]any{"widget": m.cards[name]}
		for _, person := range []*tests.Person{&m.eva, &m.leo} {
			for _, query := range []map[string]any{
				{"source": of, "dimensions": []string{"place"}},
				{"joins": []any{map[string]any{"name": "o", "source": of, "on": []any{map[string]any{"left": "place", "right": "place"}}}}, "metrics": []string{"revenue"}},
			} {
				answer := m.send(person, http.MethodPost, "/api/v1/widgets/preview", map[string]any{
					"kind": "model", "datasetUlid": m.dataset, "spec": map[string]any{"display": map[string]any{"type": "table"}, "query": query},
				})
				m.check(t, "a question about "+name, person, answer.Body)
				refused(t, answer, http.StatusForbidden, "auth.forbidden")
			}
		}
	}
}

func (m *market) becomes(person *tests.Person, role models.Role) {
	m.t.Helper()
	if _, err := db.Table("organization_user").WhereEq("user_id", person.User.ID).Update(m.client.Context(), db.Values{"role": role}); err != nil {
		m.t.Fatal(err)
	}
}

// agents asks with every tool of the MCP server, which the chat has too.
func (m *market) agents(t *testing.T) {
	board, source := m.places["dashboard"], m.source.ULID
	visible := customerModel()
	visible["fields"], visible["metrics"] = visible["fields"].([]any)[:4], visible["metrics"].([]any)[:2]
	visible["segments"] = visible["segments"].([]any)[:1]
	sheet := tableOf("person", "revenue")
	owner := m.client.WithToken(m.ana.Token)
	made := func(address string, body map[string]any) string {
		t.Helper()

		return ulidOf(t, owner.PostJSON(address, body).AssertStatus(http.StatusCreated).Body)
	}
	folder, term := made("/api/v1/collections", map[string]any{"name": "Agents"}), made("/api/v1/glossary", map[string]any{"name": "Spot", "definition": "Where we sell."})
	timeline := made("/api/v1/timelines", map[string]any{"name": "Agents"})
	event := made("/api/v1/timelines/"+timeline+"/events", map[string]any{"title": "New store", "at": "2026-01-03"})
	webhook := made(hooks, map[string]any{"name": "Agents", "url": "http://127.0.0.1:9/", "events": []string{"member.added"}})
	condition := func(more map[string]any) map[string]any {
		stdmaps.Copy(more, map[string]any{"metricPath": "revenue", "operator": "gt", "threshold": 1, "aggregation": "sum"})

		return more
	}
	alert := made(widgets+"/"+m.cards["open"]+"/alerts", condition(map[string]any{"recipients": []string{"ops@example.com"}}))
	subscription := made(m.board+"/subscriptions", map[string]any{"scheduleKind": "daily", "hour": 11, "recipients": []string{"ops@example.com"}})
	arguments := map[string][]map[string]any{
		"whoami":                      {{}},
		"list_customers":              {{}},
		"compare_customers":           {{}, {"days": "7", "totals": true}},
		"search":                      {{"q": "customers"}, {"q": "qxpay"}},
		"list_data_sources":           {{}},
		"get_data_source_schema":      {{"dataSourceUlid": source}, {"dataSourceUlid": source, "tableFilter": "qx"}, {"dataSourceUlid": source, "refresh": true}},
		"run_sql":                     {{"dataSourceUlid": source, "sql": "SELECT * FROM customers"}},
		"test_data_source":            {{"dataSourceUlid": source}},
		"list_connected_accounts":     {{}},
		"check_ad_account":            {{"accountUlid": m.account}},
		"sync_connected_account":      {{"accountUlid": m.account}},
		"list_dashboards":             {{}},
		"get_dashboard":               {{"dashboardUlid": board}},
		"create_dashboard":            {{"name": "By an agent"}},
		"duplicate_dashboard":         {{"dashboardUlid": board, "name": "By an agent"}, {"dashboardUlid": board, "name": "By an agent", "copyCards": true}},
		"update_dashboard":            {{"dashboardUlid": board, "name": "Customers"}},
		"publish_dashboard":           {{"dashboardUlid": board}},
		"list_dashboard_versions":     {{"dashboardUlid": board}},
		"rollback_dashboard":          {{"dashboardUlid": board, "version": 1}},
		"share_dashboard":             {{"dashboardUlid": board}},
		"create_embed_token":          {{"dashboardUlid": board}},
		"list_datasets":               {{}},
		"get_glossary":                {{}, {"search": "a"}},
		"list_comments":               {{"dashboardUlid": board}, {"dashboardUlid": board, "widgetUlid": m.cards["open"]}},
		"add_comment":                 {{"dashboardUlid": board, "text": "Look at this"}, {"dashboardUlid": board, "text": "Look at this", "widgetUlid": m.cards["open"]}},
		"list_figures":                {{"widgetUlid": m.cards["persons"]}},
		"list_goals":                  {{}},
		"list_metrics":                {{}, {"search": "qx"}},
		"search_records":              {{"q": "ern"}, {"q": "paper"}},
		"get_goal":                    {{"goalUlid": m.places["goal"]}},
		"get_goal_progress":           {{"goalUlid": m.places["goal"]}},
		"create_goal":                 {{"datasetUlid": m.dataset, "name": "By an agent", "metric": "revenue", "field": "day"}},
		"update_goal":                 {{"goalUlid": m.places["goal"], "name": "Wanted"}},
		"set_goal_values":             {{"goalUlid": m.places["goal"], "values": []any{}}},
		"list_webhooks":               {{}},
		"create_webhook":              {{"name": "By an agent", "url": "http://127.0.0.1:9/", "events": []string{"member.added"}}},
		"update_webhook":              {{"webhookUlid": webhook, "enabled": false}},
		"test_webhook":                {{"webhookUlid": webhook}},
		"get_dataset_usage":           {{"datasetUlid": m.dataset}},
		"list_versions":               {{"datasetUlid": m.dataset}, {"datasetUlid": m.dataset, "name": "qxpay"}, {"widgetUlid": m.cards["changed"]}},
		"restore_version":             {{"datasetUlid": m.dataset, "version": 1}, {"widgetUlid": m.cards["persons"], "version": 1}},
		"get_dataset":                 {{"datasetUlid": m.dataset}},
		"create_dataset":              {{"name": "Agent", "dataSourceUlid": source, "definition": visible}},
		"update_dataset":              {{"datasetUlid": m.dataset, "name": "Customers"}},
		"list_widgets":                {{}},
		"read_content_files":          {{}, {"paths": []string{"models/"}}},
		"plan_content_files":          {{"files": map[string]string{"collections/agent.yaml": "version: 1\ncollection: agent\nname: Agent\n"}}},
		"apply_content_files":         {{"files": map[string]string{"collections/agent.yaml": "version: 1\ncollection: agent\nname: Agent\n"}, "review": strings.Repeat("0", 64)}},
		"propose_content_changes":     {{"message": "By an agent"}},
		"preview_widget":              {{"kind": "model", "datasetUlid": m.dataset, "spec": sheet}, {"kind": "model", "datasetUlid": m.dataset, "spec": tableOf("qxpay", "revenue")}},
		"create_term":                 {{"name": "By an agent", "definition": "Something."}},
		"update_term":                 {{"termUlid": term, "definition": "Where they sell."}},
		"list_templates":              {{}},
		"get_template":                {{"dashboardUlid": board}},
		"apply_template":              {{"dashboardUlid": board, "customers": []any{}, "dryRun": true}},
		"list_collections":            {{}},
		"create_collection":           {{"name": "By an agent"}},
		"update_collection":           {{"collectionUlid": folder, "name": "Of agents"}},
		"move_to_collection":          {{"collectionUlid": folder, "widgetUlid": m.cards["rich"]}, {"collectionUlid": "", "widgetUlid": m.cards["rich"]}},
		"list_timelines":              {{}},
		"list_events":                 {{}, {"timelineUlid": timeline}},
		"create_timeline":             {{"name": "By an agent", "datasetUlid": m.dataset}},
		"create_event":                {{"timelineUlid": timeline, "title": "Another", "at": "2026-01-04"}, {"timelineUlid": timeline, "title": "Sold", "at": "2026-01-05", "widgetUlid": m.cards["rich"]}},
		"share_timeline":              {{"timelineUlid": timeline, "numbers": true}},
		"update_event":                {{"eventUlid": event, "title": "The store"}},
		"create_timeline_embed_token": {{"timelineUlid": timeline, "numbers": true}},

		"list_notification_channels":   {{}},
		"list_recipient_groups":        {{}},
		"update_alert":                 {{"widgetUlid": m.cards["open"], "alertUlid": alert, "threshold": 2}},
		"list_subscriptions":           {{"dashboardUlid": board}},
		"preview_subscription_summary": {{"dashboardUlid": board}, {"dashboardUlid": board, "summary": "{{revenue}}"}},
		"create_subscription":          {{"dashboardUlid": board, "scheduleKind": "daily", "hour": 11, "recipients": []string{"ops@example.com"}}},
		"update_subscription":          {{"dashboardUlid": board, "subscriptionUlid": subscription, "hour": 12}},

		"list_ads": {{}, {"accountUlid": board}}, "list_ad_creatives": {{"accountUlid": board}}, "list_ad_changes": {{}},
		"propose_ad_boost":  {{"accountUlid": board, "place": board, "amount": 1, "days": 1, "countries": []string{"BR"}}},
		"propose_ad_change": {{"accountUlid": board, "kind": "pause", "level": "campaign", "id": "1"}},

		"list_post_profiles": {{}}, "list_posts": {{}}, "list_post_snippets": {{}}, "create_post": {{"text": "By an agent"}}, "list_post_choices": {{"profileUlid": board}},
		"get_post": {{"postUlid": board}}, "update_post": {{"postUlid": board, "text": "By an agent"}}, "comment_on_post": {{"postUlid": board, "kind": "comment", "text": "Hi"}},

		"create_widget": {{"name": "Agent", "kind": "model", "datasetUlid": m.dataset, "spec": sheet}},
	}
	for _, card := range m.cards {
		arguments["get_widget"] = append(arguments["get_widget"], map[string]any{"widgetUlid": card})
		arguments["update_widget"] = append(arguments["update_widget"], map[string]any{"widgetUlid": card, "description": "The same"})
		arguments["list_alerts"] = append(arguments["list_alerts"], map[string]any{"widgetUlid": card})
		arguments["preview_alert"] = append(arguments["preview_alert"], map[string]any{"widgetUlid": card}, condition(map[string]any{"widgetUlid": card}))
		arguments["create_alert"] = append(arguments["create_alert"], condition(map[string]any{"widgetUlid": card, "recipients": []string{"ops@example.com"}}))
		arguments["render_widget"] = append(arguments["render_widget"], map[string]any{"widgetUlid": card},
			map[string]any{"widgetUlid": card, "reading": map[string]any{"size": 1}})
	}
	// They take things away, and say no more than that.
	silent := []string{
		"delete_dashboard", "delete_dataset", "delete_widget", "revoke_public_link", "revoke_timeline_link",
		"delete_term", "delete_collection", "delete_event", "delete_alert", "delete_subscription",
		"delete_goal", "delete_webhook", "delete_post",
	}
	heard := map[string]bool{}
	for _, person := range m.people() {
		// Only administrators connect an agent, and it goes on with what they are later.
		now := person.Membership.Role
		m.becomes(person, models.Owner)
		agent := connected(t, m.client, *person)
		m.becomes(person, now)
		for _, tool := range everything() {
			// The lake has tests of its own: TestAProgramThatObeysTheDataGetsNothingApproved, and
			// TestAnAgentMakesTablesOnlyWithThePermission for the tables that are made of it.
			if slices.Contains(silent, tool) || strings.Contains(tool, "lake") || strings.Contains(tool, "transform") {
				continue
			}
			if arguments[tool] == nil {
				t.Errorf("%s is new: use it here, or say that it tells nothing", tool)
			}
			for _, given := range arguments[tool] {
				m.client.Travel(61 * time.Second)
				answer := agent.ask("tools/call", map[string]any{"name": tool, "arguments": given})
				// Whoever asks for a name hears it again.
				asked, _ := json.Marshal(given)
				if strings.Contains(string(asked), "qxpay") {
					answer = strings.ReplaceAll(answer, "qxpay", "")
				}
				if m.check(t, tool, person, answer) {
					heard[tool] = true
				}
			}
		}
	}
	for _, tool := range []string{"get_data_source_schema", "run_sql", "get_dataset", "list_datasets", "get_dashboard", "get_widget", "render_widget", "preview_widget", "list_goals", "get_goal_progress"} {
		if !heard[tool] {
			t.Errorf("%s says nothing that is hidden from anybody, so the test proves nothing about it", tool)
		}
	}
	// What they send is looked at by itself.
	for _, table := range []string{"widget_alerts", "dashboard_subscriptions"} {
		if _, err := db.Table(table).Delete(m.client.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

// assistant looks at everything that the language model is given.
func (m *market) assistant(t *testing.T) {
	for _, person := range m.people()[:2] {
		m.client.Travel(61 * time.Second)
		keyed(t, m.client, *person)
		m.model.will(calling(
			using{"c1", "get_data_source_schema", map[string]any{"dataSourceUlid": m.source.ULID}},
			using{"c2", "get_dataset", map[string]any{"datasetUlid": m.dataset}},
			using{"c3", "render_widget", map[string]any{"widgetUlid": m.cards["persons"]}},
			using{"c4", "render_widget", map[string]any{"widgetUlid": m.cards["closed"]}},
			using{"c5", "run_sql", map[string]any{"dataSourceUlid": m.source.ULID, "sql": "SELECT * FROM customers"}},
			using{"c6", "probe_dataset_sql", map[string]any{"dataSourceUlid": m.source.ULID, "sql": "SELECT * FROM customers"}},
		), saying("There."))
		answer := m.client.WithToken(person.Token).PostJSON(chat, map[string]any{"message": "What do we have?", "told": true})
		_, conversation := heard(t, answer)
		m.check(t, "the stream of the chat", person, answer.Body)
		m.check(t, "the chat again", person, m.client.WithToken(person.Token).Get("/api/v1/ai/conversations/"+conversation).AssertOK().Body)
		if tells := m.check(t, "the prompt", person, m.model.last()); person == &m.ana && !tells {
			t.Error("the model heard nothing of the customers from Ana")
		}
		// An administrator may have rules too. Of what Ana was given, nobody reads anything there.
		review := m.client.WithToken(m.ana.Token).Get("/api/v1/ai/reviews/" + conversation).AssertOK().Body
		contains(t, review, `"render_widget"`)
		m.check(t, "a conversation that an administrator reads", &m.eva, review)
		m.check(t, "a conversation that an administrator reads", &m.leo, review)
		m.researches(t, person)
	}
}

// researches looks at what a model that works by itself is given, and at what it leaves.
func (m *market) researches(t *testing.T, person *tests.Person) {
	as, before := m.client.WithToken(person.Token), len(m.model.asked)
	m.model.will(calling(using{"g1", "get_dataset", map[string]any{"datasetUlid": m.dataset}}), planning("Who buys?"))
	planned := worked(t, as, map[string]any{"question": "Who buys?"})
	m.model.will(calling(
		using{"d1", "draw_chart", map[string]any{"widget": m.cards["open"]}},
		using{"d2", "draw_chart", map[string]any{"widget": m.cards["persons"]}},
		using{"d3", "draw_chart", map[string]any{"widget": m.cards["closed"]}},
		using{"d4", "draw_chart", map[string]any{"dataset": m.dataset, "kind": "model", "spec": tableOf("person", "revenue")}},
		using{"d5", "draw_chart", map[string]any{"widget": m.cards["styled"]}},
	), calling(
		using{"k1", "save_finding", map[string]any{"chart": "c1", "title": "All of it", "text": "It is here.", "score": 5, "why": "It answers."}},
	), saying("Enough."), reporting("It is here.", 1))
	as.PostJSON(studied+"/"+planned.ULID+"/start", map[string]any{"plan": planned.Plan}).AssertOK()
	body := as.Get(studied + "/" + planned.ULID).AssertOK().Body
	if done := studyOf(t, body); len(done.Found) != 1 {
		t.Fatalf("%s found %s", person.User.Name, body)
	}
	m.check(t, "a research", person, body)
	given := strings.Join(m.model.asked[before:], "")
	if tells := m.check(t, "what a research is given", person, given); person == &m.ana && !tells {
		t.Error("the research of Ana was given nothing of the customers")
	}
	// Its colors name a column, and a page keeps all of a chart.
	if drew := strings.Contains(given, `"name\":\"styled`); drew != (person == &m.ana) {
		t.Errorf("%s drew the card with a hidden column in its colors: %t", person.User.Name, drew)
	}
}

// deliveries are drawn with what whoever asked for them may read.
func (m *market) deliveries(t *testing.T) {
	// A card made of SQL stops the whole delivery of who has rules.
	owner := m.client.WithToken(m.ana.Token)
	owner.PatchJSON(m.board, map[string]any{"layout": showing(m.cards["open"], m.cards["persons"], m.cards["closed"])}).AssertOK()
	owner.PostJSON(m.board+"/publish", nil).AssertOK()
	sent := mailtest.New(m.client)
	for _, person := range m.people()[:2] {
		tomorrow := date.Now(m.client.Context()).UTC().AddDate(0, 0, 1)
		m.client.TravelTo(time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 10, 30, 0, 0, time.UTC))
		as := m.client.WithToken(person.Token)
		as.PostJSON("/api/v1/widgets/"+m.cards["open"]+"/alerts", map[string]any{
			"metricPath": "revenue", "operator": "gt", "threshold": 1, "aggregation": "sum", "recipients": []string{"ops@example.com"}, "channels": []string{m.places["channel"]},
		}).AssertStatus(http.StatusCreated)
		as.PostJSON(m.board+"/subscriptions", map[string]any{
			"scheduleKind": "daily", "hour": 11, "attachments": []string{"csv", "xlsx"}, "recipients": []string{"board@example.com"}, "channels": []string{m.places["channel"]},
		}).AssertStatus(http.StatusCreated)
		m.client.Travel(31 * time.Minute)
		emails, messages := len(sent.Emails()), m.hook.count()
		m.client.Command("mad-dash:check-alerts").AssertSuccessful()
		m.client.Command("mad-dash:send-subscriptions").AssertSuccessful()
		if len(sent.Emails()) != emails+2 || m.hook.count() != messages+2 {
			t.Fatalf("%d emails and %d messages for %s: %s", len(sent.Emails())-emails, m.hook.count()-messages, person.User.Name,
				as.Get(m.board+"/subscriptions").Body+as.Get("/api/v1/widgets/"+m.cards["open"]+"/alerts").Body)
		}
		tells := false
		for _, email := range sent.Emails()[emails:] {
			for _, text := range append([]string{email.Subject, email.HTML, email.Text}, attached(t, email)...) {
				tells = m.check(t, "an email", person, text) || tells
			}
		}
		for _, message := range m.hook.messages[messages:] {
			m.check(t, "a webhook", person, message)
		}
		if person == &m.ana && !tells {
			t.Error("the emails of Ana say nothing of the customers")
		}
		// Only one of them is told at a time.
		for _, table := range []string{"widget_alerts", "dashboard_subscriptions"} {
			if _, err := db.Table(table).Delete(m.client.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func (m *market) files(t *testing.T) {
	words := map[string]string{} // the document of each card, with everything that Ana sees in it
	for name, card := range m.cards {
		shelf := "/api/v1/widgets/" + card + "/documents"
		if starter := m.send(&m.ana, http.MethodGet, shelf+"/starter", nil); starter.Status == http.StatusOK {
			m.client.Travel(61 * time.Second)
			words[name] = ulidOf(t, m.client.WithToken(m.ana.Token).
				Upload(shelf, url.Values{"name": {"All of it"}}, asFile("a.docx", []byte(starter.Body))).AssertStatus(http.StatusCreated).Body)
		}
	}
	if words["open"] == "" {
		t.Error("the open card has no document to fill in")
	}
	for _, person := range m.people() {
		for _, name := range slices.Sorted(stdmaps.Keys(m.cards)) {
			for _, format := range exports.Formats {
				if format == "pdf" {
					continue // its text is only in what draws it: TestNoPDFGivesWhatARuleHides
				}
				asked := map[string]any{"format": format, "raw": true}
				if format == "docx" {
					asked["document"] = words[name]
				}
				answer := m.send(person, http.MethodPost, "/api/v1/widgets/"+m.cards[name]+"/exports", asked)
				m.check(t, "asking for a file", person, answer.Body)
				if answer.Status != http.StatusAccepted {
					// The ones that are split are charts, which have no table to put in a file.
					if (person == &m.ana || name == "open") && !strings.HasPrefix(name, "split") {
						t.Errorf("%s has no file of %s: %s", person.User.Name, name, answer.Body)
					}

					continue
				}
				file := "/api/v1/exports/" + ulidOf(t, answer.Body)
				m.check(t, "the export", person, m.send(person, http.MethodGet, file, nil).Body)
				answer = m.send(person, http.MethodGet, file+"/file", nil)
				inside := unpacked(t, answer)
				if format == "xls" {
					inside = strings.ReplaceAll(inside, "\x00", "") // each letter has two bytes there
				}
				if tells := m.check(t, "a "+format+" of "+name, person, inside); person == &m.ana && !tells {
					t.Errorf("the %s of %s has nothing of the customers", format, name)
				}
				// A document asks for each column by its name, and there is none without one of them.
				if name == "open" && answer.Status != http.StatusOK && (format != "docx" || person == &m.ana) {
					t.Errorf("%s has no file of %s: %s", person.User.Name, name, answer.Body)
				}
			}
		}
	}

	// A file is of what its owner could read when it was made.
	made := ulidOf(t, m.send(&m.eva, http.MethodPost, "/api/v1/widgets/"+m.cards["open"]+"/exports", map[string]any{"format": "csv"}).Body)
	if _, err := db.Table("data_source_row_grants").WhereEq("user_id", m.eva.User.ID).Delete(m.client.Context()); err != nil {
		t.Fatal(err)
	}
	refused(t, m.send(&m.eva, http.MethodGet, "/api/v1/exports/"+made+"/file", nil), http.StatusForbidden, "export.outdated")
}

// TestNoPDFGivesWhatARuleHides reads what the program that draws the pages was given.
func TestNoPDFGivesWhatARuleHides(t *testing.T) {
	settings, seen := printer(t)
	m := openMarket(t, settings)
	pages := func(person *tests.Person, name, address string, body map[string]any) (file string, tells bool) {
		t.Helper()
		answer := m.send(person, http.MethodPost, address, body)
		m.check(t, "asking for "+name, person, answer.Body)
		if answer.Status != http.StatusAccepted {
			return "", false
		}
		file = "/api/v1/exports/" + ulidOf(t, answer.Body) + "/file"
		if m.send(person, http.MethodGet, file, nil).Status != http.StatusOK {
			return "", false
		}

		return file, m.check(t, "the PDF of "+name, person, seen())
	}
	pdf, inPortuguese := map[string]any{"format": "pdf"}, map[string]any{"locale": "pt-BR"}
	for _, person := range m.people() {
		for name, card := range m.cards {
			file, tells := pages(person, name, "/api/v1/widgets/"+card+"/exports", pdf)
			if person == &m.ana && !strings.HasPrefix(name, "split") && !tells || name == "open" && file == "" {
				t.Errorf("the PDF of %s says nothing to %s", name, person.User.Name)
			}
		}
		file, tells := pages(person, "the dashboard", m.board+"/exports", inPortuguese)
		if file == "" || person == &m.ana && !tells {
			t.Errorf("the dashboard says nothing to %s", person.User.Name)
		}
	}

	// The page that an editor sees while writing a report, with the totals of its groups.
	grouped := tableOf("person", "revenue")
	grouped["query"].(map[string]any)["dimensions"] = []any{map[string]any{"field": "place"}, map[string]any{"field": "person"}}
	grouped["display"] = map[string]any{"type": "table", "report": map[string]any{"groups": []any{map[string]any{"col": "place"}}}}
	for _, person := range m.people()[:2] {
		answer := m.send(person, http.MethodPost, "/api/v1/widgets/preview/report", map[string]any{"kind": "model", "datasetUlid": m.dataset, "spec": grouped}).AssertOK()
		contains(t, answer.Body, "data:image/png;base64,")
		if tells := m.check(t, "the first page", person, seen()); person == &m.ana && !tells {
			t.Error("the first page says nothing to Ana")
		}
	}

	// The one of an email is drawn as whoever subscribed. A card made of SQL would stop it.
	owner := m.client.WithToken(m.ana.Token)
	owner.PatchJSON(m.board, map[string]any{"layout": showing(m.cards["open"], m.cards["persons"], m.cards["closed"])}).AssertOK()
	owner.PostJSON(m.board+"/publish", nil).AssertOK()
	mailtest.New(m.client)
	before := seen()
	subscription := ulidOf(t, m.send(&m.eva, http.MethodPost, m.board+"/subscriptions", map[string]any{
		"scheduleKind": "daily", "hour": 11, "attachments": []string{"pdf"}, "recipients": []string{"board@example.com"},
	}).AssertStatus(http.StatusCreated).Body)
	m.send(&m.eva, http.MethodPost, m.board+"/subscriptions/"+subscription+"/send", nil).AssertStatus(http.StatusAccepted)
	if seen() == before {
		t.Error("the email has no PDF")
	}
	m.check(t, "the PDF of an email", &m.eva, seen())

	// A file is of what its owner could read when it was made.
	card, _ := pages(&m.eva, "the card", "/api/v1/widgets/"+m.cards["open"]+"/exports", pdf)
	board, _ := pages(&m.eva, "the dashboard", m.board+"/exports", inPortuguese)
	if card == "" || board == "" {
		t.Fatalf("Eva has no file of the card (%q) or of the dashboard (%q)", card, board)
	}
	if _, err := db.Table("data_source_row_grants").WhereEq("user_id", m.eva.User.ID).Delete(m.client.Context()); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{card, board} {
		refused(t, m.send(&m.eva, http.MethodGet, file, nil), http.StatusForbidden, "export.outdated")
	}
}

// outside is for visitors, who are nobody that a rule could be about.
func (m *market) outside(t *testing.T) {
	visitors := map[string]*laraveltest.Client{public + m.places["token"]: m.client, embed + "/dashboards/" + m.places["dashboard"]: m.client.WithToken(m.places["embed"])}
	for address, visitor := range visitors {
		addresses := []string{address}
		for _, card := range m.cards {
			inside := address + "/widgets/" + card
			if strings.HasPrefix(address, embed) {
				inside = embed + "/widgets/" + card
			}
			addresses = append(addresses, inside+"/render", inside+"/render?reading={}", inside+"/summary?reading={}&column=revenue")
		}
		for _, address := range addresses {
			m.client.Travel(61 * time.Second)
			answer := visitor.Get(address)
			m.check(t, address, &m.leo, answer.Body)
			m.check(t, address, &m.eva, answer.Body)
			if answer.Status < 400 {
				t.Errorf("%s answers a visitor: %s", address, answer.Body)
			}
		}
	}
}

// attached are the texts of the files of an email.
func attached(t *testing.T, email any) (texts []string) {
	t.Helper()
	written, err := json.Marshal(email)
	if err != nil {
		t.Fatal(err)
	}
	for _, encoded := range regexp.MustCompile(`"[A-Za-z0-9+/]{40,}={0,2}"`).FindAllString(string(written), -1) {
		if file, err := base64.StdEncoding.DecodeString(strings.Trim(encoded, `"`)); err == nil {
			texts = append(texts, unpacked(t, &webtest.Response{Body: string(file)}))
		}
	}

	return texts
}
