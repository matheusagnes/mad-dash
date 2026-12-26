package feature_test

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/base64"
	csvfile "encoding/csv"
	"encoding/json/v2"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"go.laravel.com/db"

	"app/models"
	"app/tenant"
	"app/tests"
)

const letterheads = "/api/v1/letterheads"

// deals has names that a page or a program would read as something else.
const deals = `CREATE TABLE deals (region TEXT, day TEXT, client TEXT, amount INTEGER);
	WITH RECURSIVE n(id) AS (SELECT 0 UNION ALL SELECT id + 1 FROM n WHERE id < 1199)
	INSERT INTO deals SELECT
		CASE id % 4 WHEN 0 THEN 'South' WHEN 1 THEN '<img src=x onerror=alert(1)>' WHEN 2 THEN '#panic("x") $a$ *b*' END,
		date('2026-01-01', '+' || (id % 90) || ' days'), 'Client ' || (id % 37), id * 7919 % 2503 FROM n`

const hostile = `<img src=x onerror=alert(1)>`

func dealer(t *testing.T, variables map[string]string) (c *clerk, stored models.Dataset) {
	t.Helper()
	settings := map[string]string{"MD_SQLITE_ROOT": filepath.Dir(t.TempDir())}
	for name, value := range variables {
		settings[name] = value
	}
	w := tell(t, settings)
	w.exec(deals)
	field := func(name, kind, label string) map[string]any {
		return map[string]any{"name": name, "type": kind, "table": "d", "column": name, "label": label}
	}
	_, stored = modeled(t, w.client, w.ana, w.source, map[string]any{
		"primary": "d", "tables": []any{map[string]any{"alias": "d", "name": "deals"}},
		"fields": []any{field("region", "string", "Region"), field("day", "date", "Day"), field("client", "string", "Client"), field("amount", "number", "Amount")},
		"metrics": []any{
			map[string]any{"name": "revenue", "agg": "sum", "field": "amount"},
			map[string]any{"name": "ticket", "agg": "avg", "field": "amount"},
			map[string]any{"name": "clients", "agg": "countDistinct", "field": "client"},
		},
	})

	return &clerk{told: w, directory: filepath.Join(settings["MD_SQLITE_ROOT"], "files")}, stored
}

// paged is a table of clients under regions and months.
func paged(dataset string, report map[string]any) map[string]any {
	if report["groups"] == nil {
		report["groups"] = []any{map[string]any{"col": "region", "break": true}, map[string]any{"col": "day"}}
	}

	return map[string]any{"name": "Sales by region", "kind": "model", "datasetUlid": dataset, "spec": map[string]any{
		"query": map[string]any{
			"dimensions": []any{map[string]any{"field": "client"}, map[string]any{"field": "day", "bucket": "month"}, map[string]any{"field": "region"}},
			"metrics":    []string{"revenue", "ticket", "clients"},
			"orderBy":    []any{map[string]any{"ref": "revenue", "dir": "desc"}},
		},
		"display": map[string]any{"type": "table", "report": report},
	}}
}

func (c *clerk) file(body map[string]any) string {
	c.t.Helper()
	made := c.ask(c.ana, body)
	if made.Status != models.ExportReady {
		c.t.Fatalf("got %+v (%v)", made, made.Error)
	}

	return c.client.WithToken(c.ana.Token).Get(files + "/" + made.ULID + "/file").AssertOK().Body
}

func (c *clerk) lines(body map[string]any) [][]string {
	c.t.Helper()
	lines, err := csvfile.NewReader(strings.NewReader(strings.TrimPrefix(c.file(body), "\ufeff"))).ReadAll()
	if err != nil {
		c.t.Fatal(err)
	}

	return lines
}

// Every total is the one that the database gives for the rows of its group. The average and the
// different clients of a region are not the sum, nor the average, of the ones of its months.
func TestTheTotalsOfAReportAreTheOnesOfTheDatabase(t *testing.T) {
	c, stored := dealer(t, nil)
	c.card = c.make(paged(stored.ULID, map[string]any{}))
	lines := c.lines(map[string]any{"format": "csv", "locale": "en"})
	if got := strings.Join(lines[0], ","); got != "Client,revenue,ticket,clients" {
		t.Errorf("the columns are %s", got)
	}

	file, err := sql.Open("sqlite", *c.source.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	grouped := func(number string) string { // 12345 as 12,345
		for at := len(number) - 3; at > 0; at -= 3 {
			number = number[:at] + "," + number[at:]
		}

		return number
	}
	direct := func(where string, values ...any) []string {
		t.Helper()
		var revenue, clients int
		var ticket float64
		if err := file.QueryRow("SELECT sum(amount), avg(amount), count(distinct client) FROM deals"+where, values...).Scan(&revenue, &ticket, &clients); err != nil {
			t.Fatal(err)
		}
		// As on the screen: two decimals, or none in a whole number.
		whole, cents, _ := strings.Cut(fmt.Sprintf("%.2f", ticket), ".")
		average := grouped(whole)
		if ticket != math.Trunc(ticket) {
			average += "." + cents
		}

		return []string{grouped(fmt.Sprint(revenue)), average, fmt.Sprint(clients)}
	}
	same := func(line, want []string) {
		t.Helper()
		if !slices.Equal(line[1:], want) {
			t.Errorf("%s: %v in the report, and %v in the database", line[0], line[1:], want)
		}
	}
	months := map[string]string{"Jan 2026": "2026-01", "Feb 2026": "2026-02", "Mar 2026": "2026-03"}
	region, month, rows, totals, last := "", "", 0, 0, 1e18
	var order []string
	for _, line := range lines[1:] {
		name, isGroup := strings.CutPrefix(line[0], "Region: ")
		switch {
		case isGroup:
			region = name
			order = append(order, name)
		case strings.HasPrefix(line[0], "Day: "):
			month, last = strings.TrimPrefix(line[0], "Day: "), 1e18
		case line[0] == "Total":
			totals++
			same(line, direct(""))
		case line[0] == "Total of "+month:
			totals++
			same(line, direct(" WHERE coalesce(region, '(empty)') = ? AND substr(day, 1, 7) = ?", region, months[month]))
		case line[0] == "Total of "+region:
			totals++
			same(line, direct(" WHERE coalesce(region, '(empty)') = ?", region))
		default:
			rows++
			same(line, direct(" WHERE coalesce(region, '(empty)') = ? AND substr(day, 1, 7) = ? AND client = ?", region, months[month], line[0]))
			var revenue float64
			fmt.Sscan(strings.ReplaceAll(line[1], ",", ""), &revenue)
			if revenue > last {
				t.Errorf("%s of %s is out of the order that the author chose", line[0], month)
			}
			last = revenue
		}
	}
	if totals != 4*3+4+1 || rows < 400 {
		t.Errorf("%d totals of %d rows", totals, rows)
	}
	if want := []string{"(empty)", `#panic("x") $a$ *b*`, hostile, "South"}; !slices.Equal(order, want) {
		t.Errorf("the regions are %q", order)
	}

	// Whoever reads it may choose other rows and another order, and the totals are of those rows.
	lines = c.lines(map[string]any{"format": "csv", "locale": "pt-BR", "reading": map[string]any{
		"sort": map[string]any{"column": "region", "dir": "desc"}, "where": []any{map[string]any{"column": "client", "op": "in", "value": []string{"Client 1", "Client 2"}}},
	}})
	if lines[1][0] != "Region: South" || lines[2][0] != "Day: jan 2026" {
		t.Errorf("it begins with %v and %v", lines[1], lines[2])
	}
	if last := lines[len(lines)-1]; last[0] != "Total" || last[3] != "2" {
		t.Errorf("it ends with %v", last)
	}
}

// The rows of a question in steps are of the answer to the step before, and so are its totals.
func TestAReportOfAQuestionInSteps(t *testing.T) {
	c, stored := dealer(t, nil)
	body := paged(stored.ULID, map[string]any{"groups": []any{map[string]any{"col": "region"}}})
	query := body["spec"].(map[string]any)["query"].(map[string]any)
	query["metrics"], query["orderBy"] = []string{"revenue"}, nil
	query["steps"] = []any{map[string]any{
		"dimensions": []string{"client", "region"}, "metrics": []string{"best"},
		"measures": []any{map[string]any{"name": "best", "agg": "max", "field": "revenue"}},
	}}
	c.card = c.make(body)
	file, err := sql.Open("sqlite", *c.source.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	seen, region := 0, ""
	for _, line := range c.lines(map[string]any{"format": "csv", "locale": "en"})[1:] {
		if name, isGroup := strings.CutPrefix(line[0], "Region: "); isGroup {
			region = name
			continue
		}
		where, values := "1 = 1", []any{}
		switch line[0] {
		case "Total":
		case "Total of " + region:
			where, values = "coalesce(region, '(empty)') = ?", []any{region}
		default:
			where, values = "coalesce(region, '(empty)') = ? AND client = ?", []any{region, line[0]}
		}
		var best int
		if err := file.QueryRow("SELECT max(total) FROM (SELECT sum(amount) AS total FROM deals WHERE "+where+" GROUP BY region, client, substr(day, 1, 7))", values...).Scan(&best); err != nil {
			t.Fatal(err)
		}
		if got := strings.ReplaceAll(line[1], ",", ""); got != fmt.Sprint(best) {
			t.Errorf("%s of %s: %s in the report, and %d in the database", line[0], region, got, best)
		}
		seen++
	}
	if seen < 4*37 {
		t.Errorf("%d lines", seen)
	}

	// A step that only chooses rows leaves no question to ask again: what adds up still has a total.
	query["metrics"] = []string{"revenue", "ticket"}
	query["steps"] = []any{map[string]any{"filters": []any{map[string]any{"field": "revenue", "op": ">", "value": 5000}}}}
	c.card = c.make(body)
	page := c.file(map[string]any{"format": "html", "locale": "en"})
	contains(t, page, "The totals that are blank are not the sum of the rows")

	style := map[string]any{"goals": []any{map[string]any{"set": stored.ULID}}}
	body["spec"].(map[string]any)["display"] = map[string]any{"type": "table", "style": style}
	answer := c.client.WithToken(c.ana.Token).PostJSON(widgets, body)
	refused(t, answer, http.StatusUnprocessableEntity, "widget.invalid_spec")
	contains(t, answer.Body, "goal_in_steps")
}

func TestAReportInEveryKindOfFile(t *testing.T) {
	c, stored := dealer(t, map[string]string{"MD_TYPST_PATH": typst(t)})
	c.card = c.make(paged(stored.ULID, map[string]any{
		"paper": "letter", "landscape": true, "size": 9, "accent": "#1d4ed8", "stripes": true,
		"header": map[string]any{"left": "{organization}", "right": hostile}, "footer": map[string]any{"left": "{title}", "right": "{page} / {pages}"},
		"cover": map[string]any{"subtitle": `#include "/etc/passwd"`, "text": hostile},
	}))

	page := c.file(map[string]any{"format": "html", "raw": true, "locale": "pt-BR"})
	if strings.Contains(page, "<img") || strings.Contains(page, "<script") {
		t.Error("what people wrote became a part of the page")
	}
	contains(t, page, `&lt;img src=x onerror=alert(1)&gt;`)
	contains(t, page, `default-src 'none'`)
	contains(t, page, `Region: South`)
	contains(t, page, `<td>Total de South</td>`)
	contains(t, page, `thead th{background:#1d4ed8;color:#ffffff}`)
	if strings.Contains(page, "{page") || strings.Contains(page, "{title}") || strings.Contains(page, "{organization}") {
		t.Error("a word in braces is still there")
	}

	pdf := c.file(map[string]any{"format": "pdf", "locale": "pt-BR"})
	sizes, err := api.PageDims(t.Context(), strings.NewReader(pdf), nil)
	if err != nil {
		t.Fatal(err)
	}
	// A cover, and at least a page for each of the four regions.
	if len(sizes) < 5 || sizes[1].Width != 792 || sizes[1].Height != 612 {
		t.Errorf("the pages are %v", sizes)
	}
	if book := c.file(map[string]any{"format": "xlsx", "locale": "en"}); !strings.HasPrefix(book, "PK") {
		t.Error("it is not a workbook")
	}

	// A machine still gets only rows, with the columns of the groups.
	lines := c.lines(map[string]any{"format": "csv", "raw": true})
	if len(lines[0]) != 6 || slices.ContainsFunc(lines, func(line []string) bool { return strings.HasPrefix(line[0], "Total") }) {
		t.Errorf("the file for a machine begins with %v", lines[:2])
	}
}

func TestWhatAReportMayBe(t *testing.T) {
	c, stored := dealer(t, nil)
	owner := c.client.WithToken(c.ana.Token)
	group := func(names ...string) []any {
		var groups []any
		for _, name := range names {
			groups = append(groups, map[string]any{"col": name})
		}

		return groups
	}
	for name, report := range map[string]map[string]any{
		"a metric":            {"groups": group("revenue")},
		"twice":               {"groups": group("region", "region")},
		"nothing for a row":   {"groups": group("region", "day", "client")},
		"another paper":       {"paper": "a0"},
		"a color with a url":  {"accent": "url(//x)"},
		"a color with a name": {"accent": "red"},
		"letters too small":   {"size": 2},
		"a long header":       {"header": map[string]any{"left": strings.Repeat("a", 201)}},
	} {
		if answer := owner.PostJSON(widgets, paged(stored.ULID, report)); answer.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: got %d", name, answer.Status)
		}
	}
	typed := map[string]any{"name": "Typed", "kind": "sql", "dataSourceUlid": c.source.ULID, "spec": map[string]any{
		"sql": "SELECT region, amount FROM deals", "display": map[string]any{"type": "table", "report": map[string]any{"groups": group("region")}},
	}}
	contains(t, owner.PostJSON(widgets, typed).AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"report_groups"`)
	typed["spec"].(map[string]any)["display"] = map[string]any{"type": "table", "report": map[string]any{"paper": "a3"}}
	owner.PostJSON(widgets, typed).AssertStatus(http.StatusCreated)
	other := paged(stored.ULID, map[string]any{})
	other["spec"].(map[string]any)["display"].(map[string]any)["type"] = "bar"
	contains(t, owner.PostJSON(widgets, other).AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"report_table"`)
}

func TestTheFirstPageOfAReportIsSeenWhileItIsWritten(t *testing.T) {
	c, stored := dealer(t, map[string]string{"MD_TYPST_PATH": typst(t)})
	const first = widgets + "/preview/report"
	body := paged(stored.ULID, map[string]any{"cover": map[string]any{"title": "Our year"}})
	body["locale"] = "pt-BR"
	var got struct {
		Data struct{ Pages []string }
	}
	answer := c.client.WithToken(c.eva.Token).PostJSON(first, body).AssertOK().Body // an editor
	if err := json.Unmarshal([]byte(answer), &got, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	if len(got.Data.Pages) != 2 {
		t.Fatalf("there are %d pages and not the cover and the first one", len(got.Data.Pages))
	}
	for _, page := range got.Data.Pages {
		image, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(page, "data:image/png;base64,"))
		if err != nil {
			t.Fatal(err)
		}
		if size, err := png.DecodeConfig(bytes.NewReader(image)); err != nil || size.Width < 800 || size.Height < size.Width {
			t.Errorf("a page is %+v: %v", size, err)
		}
	}

	leo := tests.Join(t, c.client, "leo@example.com", models.Viewer, &c.ana.Organization)
	refused(t, c.client.WithToken(leo.Token).PostJSON(first, body), http.StatusForbidden, "auth.forbidden")
	bia := tests.Join(t, c.client, "bia@example.com", models.Owner, nil)
	c.client.WithToken(bia.Token).PostJSON(first, body).AssertStatus(http.StatusNotFound)
}

func TestReportsShareALetterhead(t *testing.T) {
	c, stored := dealer(t, map[string]string{"MD_TYPST_PATH": typst(t)})
	picture := func(width int) string {
		var written bytes.Buffer
		if err := png.Encode(&written, image.NewGray(image.Rect(0, 0, width, 20))); err != nil {
			t.Fatal(err)
		}

		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(written.Bytes())
	}
	sent := map[string]any{
		"name": "Board", "logo": picture(40), "header": map[string]any{"left": "{organization} " + hostile}, "footer": map[string]any{"right": "Internal"},
	}
	leo := tests.Join(t, c.client, "leo@example.com", models.Viewer, &c.ana.Organization)
	bia := tests.Join(t, c.client, "bia@example.com", models.Owner, nil)
	editor, viewer, other := c.client.WithToken(c.eva.Token), c.client.WithToken(leo.Token), c.client.WithToken(bia.Token)

	ulid := makes(t, c.client, c.eva, letterheads, sent).Data.ULID
	address := letterheads + "/" + ulid
	refused(t, editor.PostJSON(letterheads, sent), http.StatusUnprocessableEntity, "validation.failed")
	for name, logo := range map[string]string{
		"no drawing": "data:image/svg+xml;base64,PHN2Zy8+",
		"an address": "https://example.com/logo.png",
		"a page":     "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte(hostile)),
		"half":       picture(40)[:80],
		"too wide":   picture(6001),
	} {
		if answer := editor.PatchJSON(address, map[string]any{"logo": logo}); answer.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: got %d", name, answer.Status)
		}
	}
	refused(t, editor.PatchJSON(address, map[string]any{"header": map[string]any{"top": "x"}}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, viewer.Get(letterheads), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.PostJSON(letterheads, sent), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.PatchJSON(address, sent), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.Delete(address), http.StatusForbidden, "auth.forbidden")
	contains(t, other.Get(letterheads).AssertOK().Body, `"data":[]`)
	refused(t, other.PatchJSON(address, sent), http.StatusNotFound, "resource.not_found")
	refused(t, other.Delete(address), http.StatusNotFound, "resource.not_found")

	html := map[string]any{"format": "html", "locale": "en"}
	c.card = c.make(paged(stored.ULID, map[string]any{"letterhead": ulid, "footer": map[string]any{"left": "Its own"}}))
	page := c.file(html)
	contains(t, page, `<img class="logo" alt="" src="data:image/png;base64,`)
	contains(t, page, "&lt;img src=x onerror=alert(1)&gt;</span>")
	contains(t, page, "Its own")
	if strings.Contains(page, "Internal") || strings.Contains(page, "<img src=x") {
		t.Error("the footer is the one of the letterhead, or a text became a part of the page")
	}
	if pdf := c.file(map[string]any{"format": "pdf", "locale": "en"}); !strings.HasPrefix(pdf, "%PDF") {
		t.Errorf("got %.20q", pdf)
	}

	// Another organization may write the ULID, and gets nothing of it.
	stolen := tenant.WithOrganization(c.client.Context(), &bia.Organization)
	if _, err := tenant.Query[models.Letterhead](stolen).WhereEq("ulid", ulid).First(stolen); !db.IsNotFound(err) {
		t.Errorf("got %v", err)
	}

	// A drawing is cleaned, and the logo of the organization is there when the letterhead has none.
	drawn := base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20" onload="alert(1)"><script>alert(1)</script><rect width="40" height="20" fill="#0f766e"/></svg>`))
	shown := editor.PatchJSON(address, map[string]any{"logo": "data:image/svg+xml;base64," + drawn, "header": nil}).AssertOK().Body
	contains(t, shown, `"logo":"data:image/svg+xml;base64,`)
	if strings.Contains(shown, drawn) {
		t.Error("the drawing was kept with its script")
	}
	if pdf := c.file(map[string]any{"format": "pdf", "locale": "en"}); !strings.HasPrefix(pdf, "%PDF") {
		t.Errorf("got %.20q", pdf)
	}
	contains(t, editor.PatchJSON(address, map[string]any{"logo": nil}).AssertOK().Body, `"logo":null`)
	if strings.Contains(c.file(html), "<img") {
		t.Error("the logo is still there")
	}
	owner := c.client.WithToken(c.ana.Token)
	logo := ulidOf(t, owner.Upload(current+"/brand/files", url.Values{"kind": {"picture"}}, asFile("a.png", photo(t, 9))).AssertStatus(http.StatusCreated).Body)
	owner.PutJSON(current+"/brand", map[string]any{"logo": logo}).AssertOK()
	contains(t, c.file(html), `<img class="logo" alt="" src="data:image/png;base64,`)
	editor.Delete(address).AssertNoContent()
	contains(t, editor.Get("/api/v1/trash?type=letterhead").AssertOK().Body, `"key":"letterhead.reports"`)
	contains(t, c.file(html), "Its own")
}

func TestAClosedReportStaysAsItWas(t *testing.T) {
	c, stored := dealer(t, nil)
	c.card = c.make(paged(stored.ULID, map[string]any{}))
	leo := tests.Join(t, c.client, "leo@example.com", models.Viewer, &c.ana.Organization)
	bia := tests.Join(t, c.client, "bia@example.com", models.Owner, nil)
	editor, viewer, other := c.client.WithToken(c.eva.Token), c.client.WithToken(leo.Token), c.client.WithToken(bia.Token)
	shelf := widgets + "/" + c.card + "/closed-reports"
	name := map[string]any{"name": "March " + hostile}

	made := c.ask(c.eva, map[string]any{"format": "html", "locale": "en"})
	address := files + "/" + made.ULID + "/close"
	before := editor.Get(files + "/" + made.ULID + "/file").AssertOK().Body
	refused(t, editor.PostJSON(address, nil), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, c.client.WithToken(c.ana.Token).PostJSON(address, name), http.StatusNotFound, "resource.not_found") // not hers
	refused(t, other.PostJSON(address, name), http.StatusNotFound, "resource.not_found")
	theirs := c.ask(leo, map[string]any{"format": "csv"})
	refused(t, viewer.PostJSON(files+"/"+theirs.ULID+"/close", name), http.StatusForbidden, "auth.forbidden")

	closed := shelf + "/" + ulidOf(t, editor.PostJSON(address, name).AssertStatus(http.StatusCreated).Body)
	editor.PostJSON(address, name).AssertStatus(http.StatusNotFound)
	editor.Get(files + "/" + made.ULID).AssertStatus(http.StatusNotFound)

	// Neither the data, the report nor the time changes it.
	c.exec("UPDATE deals SET amount = amount + 1000000")
	edited := paged(stored.ULID, map[string]any{"cover": map[string]any{"title": "Another"}})
	editor.PatchJSON(widgets+"/"+c.card, map[string]any{"name": "Another", "spec": edited["spec"]}).AssertOK()
	c.client.Travel(48 * time.Hour)
	c.client.Command("mad-dash:prune-exports").AssertSuccessful()
	if got := viewer.Get(closed + "/file").AssertOK(); got.Body != before || !strings.HasPrefix(got.Header.Get("Content-Disposition"), "attachment") {
		t.Errorf("%d bytes, and they were %d", len(got.Body), len(before))
	}
	if c.file(map[string]any{"format": "html", "locale": "en"}) == before {
		t.Error("nothing changed, so this shows nothing")
	}
	contains(t, viewer.Get(shelf).AssertOK().Body, `"mayClose":false`)
	contains(t, editor.Get(shelf).AssertOK().Body, `"mayClose":true`)
	contains(t, viewer.Get(shelf).Body, `"closedBy":{"ulid":"`+c.eva.User.ULID+`"`)
	if got := lines(t, c.client, c.ana, "action=downloaded"); len(got) == 0 || got[0].Details["closed"] != true && got[1].Details["closed"] != true {
		t.Errorf("the trail has %+v", got)
	}

	for _, address := range []string{shelf, closed + "/file"} {
		other.Get(address).AssertStatus(http.StatusNotFound)
		c.client.WithToken("").Get(address).AssertStatus(http.StatusUnauthorized)
	}
	refused(t, viewer.Delete(closed), http.StatusForbidden, "auth.forbidden")
	other.Delete(closed).AssertStatus(http.StatusNotFound)
	viewer.Get(widgets + "/" + c.make(paged(stored.ULID, map[string]any{})) + "/closed-reports" + strings.TrimPrefix(closed, shelf) + "/file").AssertStatus(http.StatusNotFound)

	inAGroup(t, c.told, false, leo)
	refused(t, viewer.Get(closed+"/file"), http.StatusForbidden, "download.forbidden")

	// The trash does not empty itself of what somebody meant to keep.
	editor.Delete(widgets + "/" + c.card).AssertNoContent()
	contains(t, c.client.WithToken(c.ana.Token).Get("/api/v1/trash").AssertOK().Body, `"key":"widget.closedReports","count":1`)
	refused(t, c.client.WithToken(c.ana.Token).Delete("/api/v1/trash/widget/"+c.card), http.StatusConflict, "trash.purge_blocked")
	c.client.WithToken(c.ana.Token).PostJSON("/api/v1/trash/widget/"+c.card+"/restore", nil).AssertOK()

	editor.Delete(closed).AssertNoContent()
	viewer.Get(closed + "/file").AssertStatus(http.StatusNotFound)
	if slices.Contains(c.left(), made.ULID) {
		t.Error("its file stayed on the disk")
	}
}

func TestAClosedReportIsForWhoReadsTheSameRows(t *testing.T) {
	c, stored := dealer(t, nil)
	c.card = c.make(paged(stored.ULID, map[string]any{}))
	leo := tests.Join(t, c.client, "leo@example.com", models.Viewer, &c.ana.Organization)
	bob := tests.Join(t, c.client, "bob@example.com", models.Viewer, &c.ana.Organization)
	rules := policy{t, c.client.WithToken(c.ana.Token), "/api/v1/datasources/" + c.source.ULID + "/row-policy"}
	rules.save([]map[string]any{{
		"name": "deals", "mode": "filter", "column": "region",
		"grants": []map[string]any{to("user", c.eva.User.ULID, "South"), to("user", bob.User.ULID, "South"), to("user", leo.User.ULID, hostile)},
		"hidden": []map[string]any{},
	}})
	c.client.WithToken(c.ana.Token).PutJSON(rules.url+"/protection", map[string]any{"mode": "rules", "baseline": rules.baseline(), "open": []any{}}).AssertOK()

	shelf := widgets + "/" + c.card + "/closed-reports"
	keep := func(as tests.Person, name string) string {
		t.Helper()
		made := c.ask(as, map[string]any{"format": "html", "locale": "en"})

		return shelf + "/" + ulidOf(t, c.client.WithToken(as.Token).PostJSON(files+"/"+made.ULID+"/close", map[string]any{"name": name}).AssertStatus(http.StatusCreated).Body) + "/file"
	}
	south, whole := keep(c.eva, "Only the south"), keep(c.ana, "Everything")
	for _, one := range []struct {
		person       tests.Person
		south, whole bool
	}{{c.ana, true, true}, {c.eva, true, false}, {bob, true, false}, {leo, false, false}} {
		as := c.client.WithToken(one.person.Token)
		listed := as.Get(shelf).AssertOK().Body
		for _, report := range []struct {
			name, address string
			reads         bool
		}{{"Only the south", south, one.south}, {"Everything", whole, one.whole}} {
			status := as.Get(report.address).Status
			if strings.Contains(listed, report.name) != report.reads || (status == http.StatusOK) != report.reads || !report.reads && status != http.StatusNotFound {
				t.Errorf("%s and %q: %d, %s", one.person.User.Name, report.name, status, listed)
			}
		}
	}

	// What somebody may read is what they may now.
	if _, err := db.Table("data_source_row_grants").WhereEq("user_id", bob.User.ID).Delete(c.client.Context()); err != nil {
		t.Fatal(err)
	}
	c.client.WithToken(bob.Token).Get(south).AssertStatus(http.StatusNotFound)
	c.client.WithToken(c.ana.Token).PutJSON("/api/v1/datasources/"+c.source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	c.client.WithToken(c.eva.Token).Get(south).AssertStatus(http.StatusNotFound)
	c.client.WithToken(c.ana.Token).Get(south).AssertOK()
}

func TestClosedReportsHaveSoMuchRoom(t *testing.T) {
	c, stored := dealer(t, map[string]string{"MD_CLOSED_REPORTS_MAX_MB": "0"})
	c.card = c.make(paged(stored.ULID, map[string]any{}))
	made := c.ask(c.eva, map[string]any{"format": "csv"})
	editor := c.client.WithToken(c.eva.Token)
	refused(t, editor.PostJSON(files+"/"+made.ULID+"/close", map[string]any{"name": "March"}), http.StatusUnprocessableEntity, "report.closed_full")
	editor.Get(files + "/" + made.ULID + "/file").AssertOK() // it is still there
}

// Whoever opens the file later does not know what was on the screen of who made it.
func TestAFileOfSomeRowsSaysWhichOnes(t *testing.T) {
	c, stored := dealer(t, nil)
	c.card = c.make(paged(stored.ULID, map[string]any{}))
	owner := c.client.WithToken(c.ana.Token)
	board := arranged(t, c.client, c.ana, "Sales", c.card)
	layout := showing(c.card)
	layout["items"].([]any)[0].(map[string]any)["bindings"] = map[string]any{
		"place": map[string]string{"target": "field", "field": "region", "op": "="}, "other": map[string]string{"target": "ignore"},
	}
	owner.PatchJSON(board, map[string]any{"layout": layout, "filters": []any{
		map[string]any{"key": "place", "label": "Place", "type": "text"},
		map[string]any{"key": "other", "label": "Of another card", "type": "text"},
	}}).AssertOK()
	asking := func(format string) map[string]any {
		return map[string]any{
			"format": format, "locale": "en", "dash": strings.TrimPrefix(board, dashboards+"/"), "mode": "draft",
			"filters": map[string]string{"place": hostile, "other": "x"},
			"reading": map[string]any{"where": []any{map[string]any{"column": "client", "op": "contains", "value": "Client 1"}}},
		}
	}

	page := c.file(asking("html"))
	contains(t, page, `<p class="note">Filters: Place: &lt;img src=x onerror=alert(1)&gt; · Client: contains Client 1</p>`)
	lacks(t, page, "Of another card")
	lacks(t, c.file(map[string]any{"format": "html", "locale": "en"}), "Filters:")
	written := c.file(asking("xlsx"))
	book, err := zip.NewReader(strings.NewReader(written), int64(len(written)))
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := fs.ReadFile(book, "xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, string(sheet), `<c r="A1" t="inlineStr"><is><t xml:space="preserve">Filters: Place: `)

	// A CSV has only the table, and the list of what was closed says it.
	if lines := c.lines(asking("csv")); lines[0][0] != "Client" {
		t.Errorf("the file begins with %v", lines[0])
	}
	made := c.ask(c.ana, asking("csv"))
	owner.PostJSON(files+"/"+made.ULID+"/close", map[string]any{"name": "Closing of March"}).AssertStatus(http.StatusCreated)
	contains(t, owner.Get(widgets+"/"+c.card+"/closed-reports").AssertOK().Body, `"Client: contains Client 1"`)
}

func TestATotalThatNobodyCanWorkOutSaysWhy(t *testing.T) {
	c, stored := dealer(t, nil)
	body := paged(stored.ULID, map[string]any{})
	body["spec"].(map[string]any)["query"].(map[string]any)["limit"] = 20
	c.card = c.make(body)
	const why = "The totals that are blank are not the sum of the rows"
	if page := c.file(map[string]any{"format": "html", "locale": "en"}); strings.Count(page, why) != 1 {
		t.Errorf("it is said %d times", strings.Count(page, why))
	}
	c.card = c.make(paged(stored.ULID, map[string]any{}))
	lacks(t, c.file(map[string]any{"format": "html", "locale": "en"}), why)
}
