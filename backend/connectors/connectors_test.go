package connectors_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	_ "modernc.org/sqlite"

	"app/connectors"
	"app/engine/lake"
	"app/mails"
	"app/models"
	"app/services"
	"app/tests"
)

const (
	base        = "/api/v1/connectors"
	connections = base + "/connections"
	accounts    = base + "/accounts"
)

var noon = time.Date(2026, 1, 10, 15, 0, 0, 0, time.UTC) // it is noon in São Paulo

// agency is an organization whose people connect the accounts of the service.
type agency struct {
	t                  *testing.T
	client             *laraveltest.Client
	service            *service
	ana, eva, leo, bia tests.Person // the owner, an editor, a reader, and somebody of another one
	root               string
}

func open(t *testing.T, variables map[string]string) *agency {
	t.Helper()
	a := &agency{t: t, service: start(t), root: t.TempDir()}
	settings := map[string]string{"MD_SQLITE_ROOT": a.root, "MD_CONNECTORS_PRIVATE_NETWORKS": "true", "MD_SESSION_IDLE_MINUTES": "1000000", "MD_SESSION_MAX_HOURS": "100000"}
	maps.Copy(settings, variables)
	a.client = tests.New(t, settings)
	if variables["DATABASE_URL"] != "" {
		run(t, a.client, "migrate")
	}
	a.client.TravelTo(noon)
	in := services.From(a.client.Context()).Accounts
	in.Bases = a.service.bases()
	in.Sleep = func(context.Context, time.Duration) error { return nil }
	a.ana = tests.Join(t, a.client, "ana@example.com", models.Owner, nil)
	a.eva = tests.Join(t, a.client, "eva@example.com", models.Editor, &a.ana.Organization)
	a.leo = tests.Join(t, a.client, "leo@example.com", models.Viewer, &a.ana.Organization)
	a.bia = tests.Join(t, a.client, "bia@example.com", models.Owner, nil)
	a.service.fill()

	return a
}

// as gives time for whoever asked too much to ask again.
func (a *agency) as(person tests.Person) *laraveltest.Client {
	a.client.Travel(7 * time.Second)

	return a.client.WithToken(person.Token)
}

func data[T any](t *testing.T, response *webtest.Response) T {
	t.Helper()
	var body struct {
		Data T `json:"data"`
	}
	if err := json.Unmarshal([]byte(response.Body), &body); err != nil {
		t.Fatalf("%v: %s", err, response.Body)
	}

	return body.Data
}

// whole is the answer with its meta.
func whole[T any](t *testing.T, response *webtest.Response) T {
	t.Helper()
	var body T
	if err := json.Unmarshal([]byte(response.Body), &body, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatalf("%v: %s", err, response.Body)
	}

	return body
}

func refused(t *testing.T, response *webtest.Response, status int, code string) {
	t.Helper()
	if response.Status != status || !strings.Contains(response.Body, `"`+code+`"`) {
		t.Errorf("%d %s, and not %d %s", response.Status, response.Body, status, code)
	}
}

func (a *agency) register(person tests.Person) {
	a.t.Helper()
	a.as(person).PutJSON(base+"/apps/fake", map[string]any{"clientId": "client-1", "clientSecret": appSecret, "fields": map[string]any{"developerToken": "d3veloper"}}).AssertOK()
}

// begin gives the state that the person takes to the service.
func (a *agency) begin(person tests.Person, more map[string]any) string {
	a.t.Helper()
	body := map[string]any{"connector": "fake_ads"}
	maps.Copy(body, more)
	address, err := url.Parse(data[struct {
		URL string `json:"url"`
	}](a.t, a.as(person).PostJSON(base+"/logins", body).AssertOK()).URL)
	if err != nil || !strings.HasPrefix(address.String(), authorizePage) || !strings.HasSuffix(address.Query().Get("redirect_uri"), "/connectors/callback") {
		a.t.Fatal(address, err)
	}

	return address.Query().Get("state")
}

func (a *agency) finish(person tests.Person, state string) *webtest.Response {
	return a.as(person).PostJSON(base+"/logins/finish", map[string]any{"state": state, "code": "good"})
}

func (a *agency) connect(person tests.Person) models.ConnectorConnectionSummary {
	a.t.Helper()

	return data[models.ConnectorConnectionSummary](a.t, a.finish(person, a.begin(person, nil)).AssertOK())
}

func (a *agency) add(person tests.Person, connection string, body map[string]any) []models.ConnectorAccountSummary {
	a.t.Helper()
	whole := map[string]any{"connection": connection, "hours": 24, "dataSourceName": "Clients", "accounts": []any{map[string]any{"reference": "111"}}}
	maps.Copy(whole, body)

	return data[[]models.ConnectorAccountSummary](a.t, a.as(person).PostJSON(accounts, whole).AssertStatus(http.StatusCreated))
}

func (a *agency) show(ulid string) models.ConnectorAccountSummary {
	a.t.Helper()

	return data[models.ConnectorAccountSummary](a.t, a.as(a.ana).Get(accounts+"/"+ulid).AssertOK())
}

// states are how the last reading of each table ended.
func states(account models.ConnectorAccountSummary) string {
	var found []string
	for _, table := range account.Tables {
		text := table.Stream + ":none"
		if run := table.LastRun; run != nil {
			text = table.Stream + ":" + run.Status
			if run.Error != nil {
				text += " " + *run.Error
			}
		}
		found = append(found, text)
	}

	return strings.Join(found, ", ")
}

const allDone = "days:done, orders:done, campaigns:done, followers:done"

func (a *agency) tick(later time.Duration) {
	a.t.Helper()
	a.client.Travel(later)
	if err := connectors.Tick(a.client.Context()); err != nil {
		a.t.Fatal(err)
	}
}

// rows reads the file of a data source as it is on the disk.
func rows(t *testing.T, path, query string) string {
	t.Helper()
	file, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	found, err := file.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer found.Close()
	names, _ := found.Columns()
	var lines []string
	for found.Next() {
		cells := make([]any, len(names))
		into := make([]any, len(names))
		for i := range cells {
			into[i] = &cells[i]
		}
		if err := found.Scan(into...); err != nil {
			t.Fatal(err)
		}
		texts := make([]string, len(cells))
		for i, cell := range cells {
			if at, ok := cell.(time.Time); ok {
				cell = strings.TrimSuffix(at.UTC().Format(time.DateTime), " 00:00:00")
			}
			if text, ok := cell.([]byte); ok {
				cell = string(text)
			}
			texts[i] = fmt.Sprint(cell)
		}
		lines = append(lines, strings.Join(texts, "/"))
	}

	return strings.Join(lines, " ")
}

func (a *agency) shelf(account models.ConnectorAccountSummary) string {
	a.t.Helper()
	found, err := filepath.Glob(filepath.Join(a.root, "uploads", "*", strings.ToLower(account.DataSource.ULID)+".sqlite"))
	if err != nil || len(found) != 1 {
		a.t.Fatal(found, err)
	}

	return found[0]
}

func TestAnAccountIsReadAndKeptUpToDate(t *testing.T) {
	a := open(t, nil)
	a.register(a.ana)
	connection := a.connect(a.ana)
	if connection.Status != "active" || *connection.Identity != "ana@ads.example" {
		t.Fatalf("%+v", connection)
	}
	account := a.show(a.add(a.ana, connection.ULID, nil)[0].ULID)
	if got := states(account); got != allDone {
		t.Fatal(got)
	}
	if got, want := a.service.asks(), "111/days 2026-01-05..2026-01-09|111/days 2026-01-05..2026-01-09 2|111/days 2026-01-09..2026-01-11|"+
		"111/orders ..2026-01-10|111/orders ..2026-01-10 2|111/campaigns ..|111/followers 2026-01-10..2026-01-11"; strings.ReplaceAll(got, "0001-01-01", "") != want {
		t.Errorf("it asked\n%s\nand not\n%s", got, want)
	}
	shelf := a.shelf(account)
	if got := rows(t, shelf, "SELECT date, spend, clicks, account_id FROM fake_ads_days ORDER BY date"); got !=
		"2026-01-05/10.5/5/111 2026-01-06/10.5/6/111 2026-01-07/10.5/7/111 2026-01-08/10.5/8/111 2026-01-09/10.5/9/111 2026-01-10/10.5/10/111" {
		t.Error(got)
	}
	if got := rows(t, shelf, "SELECT name FROM pragma_table_info('fake_ads_days')"); strings.Contains(got, "email") {
		t.Error("a personal column was read without anybody asking:", got)
	}

	// The next day a number of before changed, an order too, and one was deleted.
	a.service.set(func() {
		days := a.service.data["111/days"]
		days[4]["clicks"] = 99
		a.service.data["111/days"] = append(days, record{"date": "2026-01-11", "campaign": "one", "spend": 1, "clicks": 11, "surprise": 1})
		a.service.data["111/orders"] = []record{{"id": 2, "total": 22, "updated": "2026-01-11"}, {"id": 3, "total": 30, "updated": "2026-01-03"}, {"id": 4, "total": 40, "updated": "2026-01-11"}}
		a.service.data["111/campaigns"] = []record{{"id": 2, "name": "two"}}
		a.service.data["111/followers"] = []record{{"count": 101}}
	})
	a.tick(24 * time.Hour)
	if got := a.service.asks(); !strings.HasPrefix(got, "111/days 2026-01-08..2026-01-12") || !strings.Contains(got, "111/orders 2026-01-10..2026-01-11") {
		t.Error("it did not ask only for what may have changed:", got)
	}
	if got := rows(t, shelf, "SELECT date, clicks FROM fake_ads_days WHERE date > '2026-01-08' ORDER BY date"); got != "2026-01-09/99 2026-01-10/10 2026-01-11/11" {
		t.Error(got)
	}
	if got := rows(t, shelf, "SELECT id, total FROM fake_ads_orders ORDER BY id"); got != "1/10 2/22 3/30 4/40" {
		t.Error(got)
	}
	if got := rows(t, shelf, "SELECT id FROM fake_ads_campaigns"); got != "2" {
		t.Error(got)
	}
	if got := rows(t, shelf, "SELECT date, count FROM fake_ads_followers ORDER BY date"); got != "2026-01-10/100 2026-01-11/101" {
		t.Error(got)
	}
	if fresh := a.show(account.ULID).Tables[0].Fresh; !slices.Equal(fresh, []string{"surprise"}) {
		t.Error("nobody said that there is something new:", fresh)
	}

	// Once a week all of a table of changes is read, and what is not there any more goes.
	for range 7 {
		a.tick(24 * time.Hour)
	}
	if got := rows(t, shelf, "SELECT id, total FROM fake_ads_orders ORDER BY id"); got != "2/22 3/30 4/40" {
		t.Error("the order that was deleted is still there:", got)
	}

	// The titles are the ones of people.
	table := a.as(a.ana).Get("/api/v1/metadata/datasources/" + account.DataSource.ULID).AssertOK().Body
	for _, want := range []string{"Fake Ads · By day", `"Spend"`, `"currency"`, "BRL", `"Account"`} {
		if !strings.Contains(table, want) {
			t.Errorf("there is no %s in %s", want, table)
		}
	}
}

func TestTheDaysWithAHoleAreNotSaidToBeThere(t *testing.T) {
	a := open(t, nil)
	a.register(a.ana)
	account := a.add(a.ana, a.connect(a.ana).ULID, nil)[0]
	since := func() string { a.t.Helper(); return (*a.show(account.ULID).Tables[0].Since)[:10] }
	if since() != "2026-01-05" {
		t.Fatal(since())
	}
	redo := func(from, to string) {
		t.Helper()
		a.as(a.ana).PostJSON(accounts+"/"+account.ULID+"/redo", map[string]any{"from": from, "to": to}).AssertOK()
	}
	a.service.asks()
	redo("2025-11-01", "2025-11-03")
	if got := a.service.asks(); !strings.Contains(got, "111/days 2025-11-01..2025-11-04") || strings.Contains(got, "followers") || since() != "2026-01-05" {
		t.Error(got, since())
	}
	redo("2025-12-30", "2026-01-04")
	if since() != "2025-12-30" {
		t.Error(since())
	}
	for _, period := range [][2]string{{"2026-01-05", "2026-01-01"}, {"yesterday", "2026-01-01"}, {"2001-01-01", "2026-01-01"}} {
		refused(t, a.as(a.ana).PostJSON(accounts+"/"+account.ULID+"/redo", map[string]any{"from": period[0], "to": period[1]}), 422, "validation.failed")
	}
}

func TestTheAccountsOfOneServiceShareItsTables(t *testing.T) {
	a := open(t, nil)
	a.register(a.ana)
	connection := a.connect(a.ana)
	both := a.add(a.ana, connection.ULID, map[string]any{"accounts": []any{map[string]any{"reference": "111", "name": "Shoes"}, map[string]any{"reference": "222", "personal": map[string]any{"days": []any{"email"}}}}})
	shelf := a.shelf(both[0])
	count := func() string {
		return rows(t, shelf, "SELECT account_id, account_name, count(*), count(email) FROM fake_ads_days GROUP BY 1, 2 ORDER BY 1")
	}
	if got := count(); got != "111/Shoes/6/0 222/Bakery/6/6" {
		t.Fatal(got)
	}
	refused(t, a.as(a.ana).PostJSON(accounts, map[string]any{"connection": connection.ULID, "hours": 24, "dataSourceUlid": both[0].DataSource.ULID, "accounts": []any{map[string]any{"reference": "111"}}}), 409, "connector.duplicate")
	refused(t, a.as(a.ana).PostJSON(accounts, map[string]any{"connection": connection.ULID, "hours": 24, "accounts": []any{map[string]any{"reference": "999"}}}), 422, "connector.missing")

	// A table of the lake that is copied from them is told of each change. Nothing begins here: there is no lake.
	ctx := a.client.Context()
	source, err := model.Query[models.DataSource]().WhereEq("ulid", both[0].DataSource.ULID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	table := models.LakeTable{
		OrganizationID: a.ana.Organization.ID, DataSourceID: source.ID, SourceTable: "fake_ads_days", Name: "days", Label: "Days", Mode: models.LakeWhole,
		Columns: db.NewJSON([]lake.Column{{Name: "account_id", Treatment: lake.Keep}, {Name: "email", Treatment: lake.Keep}}),
		Rhythm:  new(db.NewJSON(lake.Rhythm{Kind: "daily"})),
	}
	if err := model.Create(ctx, &table); err != nil {
		t.Fatal(err)
	}
	told := func(want string) {
		t.Helper()
		found, err := model.Query[models.LakeArrival]().OrderBy("account").Get(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var all []string
		for _, one := range found {
			all = append(all, fmt.Sprintf("%s/%t", one.Account, one.Gone))
		}
		if got := strings.Join(all, " "); got != want {
			t.Errorf("the lake was told %q, and not %q", got, want)
		}
	}
	a.tick(25 * time.Hour)
	told("111/false 222/false")

	a.as(a.eva).PatchJSON(accounts+"/"+both[0].ULID, map[string]any{"name": "Boots"}).AssertOK()
	a.as(a.eva).PatchJSON(accounts+"/"+both[1].ULID, map[string]any{"personal": map[string]any{"days": []any{}}}).AssertOK()
	told("/true 111/false 222/false")
	if got := count(); got != "111/Boots/6/0 222/Bakery/6/0" {
		t.Error(got)
	}
	a.as(a.eva).Delete(accounts + "/" + both[1].ULID).AssertNoContent()
	told("/true 111/false 222/true")
	if got := count(); got != "111/Boots/6/0" {
		t.Error(got)
	}
	refused(t, a.as(a.ana).Delete(connections+"/"+connection.ULID), 409, "connector.in_use")
	a.as(a.eva).Delete(accounts + "/" + both[0].ULID).AssertNoContent()
	if got := rows(t, shelf, "SELECT name FROM sqlite_master WHERE type = 'table'"); got != "" {
		t.Error(got)
	}
	a.as(a.ana).Delete(connections + "/" + connection.ULID).AssertNoContent()
	if len(a.service.revoked) != 1 {
		t.Error("nobody told the service", a.service.revoked)
	}
}

// A service may take back all that a person gave to an app, so it is only told with the last connection.
func TestTheServiceIsToldWithTheLastConnectionOfAPerson(t *testing.T) {
	a := open(t, nil)
	a.register(a.ana)
	a.register(a.bia) // the same app, as with the one of the installation
	first, second, away := a.connect(a.ana), a.connect(a.ana), a.connect(a.bia)
	a.service.set(func() { a.service.who = "eva" })
	other := a.connect(a.ana)
	for _, one := range []struct {
		person     tests.Person
		connection string
		told       int
	}{{a.ana, first.ULID, 0}, {a.ana, other.ULID, 1}, {a.ana, second.ULID, 1}, {a.bia, away.ULID, 2}} {
		a.as(one.person).Delete(connections + "/" + one.connection).AssertNoContent()
		told := 0
		a.service.set(func() { told = len(a.service.revoked) })
		if told != one.told {
			t.Errorf("the service was told %d times, and not %d", told, one.told)
		}
	}
	if left, err := model.Query[models.ConnectorConnection]().Count(a.client.Context()); err != nil || left != 0 {
		t.Error(left, err)
	}
}

// Whoever edits the tables does not choose what the credential of somebody else opens.
func TestOnlyWhoConnectedPointsAnAccountSomewhereElse(t *testing.T) {
	a := open(t, nil)
	var asked []string
	server := start(t)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		fmt.Fprint(w, `[{"id": 1, "email": "a@private.example"}]`)
	})
	connection := data[models.ConnectorConnectionSummary](t, a.as(a.ana).PostJSON(connections, map[string]any{
		"connector": "rest", "fields": map[string]any{"url": server.URL, "auth": "bearer", "key": "k3y-of-ana"},
	}).AssertStatus(http.StatusCreated))
	options := func(path string) map[string]any {
		return map[string]any{"table": "orders", "path": path, "columns": []any{map[string]any{"name": "id", "from": "id", "type": "integer"}}}
	}
	account := a.add(a.ana, connection.ULID, map[string]any{"accounts": []any{map[string]any{"name": "Orders", "options": options("orders")}}})[0]
	stored := func() string {
		t.Helper()
		row, err := model.Query[models.ConnectorAccount]().WhereEq("ulid", account.ULID).First(a.client.Context())
		if err != nil {
			t.Fatal(err)
		}

		return fmt.Sprint(row.Options.V["path"])
	}
	asked = nil
	key := data[struct {
		Key string `json:"key"`
	}](t, a.as(a.ana).PostJSON("/api/v1/organizations/current/api-keys", map[string]any{"name": "robot", "role": "admin"}).AssertStatus(http.StatusCreated)).Key
	for who, token := range map[string]string{"an editor": a.eva.Token, "a key of the API": key} {
		a.client.Travel(time.Minute)
		refused(t, a.client.WithToken(token).PatchJSON(accounts+"/"+account.ULID, map[string]any{"options": options("salaries")}), 403, "auth.forbidden")
		if stored() != "orders" || len(asked) != 0 {
			t.Errorf("%s changed it: %s %v", who, stored(), asked)
		}
		shown := data[models.ConnectorAccountSummary](t, a.client.WithToken(token).Get(accounts+"/"+account.ULID).AssertOK())
		if !shown.CanEdit || shown.CanChange || len(shown.Options) != 0 {
			t.Errorf("%s: %+v", who, shown)
		}
		a.client.WithToken(token).PatchJSON(accounts+"/"+account.ULID, map[string]any{"name": "Requests", "hours": 6}).AssertOK()
	}
	shown := data[models.ConnectorAccountSummary](t, a.as(a.ana).PatchJSON(accounts+"/"+account.ULID, map[string]any{"options": options("refunds")}).AssertOK())
	if stored() != "refunds" || !shown.CanChange || !slices.Contains(asked, "/refunds") {
		t.Error(stored(), asked)
	}

	// The same for what is personal.
	a.register(a.ana)
	ads := a.add(a.ana, a.connect(a.ana).ULID, map[string]any{"accounts": []any{map[string]any{"reference": "111", "personal": map[string]any{"days": []any{"email"}}}, map[string]any{"reference": "222"}}})
	refused(t, a.as(a.eva).PatchJSON(accounts+"/"+ads[1].ULID, map[string]any{"personal": map[string]any{"days": []any{"email"}}}), 403, "auth.forbidden")
	a.as(a.eva).PatchJSON(accounts+"/"+ads[0].ULID, map[string]any{"personal": map[string]any{"days": []any{}}}).AssertOK()
	a.as(a.ana).PatchJSON(accounts+"/"+ads[1].ULID, map[string]any{"personal": map[string]any{"days": []any{"email"}}}).AssertOK()
	if got := rows(t, a.shelf(ads[0]), "SELECT account_id, count(email) FROM fake_ads_days GROUP BY 1 ORDER BY 1"); got != "111/0 222/6" {
		t.Error(got)
	}
}

func TestAnotherOrganizationDoesNotKnowOfIt(t *testing.T) {
	a := open(t, nil)
	a.register(a.ana)
	connection := a.connect(a.ana)
	account := a.add(a.ana, connection.ULID, nil)[0]
	for _, person := range []tests.Person{a.bia, a.eva} { // and an editor does not know of the connection of the owner
		for _, ask := range []func(*laraveltest.Client) *webtest.Response{
			func(c *laraveltest.Client) *webtest.Response {
				return c.PatchJSON(connections+"/"+connection.ULID, map[string]any{"name": "mine"})
			},
			func(c *laraveltest.Client) *webtest.Response { return c.Delete(connections + "/" + connection.ULID) },
			func(c *laraveltest.Client) *webtest.Response {
				return c.PostJSON(connections+"/"+connection.ULID+"/check", nil)
			},
			func(c *laraveltest.Client) *webtest.Response {
				return c.Get(connections + "/" + connection.ULID + "/accounts")
			},
			func(c *laraveltest.Client) *webtest.Response {
				return c.PostJSON(connections+"/"+connection.ULID+"/explore", nil)
			},
			func(c *laraveltest.Client) *webtest.Response {
				return c.PostJSON(accounts, map[string]any{"connection": connection.ULID, "hours": 24, "accounts": []any{map[string]any{"reference": "222"}}})
			},
			func(c *laraveltest.Client) *webtest.Response {
				return c.PostJSON(base+"/logins", map[string]any{"connector": "fake_ads", "connection": connection.ULID})
			},
		} {
			refused(t, ask(a.as(person)), 404, "resource.not_found")
		}
		if got := a.as(person).Get(connections).AssertOK().Body; strings.Contains(got, connection.ULID) {
			t.Error(got)
		}
	}
	for _, path := range []string{"", "/runs"} {
		refused(t, a.as(a.bia).Get(accounts+"/"+account.ULID+path), 404, "resource.not_found")
	}
	for _, path := range []string{"/sync", "/redo", "/cancel"} {
		refused(t, a.as(a.bia).PostJSON(accounts+"/"+account.ULID+path, map[string]any{"from": "2026-01-01", "to": "2026-01-02"}), 404, "resource.not_found")
	}
	refused(t, a.as(a.bia).PatchJSON(accounts+"/"+account.ULID, map[string]any{"name": "mine"}), 404, "resource.not_found")
	refused(t, a.as(a.bia).Delete(accounts+"/"+account.ULID), 404, "resource.not_found")
	refused(t, a.as(a.bia).Get("/api/v1/datasources/"+account.DataSource.ULID+"/schema"), 404, "resource.not_found")
	if got := a.as(a.bia).Get(accounts).AssertOK().Body; strings.Contains(got, account.ULID) {
		t.Error(got)
	}
	// Nobody else points a data source at the file, not even in the same organization.
	for _, person := range []tests.Person{a.bia, a.eva} {
		if got := a.as(person).PostJSON("/api/v1/datasources", map[string]any{"name": "Theirs", "engine": "sqlite", "database": a.shelf(account)}); got.Status != 422 {
			t.Error(got.Status, got.Body)
		}
	}
	refused(t, a.as(a.eva).PatchJSON("/api/v1/datasources/"+account.DataSource.ULID, map[string]any{"database": filepath.Join(a.root, "other.sqlite")}), 422, "datasource.invalid")

	// Who may not see the data source does not see its accounts either.
	hidden := a.add(a.ana, connection.ULID, map[string]any{"restricted": true, "dataSourceName": "Secret client", "accounts": []any{map[string]any{"reference": "222"}}})[0]
	for _, person := range []tests.Person{a.eva, a.leo} {
		refused(t, a.as(person).Get(accounts+"/"+hidden.ULID), 404, "resource.not_found")
		if got := a.as(person).Get(accounts).AssertOK().Body; strings.Contains(got, hidden.ULID) || !strings.Contains(got, account.ULID) {
			t.Error(got)
		}
	}
	refused(t, a.as(a.leo).Get(connections), 403, "auth.forbidden")
	refused(t, a.as(a.eva).Get(base+"/apps"), 403, "auth.forbidden")
}

func TestASignInIsOfWhoBeganIt(t *testing.T) {
	a := open(t, nil)
	refused(t, a.as(a.ana).PostJSON(base+"/logins", map[string]any{"connector": "fake_ads"}), 422, "connector.no_app")
	a.register(a.ana)
	a.register(a.bia)

	state := a.begin(a.ana, nil)
	refused(t, a.finish(a.eva, state), 422, "connector.login_expired")
	refused(t, a.finish(a.bia, state), 422, "connector.login_expired")
	a.finish(a.ana, state).AssertOK()
	refused(t, a.finish(a.ana, state), 422, "connector.login_expired")
	refused(t, a.finish(a.ana, "made-up"), 422, "connector.login_expired")

	state = a.begin(a.ana, nil)
	a.client.Travel(16 * time.Minute)
	refused(t, a.finish(a.ana, state), 422, "connector.login_expired")

	state = a.begin(a.ana, nil)
	refused(t, a.as(a.ana).PostJSON(base+"/logins/finish", map[string]any{"state": state}), 422, "connector.login_refused")
	if count, err := model.Query[models.ConnectorConnection]().Count(a.client.Context()); err != nil || count != 1 {
		t.Error(count, err)
	}

	// Connecting again is for the same account of the service.
	connection := data[[]models.ConnectorConnectionSummary](t, a.as(a.ana).Get(connections).AssertOK())[0]
	a.service.set(func() { a.service.who = "somebody" })
	refused(t, a.finish(a.ana, a.begin(a.ana, map[string]any{"connection": connection.ULID})), 422, "connector.other_person")
	a.service.set(func() { a.service.who = "ana" })
	if again := data[models.ConnectorConnectionSummary](t, a.finish(a.ana, a.begin(a.ana, map[string]any{"connection": connection.ULID})).AssertOK()); again.ULID != connection.ULID {
		t.Error(again)
	}
}

func TestAConnectionThatEndsIsSaidOnce(t *testing.T) {
	a := open(t, nil)
	emails := mailtest.New(a.client)
	a.register(a.ana)
	connection := a.connect(a.ana)
	account := a.add(a.ana, connection.ULID, nil)[0]

	// The access ends each hour, and nobody notices.
	a.service.expire()
	a.tick(24 * time.Hour)
	if got := states(a.show(account.ULID)); got != allDone {
		t.Fatal(got)
	}
	emails.AssertNothingSent()

	a.service.expire()
	a.service.set(func() { clear(a.service.renewal) })
	a.tick(24 * time.Hour)
	a.tick(24 * time.Hour)
	shown := a.show(account.ULID)
	if got := states(shown); !strings.HasPrefix(got, "days:failed connector.unauthorized") || shown.Connection.Status != "reconnect" {
		t.Error(got, shown.Connection)
	}
	emails.AssertQueuedTimes[mails.Account](1) // Ana both connected and is the owner
	if got := rows(t, a.shelf(account), "SELECT count(*) FROM fake_ads_days"); got != "6" {
		t.Error("the numbers of before are gone:", got)
	}
	a.finish(a.ana, a.begin(a.ana, map[string]any{"connection": connection.ULID})).AssertOK()
	if got := states(a.show(account.ULID)); got != allDone {
		t.Error(got)
	}

	// One that nobody uses is renewed long before it ends.
	a.as(a.ana).PatchJSON(accounts+"/"+account.ULID, map[string]any{"enabled": false}).AssertOK()
	for range 12 {
		a.tick(10 * 24 * time.Hour)
	}
	a.as(a.ana).PostJSON(connections+"/"+connection.ULID+"/check", nil).AssertOK()
}

func TestAServiceThatIsBusyIsWaitedFor(t *testing.T) {
	a := open(t, nil)
	a.register(a.ana)
	connection := a.connect(a.ana)
	busy := true
	a.service.set(func() {
		a.service.refuse = func(w http.ResponseWriter, r *http.Request) bool {
			if !busy || r.URL.Path != "/api/111/orders" || r.URL.Query().Get("after") == "" {
				return false
			}
			w.Header().Set("Retry-After", "1800")
			w.WriteHeader(http.StatusTooManyRequests)

			return true
		}
	})
	account := a.add(a.ana, connection.ULID, nil)[0]
	if got := states(a.show(account.ULID)); got != "days:done, orders:waiting connector.limited, campaigns:done, followers:done" {
		t.Fatal(got)
	}
	refused(t, a.as(a.ana).PatchJSON(accounts+"/"+account.ULID, map[string]any{"hours": 2}), 422, "validation.failed")
	a.service.asks()
	a.tick(10 * time.Minute)
	if got := a.service.asks(); got != "" {
		t.Error("it did not wait:", got)
	}
	a.service.set(func() { busy = false })
	a.tick(25 * time.Minute)
	if got := a.service.asks(); got != "111/orders ..2026-01-10 2" {
		t.Error("it did not go on from where it was:", got)
	}
	if got := rows(t, a.shelf(account), "SELECT id FROM fake_ads_orders ORDER BY id"); got != "1 2 3" || states(a.show(account.ULID)) != allDone {
		t.Error(got, states(a.show(account.ULID)))
	}
}

// What a service says, what somebody typed and what a token is are nowhere to be read.
func TestNoCredentialIsEverShown(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(before)

	path := filepath.Join(t.TempDir(), "app.sqlite")
	a := open(t, map[string]string{"DATABASE_URL": "sqlite:" + path})
	server := start(t)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprintf(w, `{"error": "key %s", "code": %q}`, r.URL.RawQuery, r.URL.Query().Get("token"))
	})
	a.register(a.ana)
	connection := a.connect(a.ana)
	account := a.add(a.ana, connection.ULID, nil)[0]
	a.service.expire()
	a.service.set(func() { clear(a.service.renewal) })
	var seen strings.Builder
	say := func(response *webtest.Response) { seen.WriteString(response.Body) }
	say(a.as(a.ana).PostJSON(connections+"/"+connection.ULID+"/check", nil))
	say(a.as(a.ana).PostJSON(accounts+"/"+account.ULID+"/sync", nil))
	say(a.as(a.ana).PostJSON(connections, map[string]any{"connector": "rest", "fields": map[string]any{"url": server.URL, "auth": "query", "keyName": "token", "key": "typed-k3y"}}))
	for _, address := range []string{base, base + "/apps", connections, accounts, accounts + "/" + account.ULID, accounts + "/" + account.ULID + "/runs"} {
		say(a.as(a.ana).Get(address).AssertOK())
	}
	seen.WriteString(log.String())
	kept := 0
	for table := range strings.FieldsSeq(rows(t, path, "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'")) {
		content := rows(t, path, `SELECT * FROM "`+table+`"`)
		if strings.HasPrefix(table, "connector_") && content != "" {
			kept++
		}
		seen.WriteString(content)
	}
	if kept < 5 {
		t.Errorf("only %d tables of the accounts have something to look at", kept)
	}
	for _, secret := range []string{appSecret, "d3veloper", "access-t0ken", "renewal-t0ken", "typed-k3y"} {
		if at := strings.Index(seen.String(), secret); at >= 0 {
			t.Errorf("%s is in %q", secret, seen.String()[max(0, at-200):at+len(secret)])
		}
	}
}

func TestAKeyDoesNotFollowItsAddress(t *testing.T) {
	a := open(t, nil)
	got := []string{}
	server, thief := start(t), start(t)
	answer := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Authorization"))
		fmt.Fprint(w, `[]`)
	})
	server.Config.Handler, thief.Config.Handler = answer, answer
	connection := data[models.ConnectorConnectionSummary](t, a.as(a.ana).PostJSON(connections, map[string]any{
		"connector": "rest", "fields": map[string]any{"url": server.URL + "/v1", "auth": "bearer", "key": "typed-k3y"},
	}).AssertStatus(http.StatusCreated))
	if connection.Fields["key"] != "" || connection.Fields["url"] != server.URL+"/v1" {
		t.Error(connection.Fields)
	}
	got = nil
	refused(t, a.as(a.ana).PatchJSON(connections+"/"+connection.ULID, map[string]any{"fields": map[string]any{"url": thief.URL}}), 422, "validation.failed")
	if len(got) != 0 {
		t.Error("the other server was called", got)
	}
	a.as(a.ana).PatchJSON(connections+"/"+connection.ULID, map[string]any{"fields": map[string]any{"url": server.URL + "/v2"}}).AssertOK()
	a.as(a.ana).PatchJSON(connections+"/"+connection.ULID, map[string]any{"fields": map[string]any{"url": thief.URL, "key": "another"}}).AssertOK()
	if !slices.Equal(got, []string{"Bearer typed-k3y", "Bearer another"}) {
		t.Error(got)
	}
}

func TestTheNetworkOfTheInstallationIsClosed(t *testing.T) {
	a := open(t, map[string]string{"MD_CONNECTORS_PRIVATE_NETWORKS": ""})
	for _, address := range []string{a.service.URL, "http://169.254.169.254/latest", "http://localhost:5432"} {
		refused(t, a.as(a.ana).PostJSON(connections, map[string]any{"connector": "rest", "fields": map[string]any{"url": address}}), 422, "connector.address")
	}
	if got := a.service.asks(); got != "" {
		t.Error(got)
	}
}

// TestTheOneThatIsKilled is the server that stops in the middle, in the test below.
func TestTheOneThatIsKilled(t *testing.T) {
	path := os.Getenv("MD_TEST_KILLED")
	if path == "" {
		t.Skip("it runs by the other test")
	}
	client := tests.New(t, map[string]string{"DATABASE_URL": "sqlite:" + path, "MD_SQLITE_ROOT": filepath.Dir(path), "MD_CONNECTORS_PRIVATE_NETWORKS": "true"})
	client.TravelTo(noon.Add(25 * time.Hour))
	in := services.From(client.Context()).Accounts
	in.Bases = (&service{Server: at(os.Getenv("MD_TEST_SERVICE"))}).bases()
	step, last := 0, 0
	fmt.Sscan(os.Getenv("MD_TEST_STEP"), &last)
	connectors.Watch(func(where string) {
		if step++; step == last {
			fmt.Println("killed at " + where)
			_ = os.Stdout.Sync()
			process, _ := os.FindProcess(os.Getpid())
			_ = process.Kill()
			select {}
		}
	})
	if err := connectors.Tick(client.Context()); err != nil {
		t.Fatal(err)
	}
	fmt.Println("it got to the end")
}

func TestAServerThatStopsNeitherLosesNorRepeatsARow(t *testing.T) {
	first := filepath.Join(t.TempDir(), "app.sqlite")
	a := open(t, map[string]string{"DATABASE_URL": "sqlite:" + first})
	a.register(a.ana)
	account := a.add(a.ana, a.connect(a.ana).ULID, nil)[0]
	if got := states(a.show(account.ULID)); got != allDone {
		t.Fatal(got)
	}
	a.service.set(func() {
		days := a.service.data["111/days"]
		days[5]["clicks"] = 99
		a.service.data["111/days"] = append(days, record{"date": "2026-01-11", "campaign": "one", "spend": 1, "clicks": 11}, record{"date": "2026-01-11", "campaign": "two", "spend": 1, "clicks": 12})
		a.service.data["111/orders"] = []record{{"id": 2, "total": 22, "updated": "2026-01-11"}, {"id": 3, "total": 33, "updated": "2026-01-11"}, {"id": 4, "total": 44, "updated": "2026-01-11"}}
		a.service.data["111/campaigns"] = []record{{"id": 2, "name": "two"}, {"id": 5, "name": "five"}}
		a.service.data["111/followers"] = []record{{"count": 101}}
	})
	if _, err := db.Unprepared(a.client.Context(), "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatal(err)
	}
	want := "2026-01-05/one/5 2026-01-06/one/6 2026-01-07/one/7 2026-01-08/one/8 2026-01-09/one/9 2026-01-10/one/99 2026-01-11/one/11 2026-01-11/two/12|" +
		"1/10 2/22 3/33 4/44|2/two 5/five|2026-01-10/100 2026-01-11/101"
	renewal := maps.Clone(a.service.renewal)
	for step, stages := 1, map[string]bool{}; ; step++ {
		// Each time begins from the same copy of the database, with a way to renew that is good once.
		a.service.set(func() { a.service.renewal = maps.Clone(renewal) })
		where := a.killedAt(t, first, account, step, want)
		if where == "" {
			for _, stage := range []string{"planned", "read", "writing", "delivered", "kept", "finished"} {
				if !stages[stage] {
					t.Errorf("nobody stopped at %s", stage)
				}
			}
			if step < 20 {
				t.Errorf("there were only %d places to stop", step)
			}

			return
		}
		stages[where] = true
	}
}

// killedAt stops a server at the nth place of the readings of a day, lets another one go on,
// and tells which place it was. It is empty when the day ended before.
func (a *agency) killedAt(t *testing.T, first string, account models.ConnectorAccountSummary, step int, want string) string {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "app.sqlite")
	from := a.shelf(account)
	name, err := filepath.Rel(a.root, from)
	if err != nil {
		t.Fatal(err)
	}
	shelf := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(shelf), 0o700); err != nil {
		t.Fatal(err)
	}
	for from, to := range map[string]string{first: path, first + "-wal": path + "-wal", from: shelf, from + "-wal": shelf + "-wal"} {
		if content, err := os.ReadFile(from); err == nil {
			if err := os.WriteFile(to, content, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	copied, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = copied.Exec(`UPDATE data_sources SET "database" = ?`, shelf)
	copied.Close()
	if err != nil {
		t.Fatal(err)
	}

	// Who is killed cleans nothing up.
	left := t.TempDir()
	child := exec.Command(os.Args[0], "-test.run=^TestTheOneThatIsKilled$", "-test.v")
	child.Env = append(slices.DeleteFunc(os.Environ(), func(one string) bool { return strings.HasPrefix(one, "MD_") }),
		"MD_TEST_KILLED="+path, "MD_TEST_SERVICE="+a.service.URL, fmt.Sprint("MD_TEST_STEP=", step), "TMPDIR="+left)
	output, err := child.CombinedOutput()
	_, where, stopped := strings.Cut(string(output), "killed at ")
	where, _, _ = strings.Cut(where, "\n")
	if !stopped && (err != nil || !strings.Contains(string(output), "it got to the end")) {
		t.Fatalf("step %d: %v %s", step, err, output)
	}

	client := tests.New(t, map[string]string{"DATABASE_URL": "sqlite:" + path, "MD_SQLITE_ROOT": root, "MD_CONNECTORS_PRIVATE_NETWORKS": "true"})
	client.TravelTo(noon.Add(25 * time.Hour))
	services.From(client.Context()).Accounts.Bases = a.service.bases()
	for range 4 {
		client.Travel(time.Hour)
		run(t, client, "workflow:recover")
		if err := connectors.Tick(client.Context()); err != nil {
			t.Fatal(err)
		}
	}
	got := strings.Join([]string{
		rows(t, shelf, "SELECT date, campaign, clicks FROM fake_ads_days ORDER BY 1, 2"), rows(t, shelf, "SELECT id, total FROM fake_ads_orders ORDER BY 1"),
		rows(t, shelf, "SELECT id, name FROM fake_ads_campaigns ORDER BY 1"), rows(t, shelf, "SELECT date, count FROM fake_ads_followers ORDER BY 1"),
	}, "|")
	if got != want {
		t.Errorf("stopped %d, at %q, the tables have\n%s\nand not\n%s", step, where, got, want)
	}
	if open, err := model.Query[models.ConnectorRun]().WhereNotNull("open_table_id").Count(client.Context()); err != nil || open != 0 {
		t.Errorf("stopped %d, at %q, %d readings never ended: %v", step, where, open, err)
	}

	return where
}

func run(t *testing.T, client *laraveltest.Client, command string) {
	t.Helper()
	ctx := client.Context()
	if err := services.From(ctx).Run(ctx, console.New(strings.NewReader(""), io.Discard, io.Discard), command); err != nil {
		t.Fatal(command, err)
	}
}

func at(address string) *httptest.Server { return &httptest.Server{URL: address} }

func TestASpreadsheetAtAnAddress(t *testing.T) {
	a := open(t, nil)
	emails := mailtest.New(a.client)
	body := "Cidade,Valor\nRecife,20\nNatal,30\n"
	server := start(t)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) })
	connection := data[models.ConnectorConnectionSummary](t, a.as(a.eva).PostJSON(connections, map[string]any{
		"connector": "file", "fields": map[string]any{"url": server.URL + "/sales.csv"},
	}).AssertStatus(http.StatusCreated))
	column := func(name, from, label, is string) map[string]any {
		return map[string]any{"name": name, "from": from, "label": label, "type": is}
	}
	options := map[string]any{"table": "sales", "columns": []any{column("city", "Cidade", "Town of the shop", "text"), column("amount", "Valor", "amount", "integer")}}
	account := a.add(a.eva, connection.ULID, map[string]any{"accounts": []any{map[string]any{"name": "Shops of the coast", "options": options}}})[0]
	last := func() string {
		run := a.show(account.ULID).Tables[0].LastRun
		text := run.Status + " " + strings.Join(run.Notes, ",")
		if run.Error != nil {
			text += *run.Error + " " + *run.ErrorReason
		}

		return text + ": " + rows(t, a.shelf(account), "SELECT * FROM sales ORDER BY amount")
	}
	if got := last(); got != "done : Recife/20 Natal/30" {
		t.Fatal(got)
	}
	// "sales" and "amount" are also words of the services. What Eva wrote is what everybody sees.
	if got := a.show(account.ULID).Titles["sales"]; got != "Shops of the coast" {
		t.Errorf("the table is %q", got)
	}
	for column, wanted := range map[string]string{"city": "Town of the shop", "amount": "Amount"} {
		if known, err := model.Query[models.ColumnMetadata]().WhereEq("column_name", column).First(a.client.Context()); err != nil || *known.DisplayName != wanted {
			t.Errorf("%s is %v, %v", column, known.DisplayName, err)
		}
	}
	a.tick(24 * time.Hour)
	if got := last(); got != "done same: Recife/20 Natal/30" {
		t.Error(got)
	}

	// A column is gone, and what there is stays until somebody confirms the ones that are there.
	body = "Cidade,Total\nRecife,21\n"
	for range 3 {
		a.tick(24 * time.Hour)
	}
	if got := last(); got != "failed connector.columns amount: Recife/20 Natal/30" {
		t.Error(got)
	}
	emails.AssertQueuedTimes[mails.Account](2) // Eva, who connected it, and Ana, who is the owner
	emails.AssertQueued(func(m mails.Account, email mail.QueuedEmail) bool {
		return email.HasTo("eva@example.com") && m.Subject == "Not updated: Shops of the coast" && len(m.Text) == 2
	})
	options["columns"] = []any{column("city", "Cidade", "", "text"), column("total", "Total", "", "integer")}
	a.as(a.eva).PatchJSON(accounts+"/"+account.ULID, map[string]any{"options": options}).AssertOK()
	if got := rows(t, a.shelf(account), "SELECT * FROM sales"); got != "Recife/21" {
		t.Error(got)
	}

	// It is said again when it stops another time.
	a.tick(24 * time.Hour)
	body = "Cidade,Total\nRecife,many\n"
	a.tick(24 * time.Hour)
	emails.AssertQueuedTimes[mails.Account](4)
	if got := rows(t, a.shelf(account), "SELECT * FROM sales"); got != "Recife/21" {
		t.Error(got)
	}

	refused(t, a.as(a.bia).PatchJSON(accounts+"/"+account.ULID, map[string]any{"options": options}), http.StatusNotFound, "resource.not_found")
	refused(t, a.as(a.leo).PostJSON(connections, map[string]any{"connector": "file", "fields": map[string]any{"url": server.URL}}), http.StatusForbidden, "auth.forbidden")
}
