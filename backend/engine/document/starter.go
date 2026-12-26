package document

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
)

// starter are the words of the first document, and what it says of each place.
type starter struct{ each, end, count, date, organization, title, rows, all, how string }

var starters = map[string]starter{
	"pt": {"cada", "fim", "quantidade", "data", "organização", "título", "As linhas da tabela", "Os campos desta tabela",
		"Mude este documento como quiser e envie de novo. O que está entre chaves é trocado pelos dados."},
	"es": {"cada", "fin", "cantidad", "fecha", "organización", "título", "Las filas de la tabla", "Los campos de esta tabla",
		"Cambia este documento como quieras y vuelve a enviarlo. Lo que está entre llaves se cambia por los datos."},
	"fr": {"chaque", "fin", "nombre", "date", "organisation", "titre", "Les lignes du tableau", "Les champs de ce tableau",
		"Modifiez ce document comme vous voulez et renvoyez-le. Ce qui est entre accolades est remplacé par les données."},
	"en": {"each", "end", "count", "date", "organization", "title", "The rows of the table", "The fields of this table",
		"Change this document as you like and send it back. What is between braces is replaced with the data."},
}

const (
	wordSpace = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	related   = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	packaged  = "http://schemas.openxmlformats.org/package/2006/"
	wordKind  = "application/vnd.openxmlformats-officedocument.wordprocessingml."
)

// Starter is a template with every column of a table, for somebody to begin with.
func Starter(columns []string, language string) ([]byte, error) {
	say, known := starters[language[:min(2, len(language))]]
	if !known {
		say = starters["en"]
	}
	at := func(text string) string { return "{{" + text + "}}" }
	line := func(text, look string) string {
		return `<w:p><w:r><w:rPr>` + look + `</w:rPr><w:t xml:space="preserve">` + escape(text) + `</w:t></w:r></w:p>`
	}
	const large, bold, quiet = `<w:b/><w:sz w:val="36"/>`, `<w:b/><w:sz w:val="24"/>`, `<w:color w:val="64748B"/>`
	var b strings.Builder
	b.WriteString(line(at(say.title), large) + line(at(say.organization)+" · "+at(say.date), quiet) + line(say.how, quiet))
	if len(columns) > 0 {
		// A page has room for a few columns. The rest are in the list.
		few := columns[:min(len(columns), 5)]
		b.WriteString(line(say.rows+" ("+at(say.count)+")", bold) + `<w:tbl><w:tblPr><w:tblW w:w="5000" w:type="pct"/><w:tblBorders>`)
		for _, side := range []string{"top", "bottom", "insideH"} {
			b.WriteString(`<w:` + side + ` w:val="single" w:sz="4" w:space="0" w:color="CBD5E1"/>`)
		}
		b.WriteString(`</w:tblBorders></w:tblPr><w:tblGrid>` + strings.Repeat(`<w:gridCol/>`, len(few)) + `</w:tblGrid>`)
		for i := range 2 {
			b.WriteString(`<w:tr>`)
			for j, column := range few {
				text, look := column, `<w:b/>`
				if i == 1 {
					text, look = at(column), ""
					if j == 0 {
						text = at(say.each) + text
					}
					if j == len(few)-1 {
						text += at(say.end)
					}
				}
				b.WriteString(`<w:tc><w:tcPr/>` + line(text, look) + `</w:tc>`)
			}
			b.WriteString(`</w:tr>`)
		}
		b.WriteString(`</w:tbl>` + line("", "") + line(say.all, bold))
		for _, column := range columns {
			b.WriteString(line(column+": "+at(column), ""))
		}
	}

	var file bytes.Buffer
	archive := zip.NewWriter(&file)
	for _, part := range [][2]string{
		{"[Content_Types].xml", `<Types xmlns="` + packaged + `content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="` + wordKind + `document.main+xml"/>` +
			`<Override PartName="/word/styles.xml" ContentType="` + wordKind + `styles+xml"/></Types>`},
		{"_rels/.rels", `<Relationships xmlns="` + packaged + `relationships"><Relationship Id="rId1" Type="` + related + `/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/_rels/document.xml.rels", `<Relationships xmlns="` + packaged + `relationships"><Relationship Id="rId1" Type="` + related + `/styles" Target="styles.xml"/></Relationships>`},
		{"word/styles.xml", `<w:styles xmlns:w="` + wordSpace + `"><w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:cs="Calibri"/><w:sz w:val="22"/></w:rPr></w:rPrDefault>` +
			`<w:pPrDefault><w:pPr><w:spacing w:after="120"/></w:pPr></w:pPrDefault></w:docDefaults></w:styles>`},
		{mainPart, `<w:document xmlns:w="` + wordSpace + `"><w:body>` + b.String() +
			`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1134" w:right="1134" w:bottom="1134" w:left="1134" w:header="567" w:footer="567" w:gutter="0"/></w:sectPr></w:body></w:document>`},
	} {
		to, err := archive.Create(part[0])
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(to, xml.Header+part[1]); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}

	return file.Bytes(), nil
}
