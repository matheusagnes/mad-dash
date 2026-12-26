package document_test

import (
	"archive/zip"
	"bytes"
	"encoding/json/v2"
	"encoding/xml"
	"errors"
	"image/png"
	"io"
	"regexp"
	"strings"
	"testing"

	"app/engine/document"
	"app/engine/failure"
	"app/engine/locale"
	"app/engine/model"
	"app/engine/sheet"
)

const (
	relation = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	types    = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/></Types>`
	links    = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
)

// template is a small document. The parts after the body are added to it, or change one that it has.
func template(t testing.TB, body string, more ...string) []byte {
	t.Helper()
	parts := []string{
		"[Content_Types].xml", types,
		"_rels/.rels", links + `<Relationship Id="rId1" Type="` + relation + `officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml", `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` + body + `</w:body></w:document>`,
	}
	for i := 0; i < len(more); i += 2 {
		isNew := true
		for j := 0; j < len(parts); j += 2 {
			if parts[j] == more[i] {
				parts[j+1], isNew = more[i+1], false
			}
		}
		if isNew {
			parts = append(parts, more[i], more[i+1])
		}
	}
	var b bytes.Buffer
	archive := zip.NewWriter(&b)
	for i := 0; i < len(parts); i += 2 {
		file, err := archive.Create(parts[i])
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(file, parts[i+1])
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}

	return b.Bytes()
}

// p is a paragraph with a word for each text.
func p(texts ...string) string {
	var b strings.Builder
	b.WriteString(`<w:p>`)
	for _, text := range texts {
		b.WriteString(`<w:r><w:rPr><w:b/></w:rPr><w:t>` + text + `</w:t></w:r>`)
	}

	return b.String() + `</w:p>`
}

func tr(cells ...string) string {
	var b strings.Builder
	b.WriteString(`<w:tr>`)
	for _, cell := range cells {
		b.WriteString(`<w:tc>` + cell + `</w:tc>`)
	}

	return b.String() + `</w:tr>`
}

func orders() document.Table {
	money := &model.Format{Kind: "currency", Currency: "BRL"}
	row := func(order, customer, product string, amount any, total float64) []sheet.Cell {
		return []sheet.Cell{{Value: order}, {Value: customer}, {Value: product}, {Value: amount}, {Value: total, Format: money}}
	}
	reader := locale.Of("pt-BR")

	return document.Table{
		Columns: []string{"Pedido", "Cliente", "Produto", "Qtd", "Total"},
		Rows: [][]sheet.Cell{
			row("A1", "Ana & Cia", "Café", int64(2), 49.8), row("B2", "Beto", "Chá", int64(1), 1000), row("A1", "Ana & Cia", "Açúcar", nil, 5.25),
		},
		Reader: &reader, Title: "Pedidos", Organization: "Loja", Date: "26/12/2026",
	}
}

func partsOf(t *testing.T, content []byte) map[string]string {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]string{}
	for _, file := range archive.File {
		opened, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		some, err := io.ReadAll(opened)
		if err != nil {
			t.Fatal(err)
		}
		parts[file.Name] = string(some)
		if strings.HasSuffix(file.Name, ".xml") || strings.HasSuffix(file.Name, ".rels") {
			decoder := xml.NewDecoder(bytes.NewReader(some))
			for {
				if _, err := decoder.Token(); err == io.EOF {
					break
				} else if err != nil {
					t.Fatalf("%s: %v\n%s", file.Name, err, some)
				}
			}
		}
	}

	return parts
}

func fill(t *testing.T, content []byte, table document.Table) map[string]string {
	t.Helper()
	word, err := document.OpenWord(content)
	if err != nil {
		t.Fatal(reason(err))
	}
	var b bytes.Buffer
	if err := word.Write(&b, table, 1<<20); err != nil {
		t.Fatal(reason(err))
	}

	return partsOf(t, b.Bytes())
}

func reason(err error) string {
	refused, ok := errors.AsType[*failure.Error](err)
	if !ok {
		if err == nil {
			return "nothing"
		}

		return err.Error()
	}
	details, _ := json.Marshal(refused.Details)

	return string(details)
}

var tag = regexp.MustCompile(`<[^>]*>`)

// shown is what somebody reads: a line for each paragraph.
func shown(body string) string {
	body = strings.NewReplacer(`</w:p>`, "\n", `<w:p/>`, "-\n", `<w:br/>`, "/", `</w:tr>`, "|\n").Replace(body)
	body = tag.ReplaceAllString(body, "")

	return strings.TrimSpace(strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "\u00a0", " ").Replace(body))
}

func TestADocumentIsFilled(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"values":                {p("Cliente: {{Cliente}} ({{ pedido }})"), "Cliente: Ana & Cia (A1)"},
		"a place in many words": {p("De {", "{Cli", "ente}", "} em {{da", "ta}}."), "De Ana & Cia em 26/12/2026."},
		"totals":                {p("{{soma: Total}} em {{quantidade}}, {{média: Qtd}}"), "R$ 1.055,05 em 3, 1,50"},
		"in English":            {p("{{sum: Total}} {{count}} {{title}} {{organization}}"), "R$ 1.055,05 3 Pedidos Loja"},
		"rows of a table": {
			`<w:tbl>` + tr(p("Produto"), p("Qtd")) + tr(p("{{cada}}{{Produto}}"), p("{{Qtd}}{{fim}}")) + tr(p("Fim"), p("{{soma: Qtd}}")) + `</w:tbl>`,
			"Produto\nQtd\n|\nCafé\n2\n|\nChá\n1\n|\nAçúcar\n\n|\nFim\n3\n|"},
		"a master and its details": {
			p("{{cada: Pedido}}") + p("{{número}}. {{Cliente}}") + p("{{cada}}{{número}}) {{Produto}}{{fim}}") + p("{{soma: Total}}") + p("{{fim}}") + p("Obrigado"),
			"1. Ana & Cia\n1) Café\n2) Açúcar\nR$ 55,05\n2. Beto\n1) Chá\nR$ 1.000,00\nObrigado"},
		"the marks have rows of their own": {
			`<w:tbl>` + tr(p("{{cada}}"), p("")) + tr(p("{{Produto}}"), p("x")) + tr(p("{{fim}}"), p("")) + `</w:tbl>`,
			"Café\nx\n|\nChá\nx\n|\nAçúcar\nx\n|"},
		"in a sentence": {p("Itens: {{cada: Pedido}}{{Pedido}} ({{cada}}{{Produto}} {{fim}}) {{fim}}."), "Itens: A1 (Café Açúcar ) B2 (Chá ) ."},
		"two tables stay two": {
			p("{{cada: Pedido}}") + `<w:tbl>` + tr(p("{{Pedido}}")) + `</w:tbl>` + p("{{fim}}"), "A1\n|\n-\nB2\n|"},
		"a cell keeps a paragraph": {`<w:tbl>` + tr(p("{{cada}}")+p("{{fim}}"), p("x")) + `</w:tbl>`, "-\nx\n|"},
	} {
		if got := shown(fill(t, template(t, c.body), orders())["word/document.xml"]); got != c.want {
			t.Errorf("%s:\n%q\n%q", name, got, c.want)
		}
	}
}

func TestEachOneMayBeginAPage(t *testing.T) {
	body := fill(t, template(t, p("{{página: Pedido}}")+p("{{Pedido}}")+p("{{fim}}")), orders())["word/document.xml"]
	if strings.Count(body, `w:type="page"`) != 1 {
		t.Error(body)
	}
}

// What the rows have is text, whatever it looks like.
func TestAValueIsOnlyText(t *testing.T) {
	table := orders()
	table.Rows[0][1].Value = "</w:t><w:altChunk r:id=\"x\"/>{{soma: Total}}\n2nd]]>\x00"
	body := fill(t, template(t, p("{{Cliente}}")), table)["word/document.xml"]
	if strings.Contains(body, "<w:altChunk") || !strings.Contains(body, "{{soma: Total}}</w:t><w:br/>") {
		t.Error(body)
	}
	if body := fill(t, template(t, p("{{cada}}{{Cliente}} {{fim}}x")), table)["word/document.xml"]; strings.Contains(body, "<w:altChunk") {
		t.Error(body)
	}
}

func TestTheHeaderAndTheTextBoxesAreFilled(t *testing.T) {
	inBox := `<w:p><w:r><w:pict><v:shape xmlns:v="urn:v"><v:textbox><w:txbxContent>` + p("{{cada: Pedido}}{{Pedido}}{{fim}}") + `</w:txbxContent></v:textbox></v:shape></w:pict></w:r><w:r><w:t>{{Cliente}}</w:t></w:r></w:p>`
	parts := fill(t, template(t, inBox, "word/header1.xml", `<w:hdr xmlns:w="urn:w">`+p("{{organização}}")+`</w:hdr>`), orders())
	if got := shown(parts["word/document.xml"]); got != "A1\nB2\nAna & Cia" {
		t.Errorf("%q", got)
	}
	if got := shown(parts["word/header1.xml"]); got != "Loja" {
		t.Errorf("%q", got)
	}
}

func TestPicturesOfCodes(t *testing.T) {
	table := orders()
	table.Rows[0][2].Value, table.Rows[1][2].Value = "7891000100103", "não cabe em barras"
	file := template(t, p("{{cada}}{{código de barras: Produto}} {{qr 3,5: Pedido}}{{fim}}"),
		"word/_rels/document.xml.rels", links+`<Relationship Id="rId9" Type="`+relation+`styles" Target="styles.xml"/></Relationships>`)
	parts := fill(t, file, table)
	body, relations := parts["word/document.xml"], parts["word/_rels/document.xml.rels"]
	if strings.Count(body, "<w:drawing>") != 4 || !strings.Contains(body, "não cabe em barras") || !strings.Contains(body, `cx="1260000"`) {
		t.Error(body)
	}
	if strings.Count(relations, "<Relationship ") != 4 || !strings.Contains(relations, "styles.xml") {
		t.Error(relations)
	}
	if !strings.Contains(parts["[Content_Types].xml"], `Extension="png"`) {
		t.Error(parts["[Content_Types].xml"])
	}
	for _, name := range []string{"made1.png", "made2.png", "made3.png"} {
		if _, err := png.Decode(strings.NewReader(parts["word/media/"+name])); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestADocumentThatWasFilledMayBeATemplate(t *testing.T) {
	const old = "\x89PNG\r\n\x1a\n"
	parts := fill(t, template(t, p("{{cada}}{{qr: Pedido}}{{fim}}"), "word/media/made1.png", old,
		"word/_rels/document.xml.rels", links+`<Relationship Id="made1" Type="`+relation+`image" Target="media/made1.png"/></Relationships>`), orders())
	if parts["word/media/made1.png"] != old || len(parts["word/media/made2.png"]) <= len(old) {
		t.Errorf("the picture of before is not there, or the new one: %d and %d", len(parts["word/media/made1.png"]), len(parts["word/media/made2.png"]))
	}
	if relations := parts["word/_rels/document.xml.rels"]; strings.Count(relations, `"media/made1.png"`) != 1 || strings.Count(relations, `"media/made2.png"`) != 1 {
		t.Error(relations)
	}
}

func TestWhatATemplateIsRefusedFor(t *testing.T) {
	field := func(code string) string {
		return `<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText>` + code[:3] + `</w:instrText></w:r><w:r><w:instrText>` + code[3:] + `</w:instrText></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`
	}
	related := func(kind, target string) []string {
		return []string{"word/_rels/document.xml.rels", links + `<Relationship Id="rId1" Type="` + relation + kind + `" Target="` + target + `" TargetMode="External"/></Relationships>`}
	}
	for name, c := range map[string]struct {
		file   []byte
		reason string
	}{
		"not an archive":       {[]byte("PK"), `{"reason":"not_word"}`},
		"a spreadsheet":        {template(t, "", "xl/workbook.xml", "<a/>"), `{"reason":"foreign_part","part":"xl/workbook.xml"}`},
		"a macro":              {template(t, "", "word/vbaProject.bin", "x"), `{"reason":"macro"}`},
		"a kind with macros":   {template(t, "", "[Content_Types].xml", strings.Replace(types, "application/xml", "application/vnd.ms-word.document.macroEnabled.main+xml", 1)), `{"reason":"macro"}`},
		"a program inside":     {template(t, "", "word/embeddings/oleObject1.bin", "x"), `{"reason":"foreign_part","part":"word/embeddings/oleObject1.bin"}`},
		"a way out":            {template(t, "", "../../etc/x.xml", "<a/>"), `{"reason":"foreign_part","part":"../../etc/x.xml"}`},
		"a picture of others":  {template(t, "", related("image", "http://10.0.0.1/a.png")...), `{"reason":"external_link"}`},
		"a file of theirs":     {template(t, "", related("hyperlink", "file:///etc/passwd")...), `{"reason":"external_link"}`},
		"another template":     {template(t, "", related("attachedTemplate", "http://evil.example/a.dotm")...), `{"reason":"external_link"}`},
		"an old picture":       {template(t, `<w:pict><v:imagedata xmlns:v="urn:v" src="http://evil.example/a.png"/></w:pict>`), `{"reason":"external_link"}`},
		"DDE":                  {template(t, field(`DDEAUTO c:\\windows\\system32\\cmd.exe "/k calc"`)), `{"reason":"field","field":"DDEAUTO"}`},
		"INCLUDETEXT":          {template(t, `<w:fldSimple w:instr=" INCLUDETEXT &quot;/etc/passwd&quot; "/>`), `{"reason":"field","field":"INCLUDETEXT"}`},
		"a link in a field":    {template(t, field(`HYPERLINK "file://server/x" \l "a"`)), `{"reason":"external_link"}`},
		"a document inside":    {template(t, `<w:altChunk/>`), `{"reason":"foreign_part","part":"altChunk"}`},
		"a picture elsewhere":  {template(t, "", "word/_rels/document.xml.rels", links+`<Relationship Id="rId1" Type="`+relation+`image" Target="../docProps/a.png"/></Relationships>`), `{"reason":"external_link"}`},
		"a drawing as a photo": {template(t, "", "word/media/a.png", `<svg><image href="http://evil.example/a"/></svg>`), `{"reason":"foreign_part","part":"word/media/a.png"}`},
		"a type of its own":    {template(t, "", "word/document.xml", `<!DOCTYPE a [<!ENTITY b "c">]><a>&b;</a>`), `{"reason":"not_word"}`},
		"too deep":             {template(t, strings.Repeat("<a>", 5000)+strings.Repeat("</a>", 5000)), `{"reason":"not_word"}`},
		"too large":            {template(t, strings.Repeat(" ", 21<<20)), `{"reason":"too_large"}`},
	} {
		if _, err := document.OpenWord(c.file); reason(err) != c.reason {
			t.Errorf("%s: %s", name, reason(err))
		}
	}
}

func TestWhatIsLetIn(t *testing.T) {
	settings := `<w:settings xmlns:w="urn:w" xmlns:r="urn:r"><w:zoom w:percent="100"/><w:attachedTemplate r:id="rId1"/></w:settings>`
	parts := fill(t, template(t, `<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText> PAGE  \* MERGEFORMAT </w:instrText></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`+
		`<w:p><w:fldSimple w:instr="HYPERLINK &quot;https://example.com&quot;"/></w:p>`,
		"word/settings.xml", settings,
		"word/_rels/settings.xml.rels", links+`<Relationship Id="rId1" Type="`+relation+`attachedTemplate" Target="file:///C:/Users/someone/Normal.dotm" TargetMode="External"/></Relationships>`,
		"word/_rels/document.xml.rels", links+`<Relationship Id="rId1" Type="`+relation+`hyperlink" Target="https://example.com" TargetMode="External"/></Relationships>`,
	), orders())
	if got := parts["word/settings.xml"]; strings.Contains(got, "attachedTemplate") || !strings.Contains(got, "w:zoom") {
		t.Error(got)
	}
	if _, has := parts["word/_rels/settings.xml.rels"]; has {
		t.Error("the path of the template of who wrote it goes out in every document")
	}
}

func TestWhatATemplateAsksFor(t *testing.T) {
	for name, c := range map[string]struct{ body, reason string }{
		"names":               {p("{{Cliente}} {{Vendedor}} {{soma: Frete}} {{cada: Loja}}{{fim}}"), `{"reason":"unknown_places","places":["Vendedor","cada: Loja","soma: Frete"]}`},
		"no end":              {p("{{cada}}") + p("x"), `{"reason":"block"}`},
		"no beginning":        {p("{{fim}}"), `{"reason":"block"}`},
		"the wrong way":       {p("{{fim}} {{cada}}"), `{"reason":"block"}`},
		"no end in a box":     {`<w:p><w:r><w:txbxContent>` + p("{{cada}}") + `</w:txbxContent></w:r></w:p>`, `{"reason":"block"}`},
		"the wrong way a box": {`<w:p><w:r><w:t>{{cada}}</w:t></w:r><w:r><w:txbxContent>` + p("{{fim}}") + `</w:txbxContent></w:r></w:p>`, `{"reason":"block"}`},
	} {
		word, err := document.OpenWord(template(t, c.body))
		if err != nil {
			t.Fatal(name, reason(err))
		}
		var b bytes.Buffer
		err = word.Write(&b, orders(), 1<<20)
		if reason(err) != c.reason {
			t.Errorf("%s: %s", name, reason(err))
		}
	}
}

func TestADocumentHasALimit(t *testing.T) {
	word, err := document.OpenWord(template(t, p("{{cada}}")+p("{{cada}}")+p(strings.Repeat("x", 1000))+p("{{fim}}")+p("{{fim}}")))
	if err != nil {
		t.Fatal(err)
	}
	table := orders()
	for range 12 {
		table.Rows = append(table.Rows, table.Rows...)
	}
	if err := word.Write(io.Discard, table, 1<<20); !errors.Is(err, document.ErrTooLarge) {
		t.Error(err)
	}
}

func labels() document.Labels {
	return document.Labels{Paper: "a4", Columns: 3, Rows: 8, Width: 63.5, Height: 33.9, Top: 12.9, Left: 7.2, GapX: 2.5, Size: 9,
		Lines: []string{"{{Cliente}}", "{{Produto}} {{Total}}"}, Code: document.Bar, Of: "Pedido", Copies: "Qtd"}
}

func TestLabels(t *testing.T) {
	spec := labels()
	if err := spec.Validate(); err != nil {
		t.Fatal(reason(err))
	}
	made, err := spec.Fill(orders())
	if err != nil {
		t.Fatal(reason(err))
	}
	// Two of the first, one of the second, and none of the one that does not say how many.
	if len(made.Labels) != 3 || strings.Join(made.Labels[1].Lines, "|") != "Ana & Cia|Café R$\u00a049,80" || !strings.HasPrefix(made.Labels[2].Code, "<svg ") {
		t.Errorf("%+v", made.Labels)
	}
	table := orders()
	table.Rows[0][3].Value = int64(1 << 62)
	if _, err := spec.Fill(table); !errors.Is(err, document.ErrTooLarge) {
		t.Error(err)
	}
	spec.Lines, spec.Copies = []string{"{{Cliente}} {{cada}}", "{{Vendedor}}"}, ""
	if _, err := spec.Fill(orders()); reason(err) != `{"reason":"unknown_places","places":["Vendedor","cada"]}` {
		t.Error(reason(err))
	}
}

func TestLabelsThatDoNotFit(t *testing.T) {
	for reasonOf, change := range map[string]func(*document.Labels){
		"does_not_fit": func(l *document.Labels) { l.Columns = 4 },
		"size":         func(l *document.Labels) { l.Width = 0 },
		"paper":        func(l *document.Labels) { l.Paper = "a0" },
		"code":         func(l *document.Labels) { l.Of = "" },
		"blank":        func(l *document.Labels) { l.Code, l.Of, l.Lines = "", "", []string{" "} },
		"lines":        func(l *document.Labels) { l.Lines = make([]string, 9) },
	} {
		spec := labels()
		change(&spec)
		if err := spec.Validate(); reason(err) != `{"reason":"`+reasonOf+`"}` {
			t.Errorf("%s: %s", reasonOf, reason(err))
		}
	}
	roll := labels()
	if roll.Paper, roll.Columns = "roll", 9; roll.Validate() != nil || roll.Columns != 1 || roll.Left != 0 {
		t.Errorf("%+v", roll)
	}
}

func TestCodes(t *testing.T) {
	for _, c := range []struct {
		code  document.Code
		value string
		ok    bool
	}{
		{document.QR, "https://example.com/ação", true}, {document.QR, strings.Repeat("x", 5000), false}, {document.QR, "", false},
		{document.Bar, "7891000100103", true}, {document.Bar, "7891000100104", true}, {document.Bar, "ABC-123", true}, {document.Bar, "ação", false},
	} {
		drawing, ok := c.code.SVG(c.value)
		if ok != c.ok || ok && !strings.HasSuffix(drawing, "</svg>") {
			t.Errorf("%s %.20q: %t %.80s", c.code, c.value, ok, drawing)
		}
		if _, ratio, ok := c.code.PNG(c.value); ok != c.ok || ok && (c.code == document.QR) != (ratio == 1) {
			t.Errorf("%s %.20q: %t %f", c.code, c.value, ok, ratio)
		}
	}
}

func TestADrawingLooksForNothing(t *testing.T) {
	for drawing, let := range map[string]bool{
		`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><defs><path id="a" d="M0 0h1"/></defs>` +
			`<use xlink:href="#a" fill="url(#b)" style="fill: url('#b')"/><image href="data:image/png;base64,AA=="/><style>.a{fill:red}</style></svg>`: true,
		`<svg><script>alert(1)</script></svg>`: false, `<svg><foreignObject/></svg>`: false, `<svg onload="a()"/>`: false,
		`<svg><image href="http://10.0.0.1/a.png"/></svg>`: false, `<svg xmlns:x="urn:x"><use x:href="b.svg#a"/></svg>`: false,
		`<svg><image href="data:image/svg+xml;base64,AA=="/></svg>`: false, `<svg><image href="file:///etc/passwd"/></svg>`: false,
		`<svg><style>@import "a.css";</style></svg>`: false, `<svg><style>a{fill:url( "http://a" )}</style></svg>`: false,
		`<svg><style>a{fill:\75rl(http://a)}</style></svg>`: false, `<svg><style>a{fill:&#117;rl(b)}</style></svg>`: false,
		`<svg><style><![CDATA[a{fill:url(b)}]]></style></svg>`: false,
		`<svg><rect fill="url(http://a)"/></svg>`:              false, `<svg xml:base="http://a"><use href="#a"/></svg>`: false,
		`<svg><image><set attributeName="href" to="http://a"/></image></svg>`: false,
		`<?xml-stylesheet href="http://a"?><svg/>`:                            false, `<!DOCTYPE svg SYSTEM "http://a"><svg/>`: false, `<html/>`: false, `x`: false,
	} {
		_, err := document.OpenWord(template(t, "", "word/media/a.svg", drawing))
		if (err == nil) != let {
			t.Errorf("%s: %s", drawing, reason(err))
		}
	}
}

// Whatever comes in, it ends, and what is let in can be opened again once it is filled.
func FuzzOpenWord(f *testing.F) {
	f.Add(template(f, p("{{cada}}{{código de barras: Produto}} {{Total}}{{fim}}")))
	f.Add(template(f, `<w:tbl>`+tr(p("{{cada: Pedido}}"), p("{{qr: Pedido}}{{fim}}"))+`</w:tbl>`, "word/media/made1.png", "\x89PNG\r\n\x1a\n",
		"word/_rels/document.xml.rels", links+`<Relationship Id="rId1" Type="`+relation+`image" Target="media/made1.png"/></Relationships>`))
	f.Add(template(f, `<w:p><w:fldSimple w:instr="PAGE"/></w:p>`, "word/media/a.svg", `<svg><use href="#a"/></svg>`, "word/settings.xml", `<w:settings/>`))
	f.Fuzz(func(t *testing.T, content []byte) { filledAgain(t, content) })
}

// The parts of an archive have a sum each, which random bytes never get right.
func FuzzABody(f *testing.F) {
	f.Add(p("{{cada}}{{Produto}}{{fim}}"), `<svg/>`)
	f.Add(`<w:tbl>`+tr(p("{{cada}}"), p("{{fim}}"))+`</w:tbl>`, `<svg><style>a{fill:url(#a)}</style></svg>`)
	f.Fuzz(func(t *testing.T, body, drawing string) {
		filledAgain(t, template(t, body, "word/media/a.svg", drawing))
	})
}

func filledAgain(t *testing.T, content []byte) {
	word, err := document.OpenWord(content)
	if err != nil {
		return
	}
	var b bytes.Buffer
	if err := word.Write(&b, orders(), 1<<20); err != nil {
		return
	}
	if _, err := document.OpenWord(b.Bytes()); err != nil {
		t.Errorf("what was made is refused: %s", reason(err))
	}
}
