package feature_test

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/webtest"

	"app/engine/document"
	"app/models"
	"app/tests"
)

// wordOf is a template with one paragraph for each text.
func wordOf(t *testing.T, texts ...string) []byte {
	t.Helper()
	first, err := document.Starter(nil, "en")
	if err != nil {
		t.Fatal(err)
	}
	var body strings.Builder
	for _, text := range texts {
		body.WriteString(`<w:p><w:r><w:t>` + text + `</w:t></w:r></w:p>`)
	}
	archive, err := zip.NewReader(bytes.NewReader(first), int64(len(first)))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	made := zip.NewWriter(&b)
	for _, file := range archive.File {
		to, _ := made.Create(file.Name)
		if file.Name == "word/document.xml" {
			io.WriteString(to, `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`+body.String()+`</w:body></w:document>`)

			continue
		}
		from, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(to, from)
	}
	made.Close()

	return b.Bytes()
}

func bodyOfWord(t *testing.T, content string) string {
	t.Helper()
	archive, err := zip.NewReader(strings.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	file, err := archive.Open("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}

	return string(body)
}

func containsAll(t *testing.T, body string, wanted ...string) {
	t.Helper()
	for _, want := range wanted {
		contains(t, body, want)
	}
}

// refusedFor is for what the person can correct.
func refusedFor(t *testing.T, response *webtest.Response, wanted ...string) {
	t.Helper()
	refused(t, response, http.StatusUnprocessableEntity, "validation.failed")
	containsAll(t, response.Body, wanted...)
}

func (c *clerk) shelf() string { return widgets + "/" + c.card + "/documents" }

func (c *clerk) template(name string, content []byte) string {
	c.t.Helper()

	return ulidOf(c.t, c.client.WithToken(c.eva.Token).Upload(c.shelf(), url.Values{"name": {name}}, asFile("a.docx", content)).AssertStatus(http.StatusCreated).Body)
}

func TestADocumentIsMadeOfATable(t *testing.T) {
	c := clerkWith(t, "sql", nil)
	c.exec("DELETE FROM tickets WHERE id > 40")
	c.exec("UPDATE tickets SET state = '" + hostile + "' WHERE id = 1")
	ulid := c.template("Proposal", wordOf(t, "{{each: state}}{{state}}: {{count}}{{end}}", "{{sum: revenue}} {{title}}"))
	leo := tests.Join(t, c.client, "leo@example.com", models.Viewer, &c.ana.Organization)

	made := c.ask(leo, map[string]any{"format": "docx", "document": ulid, "locale": "en"})
	if made.Status != models.ExportReady || made.Name != "Proposal" || made.Rows != 40 {
		t.Fatalf("%+v", made)
	}
	file := c.client.WithToken(leo.Token).Get(files + "/" + made.ULID + "/file").AssertOK()
	if got := file.Header.Get("Content-Disposition"); !strings.Contains(got, "Proposal.docx") {
		t.Error(got)
	}
	body := bodyOfWord(t, file.Body)
	if strings.Contains(body, "<img") || !strings.Contains(body, "&lt;img") || !strings.Contains(body, "Typed") {
		t.Error(body)
	}
	// The conditions of the reader say which rows there are.
	one := c.ask(leo, map[string]any{"format": "docx", "document": ulid, "reading": map[string]any{
		"where": []any{map[string]any{"column": "id", "op": "=", "value": 2}},
	}})
	if one.Rows != 1 {
		t.Errorf("%+v", one)
	}
	none := c.ask(leo, map[string]any{"format": "docx", "document": ulid, "reading": map[string]any{
		"where": []any{map[string]any{"column": "id", "op": "=", "value": 99}},
	}})
	if none.Status != models.ExportFailed || none.Error == nil || *none.Error != "export.empty" {
		t.Errorf("%+v", none)
	}
}

func TestADocumentNeedsAllOfItsRows(t *testing.T) {
	c := clerkWith(t, "sql", nil)
	c.exec("INSERT INTO tickets (id, state, total) WITH RECURSIVE n(i) AS (SELECT 10001 UNION ALL SELECT i + 1 FROM n WHERE i < 18000) SELECT i, 'SP', 1 FROM n")
	made := c.ask(c.ana, map[string]any{"format": "docx", "document": c.template("All", wordOf(t, "{{sum: revenue}}"))})
	if made.Status != models.ExportFailed || made.Error == nil || *made.Error != "export.too_large" {
		t.Errorf("%+v", made)
	}
}

func TestTheTemplatesOfATableAreOfWhoEditsIt(t *testing.T) {
	c := clerkWith(t, "sql", nil)
	leo := tests.Join(t, c.client, "leo@example.com", models.Viewer, &c.ana.Organization)
	bia := tests.Join(t, c.client, "bia@example.com", models.Owner, nil)
	editor, viewer, other := c.client.WithToken(c.eva.Token), c.client.WithToken(leo.Token), c.client.WithToken(bia.Token)
	word := wordOf(t, "{{state}}")
	ulid := c.template("Letter", word)
	address := c.shelf() + "/" + ulid

	containsAll(t, viewer.Get(c.shelf()).AssertOK().Body, `"name":"Letter"`, `"mayEdit":false`, `"asPdf":false`)
	contains(t, editor.Get(c.shelf()).AssertOK().Body, `"mayEdit":true`)
	contains(t, editor.Get(c.shelf()+"/fields").AssertOK().Body, `["id","state","revenue"]`)
	name := url.Values{"name": {"Mine"}}
	refused(t, viewer.Upload(c.shelf(), name, asFile("a.docx", word)), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.PatchJSON(address, map[string]any{"name": "Mine"}), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.Get(address+"/file"), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.Get(c.shelf()+"/starter"), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.Get(c.shelf()+"/fields"), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.Delete(address), http.StatusForbidden, "auth.forbidden")
	other.Get(c.shelf()).AssertStatus(http.StatusNotFound)
	other.Get(address + "/file").AssertStatus(http.StatusNotFound)
	other.Get(c.shelf() + "/starter").AssertStatus(http.StatusNotFound)
	other.Get(c.shelf() + "/fields").AssertStatus(http.StatusNotFound)
	other.Upload(c.shelf(), name, asFile("a.docx", word)).AssertStatus(http.StatusNotFound)
	other.PatchJSON(address, map[string]any{"name": "Mine"}).AssertStatus(http.StatusNotFound)
	other.Delete(address).AssertStatus(http.StatusNotFound)

	// The template of one table is not of another, even in the same organization.
	first := c.card
	c.card = c.make(ticketTables(c.source.ULID, "")["sql"])
	editor.Get(c.shelf() + "/" + ulid + "/file").AssertStatus(http.StatusNotFound)
	editor.PostJSON(widgets+"/"+c.card+"/exports", map[string]any{"format": "docx", "document": ulid}).AssertStatus(http.StatusNotFound)
	c.card = first

	if got := editor.Get(address + "/file").AssertOK(); got.Body != string(word) || !strings.HasPrefix(got.Header.Get("Content-Disposition"), "attachment") {
		t.Errorf("%d bytes", len(got.Body))
	}
	refused(t, editor.Upload(c.shelf(), url.Values{"name": {"Letter"}}, asFile("a.docx", word)), http.StatusUnprocessableEntity, "validation.failed")
	contains(t, editor.PatchJSON(address, map[string]any{"name": "Note"}).AssertOK().Body, `"name":"Note"`)
	editor.Delete(address).AssertNoContent()
	contains(t, editor.Get(c.shelf()).AssertOK().Body, `"documents":[]`)
}

func TestWhatATemplateIsRefusedFor(t *testing.T) {
	c := clerkWith(t, "sql", nil)
	editor := c.client.WithToken(c.eva.Token)
	name := url.Values{"name": {"Letter"}}
	send := func(file string, content []byte) *webtest.Response {
		return editor.Upload(c.shelf(), name, asFile(file, content))
	}
	refusedFor(t, send("a.docx", wordOf(t, "{{state}} {{salary}}")), `"reason":"unknown_places"`, `"places":["salary"]`)
	refusedFor(t, send("a.docx", []byte("PK")), `"reason":"not_word"`)
	refusedFor(t, send("a.docm", wordOf(t, "x")), `"mimes"`)
	refusedFor(t, editor.PostJSON(c.shelf(), map[string]any{"name": "x"}), `"file"`)
	refusedFor(t, editor.PostJSON(widgets+"/"+c.card+"/exports", map[string]any{"format": "docx"}), `"document"`)

	ulid := c.template("Letter", wordOf(t, "{{state}}"))
	exports := widgets + "/" + c.card + "/exports"
	refusedFor(t, editor.PostJSON(exports, map[string]any{"format": "csv", "document": ulid}), `"format"`)
	refused(t, editor.PostJSON(exports, map[string]any{"format": "pdf", "document": ulid}), http.StatusUnprocessableEntity, "export.no_converter")
	// A column may leave the table afterwards.
	edited := ticketTables(c.source.ULID, "")["sql"]
	edited["spec"].(map[string]any)["sql"] = "SELECT id FROM tickets"
	edited["spec"].(map[string]any)["display"] = map[string]any{"type": "table"}
	editor.PatchJSON(widgets+"/"+c.card, map[string]any{"spec": edited["spec"]}).AssertOK()
	if made := c.ask(c.eva, map[string]any{"format": "docx", "document": ulid}); made.Status != models.ExportFailed || made.Error == nil || *made.Error != "export.template" {
		t.Errorf("%+v", made)
	}
}

func TestAStarterHasEveryColumn(t *testing.T) {
	c := clerkWith(t, "sql", nil)
	c.exec("DELETE FROM tickets WHERE id > 10")
	content := c.client.WithToken(c.eva.Token).Get(c.shelf() + "/starter?locale=pt-BR").AssertOK().Body
	containsAll(t, bodyOfWord(t, content), "{{cada}}{{id}}", "{{state}}", "{{revenue}}{{fim}}", "{{organização}}")
	// It can be sent back as it is.
	if made := c.ask(c.eva, map[string]any{"format": "docx", "document": c.template("As it is", []byte(content))}); made.Status != models.ExportReady {
		t.Errorf("%+v", made)
	}
}

func TestADocumentInPDF(t *testing.T) {
	var sent string
	status := http.StatusOK
	converter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file, header, err := r.FormFile("files")
		if err != nil || r.URL.Path != "/forms/libreoffice/convert" || header.Filename != "document.docx" {
			t.Errorf("%s %+v, %v", r.URL, header, err)

			return
		}
		content, _ := io.ReadAll(file)
		sent = string(content)
		w.Header().Set("Content-Type", "application/pdf")
		w.WriteHeader(status)
		io.WriteString(w, "%PDF-1.7 made")
	}))
	defer converter.Close()
	c := clerkWith(t, "sql", map[string]string{"MD_CONVERTER_URL": converter.URL + "/"})
	c.exec("DELETE FROM tickets WHERE id > 3")
	contains(t, c.client.WithToken(c.eva.Token).Get(c.shelf()).AssertOK().Body, `"asPdf":true`)
	asked := map[string]any{"format": "pdf", "document": c.template("Proposal", wordOf(t, "{{count}} of {{organization}}"))}
	made := c.ask(c.eva, asked)
	if got := c.client.WithToken(c.eva.Token).Get(files + "/" + made.ULID + "/file").AssertOK(); got.Body != "%PDF-1.7 made" {
		t.Error(got.Body)
	}
	contains(t, bodyOfWord(t, sent), "3 of ")

	status = http.StatusInternalServerError
	if made := c.ask(c.eva, asked); made.Status != models.ExportFailed || made.Error == nil || *made.Error != "export.converter_failed" {
		t.Errorf("%+v", made)
	}
}

func TestLabelsOfATable(t *testing.T) {
	c := clerkWith(t, "sql", map[string]string{"MD_TYPST_PATH": typst(t)})
	c.exec("DELETE FROM tickets WHERE id > 30")
	editor := c.client.WithToken(c.eva.Token)
	labels := map[string]any{"paper": "a4", "columns": 3, "rows": 8, "width": 63.5, "height": 33.9, "top": 12.9, "left": 7.2, "gapX": 2.5, "gapY": 0, "size": 9,
		"center": false, "border": true, "lines": []string{"{{state}} " + hostile, "{{revenue}}"}, "code": "qr", "of": "id"}
	stored := editor.PostJSON(c.shelf(), map[string]any{"name": "Shelf", "labels": labels}).AssertStatus(http.StatusCreated).Body
	containsAll(t, stored, `"columns":3`, `"code":"qr"`)
	ulid := ulidOf(t, stored)
	// The labels name columns, which whoever only reads may not see.
	leo := tests.Join(t, c.client, "leo@example.com", models.Viewer, &c.ana.Organization)
	read := c.client.WithToken(leo.Token).Get(c.shelf()).AssertOK().Body
	containsAll(t, read, `"kind":"labels"`)
	if strings.Contains(read, "revenue") || strings.Contains(read, `"lines"`) {
		t.Error(read)
	}

	labels["of"] = "salary"
	refusedFor(t, editor.PatchJSON(c.shelf()+"/"+ulid, map[string]any{"labels": labels}), `"places":["salary"]`)
	labels["of"], labels["columns"] = "id", 9
	refusedFor(t, editor.PatchJSON(c.shelf()+"/"+ulid, map[string]any{"labels": labels}), `"reason":"does_not_fit"`)
	refused(t, editor.PostJSON(widgets+"/"+c.card+"/exports", map[string]any{"format": "docx", "document": ulid}), http.StatusUnprocessableEntity, "validation.failed")

	made := c.ask(c.eva, map[string]any{"format": "pdf", "document": ulid})
	if made.Status != models.ExportReady {
		t.Fatalf("%+v", made)
	}
	if got := editor.Get(files + "/" + made.ULID + "/file").AssertOK().Body; !strings.HasPrefix(got, "%PDF-") {
		t.Errorf("%.20q", got)
	}
}
