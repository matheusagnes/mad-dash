package document

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	mostParts    = 500
	mostExpanded = 20 << 20 // the bytes of a template once it is not compressed
	mostDepth    = 128
)

// ErrTooLarge is for a document that would be over its limit.
var ErrTooLarge = errors.New("document: it is too large")

// Word is a template in the format of Microsoft Word, which other programs write too. It comes from
// outside, so only the parts that a text needs are let in, and nothing in it may look for a file or
// an address by itself.
type Word struct {
	parts []part
}

type part struct {
	name    string
	content []byte
	tree    *node // of the ones with text to fill
}

// allowed are the parts of a text with pictures. What is not here is a macro, a program, a control or
// a document inside of the document.
var allowed = regexp.MustCompile(`^(\[Content_Types\]\.xml|_rels/\.rels|docProps/[\w.-]+|docMetadata/[\w.-]+|customXml/(_rels/)?[\w.-]+` +
	`|word/([\w-]+\.xml|_rels/[\w.-]+\.rels|theme/[\w.-]+\.xml|theme/_rels/[\w.-]+\.rels|glossary/([\w-]+\.xml|_rels/[\w.-]+\.rels)` +
	`|media/[\w.-]+\.(?i:png|jpe?g|gif|bmp|tiff?|emf|wmf|svg)|fonts/[\w.-]+\.odttf))$`)

var filled = regexp.MustCompile(`^word/(document|header\d*|footer\d*)\.xml$`)

const (
	mainPart      = "word/document.xml"
	settingsLinks = "word/_rels/settings.xml.rels"
)

// OpenWord reads a template, or says why it is not let in.
func OpenWord(content []byte) (*Word, error) {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, refuse("not_word")
	}
	if len(archive.File) > mostParts {
		return nil, refuse("too_large")
	}
	w, left, seen := &Word{}, int64(mostExpanded), map[string]bool{}
	for _, file := range archive.File {
		if strings.HasSuffix(file.Name, "/") {
			continue
		}
		if strings.HasSuffix(strings.ToLower(file.Name), "vbaproject.bin") {
			return nil, refuse("macro")
		}
		if !allowed.MatchString(file.Name) || seen[strings.ToLower(file.Name)] {
			return nil, refuse("foreign_part", "part", file.Name)
		}
		seen[strings.ToLower(file.Name)] = true
		opened, err := file.Open()
		if err != nil {
			return nil, refuse("not_word")
		}
		// The size that the file says is not to be trusted.
		some, err := io.ReadAll(io.LimitReader(opened, left+1))
		opened.Close()
		if err != nil {
			return nil, refuse("not_word")
		}
		if left -= int64(len(some)); left < 0 {
			return nil, refuse("too_large")
		}
		one := part{name: file.Name, content: some}
		if file.Name == settingsLinks {
			continue // the path of a template in the computer of who wrote this one, or of its data
		}
		if strings.HasSuffix(file.Name, ".xml") || strings.HasSuffix(file.Name, ".rels") {
			tree, err := parse(some)
			if err != nil {
				return nil, err
			}
			if file.Name == "word/settings.xml" {
				one.content = tree.withoutLinks()
				if tree, err = parse(one.content); err != nil {
					return nil, err
				}
			}
			if err := inspect(file.Name, tree); err != nil {
				return nil, err
			}
			if filled.MatchString(file.Name) {
				one.tree = tree
			}
		}
		if strings.HasPrefix(file.Name, "word/media/") && !isPicture(file.Name, some) {
			return nil, refuse("foreign_part", "part", file.Name)
		}
		w.parts = append(w.parts, one)
	}
	if !seen[mainPart] || !seen["[content_types].xml"] {
		return nil, refuse("not_word")
	}

	return w, nil
}

// node is an element, or what is between two of them, as it is in the file: what does not change goes
// out as it came.
type node struct {
	name       string // with its prefix, and empty for a text
	attributes []xml.Attr
	open, shut string
	text       string // what a text says
	children   []*node
}

func parse(content []byte) (*node, error) {
	decoder := xml.NewDecoder(bytes.NewReader(content))
	root := &node{}
	path, before := []*node{root}, int64(0)
	for {
		token, err := decoder.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, refuse("not_word")
		}
		after := decoder.InputOffset()
		raw := string(content[before:after])
		before = after
		top := path[len(path)-1]
		switch token := token.(type) {
		case xml.StartElement:
			one := &node{name: named(token.Name), attributes: slices.Clone(token.Attr), open: raw}
			top.children = append(top.children, one)
			if path = append(path, one); len(path) > mostDepth {
				return nil, refuse("not_word")
			}
		case xml.EndElement:
			if len(path) == 1 || top.name != named(token.Name) {
				return nil, refuse("not_word")
			}
			top.shut = raw // nothing for one that ends where it begins
			path = path[:len(path)-1]
		case xml.Directive:
			return nil, refuse("not_word") // a document with a type of its own
		case xml.CharData:
			top.children = append(top.children, &node{open: raw, text: string(token)})
		default:
			top.children = append(top.children, &node{open: raw})
		}
	}
	if len(path) != 1 {
		return nil, refuse("not_word")
	}

	return root, nil
}

func named(name xml.Name) string {
	if name.Space == "" {
		return name.Local
	}

	return name.Space + ":" + name.Local
}

func (n *node) attribute(local string) string {
	for _, one := range n.attributes {
		if one.Name.Local == local {
			return one.Value
		}
	}

	return ""
}

// withoutLinks are the settings that point to no other file.
func (n *node) withoutLinks() []byte {
	var b bytes.Buffer
	var write func(*node)
	write = func(n *node) {
		if slices.Contains([]string{"w:attachedTemplate", "w:mailMerge", "w:saveThroughXslt"}, n.name) {
			return
		}
		b.WriteString(n.open)
		for _, child := range n.children {
			write(child)
		}
		b.WriteString(n.shut)
	}
	write(n)

	return b.Bytes()
}

// every visits an element and what is in it.
func (n *node) every(visit func(*node) error) error {
	if err := visit(n); err != nil {
		return err
	}
	for _, child := range n.children {
		if err := child.every(visit); err != nil {
			return err
		}
	}

	return nil
}

var (
	// harmless are the relations to something inside of the file.
	harmless = regexp.MustCompile(`/(officeDocument|styles|stylesWithEffects|settings|webSettings|fontTable|font|theme|numbering|footnotes|endnotes|comments` +
		`|commentsExtended|commentsIds|commentsExtensible|people|header|footer|image|svgBlip|hyperlink|customXml|customXmlProps|core-properties|extended-properties` +
		`|custom-properties|glossaryDocument|thumbnail|classificationlabels)$`)
	inMedia = regexp.MustCompile(`^(\.\./|/word/)?media/[^/]+$`)
	address = regexp.MustCompile(`(?i)^(https?://|mailto:|#)`)
	// fields are the ones that ask for nothing outside of the document.
	fields = []string{"PAGE", "NUMPAGES", "SECTION", "SECTIONPAGES", "DATE", "TIME", "CREATEDATE", "SAVEDATE", "PRINTDATE", "TITLE", "SUBJECT", "AUTHOR",
		"KEYWORDS", "COMMENTS", "TOC", "TC", "REF", "PAGEREF", "NOTEREF", "SEQ", "STYLEREF", "SYMBOL", "HYPERLINK", "FORMTEXT", "FORMCHECKBOX", "FORMDROPDOWN", "="}
	arguments = regexp.MustCompile(`"[^"]*"|\S+`)
)

// inspect refuses a part that would look for something outside of the document when somebody opens it.
func inspect(name string, tree *node) error {
	var asked []string // the fields that are open
	settle := func(field string) error {
		field = strings.TrimSpace(field)
		if field == "" {
			return nil
		}
		first, _, _ := strings.Cut(strings.Join(strings.Fields(field), " "), " ")
		if first[0] == '=' {
			first = "="
		}
		if !slices.Contains(fields, strings.ToUpper(first)) {
			return refuse("field", "field", first)
		}
		for _, argument := range arguments.FindAllString(field, -1)[1:] {
			argument = strings.Trim(argument, `"`)
			if isPath := strings.Contains(argument, `\\`) || strings.Contains(argument, "://"); isPath && !address.MatchString(argument) {
				return refuse("external_link")
			}
		}

		return nil
	}
	err := tree.every(func(n *node) error {
		_, local, _ := strings.Cut(n.name, ":")
		if local == "" {
			local = n.name
		}
		for _, one := range n.attributes { // of the old drawings, which need no relation
			if one.Name.Local == "src" || one.Name.Local == "href" && !address.MatchString(one.Value) {
				return refuse("external_link")
			}
		}
		switch local {
		case "Relationship":
			kind, target := n.attribute("Type"), n.attribute("Target")
			if !harmless.MatchString(kind) {
				if strings.HasSuffix(strings.ToLower(kind), "vbaproject") {
					return refuse("macro")
				}

				return refuse("external_link")
			}
			// The parts that are not pictures were not read as such.
			if (strings.HasSuffix(kind, "/image") || strings.HasSuffix(kind, "/svgBlip")) && !inMedia.MatchString(target) {
				return refuse("external_link")
			}
			if strings.EqualFold(n.attribute("TargetMode"), "External") && (!strings.HasSuffix(kind, "/hyperlink") || !address.MatchString(target)) {
				return refuse("external_link")
			}
		case "Override", "Default":
			if kind := strings.ToLower(n.attribute("ContentType")); strings.Contains(kind, "macro") || strings.Contains(kind, "vba") {
				return refuse("macro")
			}
		case "fldSimple":
			return settle(n.attribute("instr"))
		case "fldChar":
			if n.attribute("fldCharType") == "begin" {
				asked = append(asked, "")

				return nil
			}
			if len(asked) == 0 {
				return refuse("field")
			}
			last := len(asked) - 1
			err := settle(asked[last])
			if asked[last] = ""; n.attribute("fldCharType") == "end" {
				asked = asked[:last]
			}

			return err
		case "instrText", "delInstrText":
			if len(asked) == 0 {
				return refuse("field")
			}
			for _, child := range n.children {
				asked[len(asked)-1] += child.text
			}
		case "altChunk", "object", "control", "OLEObject", "subDoc", "dataSource", "attachedTemplate":
			return refuse("foreign_part", "part", local)
		}

		return nil
	})
	if err != nil {
		return err
	}
	for _, field := range asked {
		if err := settle(field); err != nil {
			return err
		}
	}

	return nil
}

// Write fills the document. It takes a table with rows.
func (w *Word) Write(to io.Writer, table Table, limit int64) error {
	if err := w.Check(table.Columns); err != nil {
		return err
	}
	archive := zip.NewWriter(to)
	pictures := &pictures{names: map[[sha256.Size]byte]string{}, taken: w.drawn()}
	links := map[string]string{} // what to add to the relations of each part
	out := &bounded{left: limit}
	add := func(name string, write func()) error {
		file, err := archive.Create(name)
		if err != nil {
			return err
		}
		out.to = file
		write()

		return out.err
	}
	whole := scope{&table, table.Rows, 1}
	for _, one := range w.parts {
		if one.tree == nil {
			continue
		}
		f := &filler{bounded: out, pictures: pictures, linked: map[string]bool{}}
		if err := add(one.name, func() { f.children(one.tree.children, whole) }); err != nil {
			return err
		}
		if f.links.Len() > 0 {
			links["word/_rels/"+strings.TrimPrefix(one.name, "word/")+".rels"] = f.links.String()
		}
	}
	for _, one := range w.parts {
		if one.tree != nil {
			continue
		}
		content := one.content
		if more := links[one.name]; more != "" {
			content = inside(content, more)
			delete(links, one.name)
		}
		if one.name == "[Content_Types].xml" && len(pictures.contents) > 0 && !bytes.Contains(bytes.ToLower(content), []byte(`extension="png"`)) {
			content = inside(content, `<Default Extension="png" ContentType="image/png"/>`)
		}
		if err := add(one.name, func() { out.write(string(content)) }); err != nil {
			return err
		}
	}
	for name, some := range links { // a part that had none
		if err := add(name, func() {
			out.write(xml.Header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + some + `</Relationships>`)
		}); err != nil {
			return err
		}
	}
	for i, content := range pictures.contents {
		if err := add("word/media/"+pictures.at(i), func() { out.write(string(content)) }); err != nil {
			return err
		}
	}

	return archive.Close()
}

// inside puts elements at the end of the only one that the part has.
func inside(content []byte, more string) []byte {
	if at := bytes.LastIndex(content, []byte("</")); at >= 0 {
		return slices.Concat(content[:at], []byte(more), content[at:])
	}
	at := bytes.LastIndex(content, []byte("/>"))
	tag := bytes.LastIndexByte(content[:max(at, 0)], '<')
	if at < 0 || tag < 0 {
		return content
	}
	name, _, _ := bytes.Cut(content[tag+1:at], []byte(" "))

	return slices.Concat(content[:at], []byte(">"+more+"</"), name, []byte(">"), content[at+2:])
}

// bounded stops when there is more than what a document may have.
type bounded struct {
	to   io.Writer
	left int64
	err  error
}

func (b *bounded) write(text string) {
	if b.err != nil {
		return
	}
	if b.left -= int64(len(text)); b.left < 0 {
		b.err = ErrTooLarge

		return
	}
	_, b.err = io.WriteString(b.to, text)
}

type pictures struct {
	contents [][]byte
	names    map[[sha256.Size]byte]string
	taken    int // how many the template came with, from having been filled before
}

func (p *pictures) at(i int) string { return "made" + strconv.Itoa(p.taken+i+1) + ".png" }

var drawnBefore = regexp.MustCompile(`(?i)made([0-9]{1,6})`)

// drawn is the last number of a picture that is in the template. Somebody may use as a template what
// was filled before, and two parts of the same name are a document that does not open.
func (w *Word) drawn() int {
	last := 0
	look := func(text []byte) {
		for _, found := range drawnBefore.FindAllSubmatch(text, -1) {
			if number, err := strconv.Atoi(string(found[1])); err == nil {
				last = max(last, number)
			}
		}
	}
	for _, one := range w.parts {
		look([]byte(one.name))
		if strings.HasSuffix(one.name, ".rels") {
			look(one.content)
		}
	}

	return last
}

func (p *pictures) name(content []byte) string {
	sum := sha256.Sum256(content)
	name, isKnown := p.names[sum]
	if !isKnown {
		name = p.at(len(p.contents))
		p.contents = append(p.contents, content)
		p.names[sum] = name
	}

	return name
}

// filler writes one part.
type filler struct {
	*bounded
	pictures *pictures
	links    strings.Builder
	linked   map[string]bool
	drawn    int
	before   string // the last element that was written, to keep two tables from becoming one
}

const (
	paragraph = "w:p"
	table     = "w:tbl"
	row       = "w:tr"
	box       = "w:tc"
	written   = "w:t"
	textBox   = "w:txbxContent"
)

// words are the texts of a paragraph, without the ones of a paragraph inside of it.
func (n *node) words() (found []*node) {
	for _, child := range n.children {
		switch child.name {
		case written:
			found = append(found, child)
		case paragraph:
		default:
			found = append(found, child.words()...)
		}
	}

	return found
}

func said(words []*node) string {
	var b strings.Builder
	for _, one := range words {
		for _, child := range one.children {
			b.WriteString(child.text)
		}
	}

	return b.String()
}

// mark is a place that begins or ends a block.
type mark struct {
	place
	in       *node // the paragraph
	from, to int   // in its text
}

// marks are the ones in some elements, in order, but for the ones of a text box: what begins in one
// ends in it. Columns are not looked at here: Check did.
func marks(nodes []*node, columns []string) (found []mark) {
	for _, n := range nodes {
		if n.name == textBox {
			continue
		}
		if n.name == paragraph {
			text := said(n.words())
			for _, at := range places.FindAllStringSubmatchIndex(text, -1) {
				if p, _ := read(text[at[2]:at[3]], columns); p.word == each || p.word == end {
					found = append(found, mark{p, n, at[0], at[1]})
				}
			}
		}
		found = append(found, marks(n.children, columns)...)
	}

	return found
}

// Check says which places of the template the table cannot fill, and which blocks have no end.
func (w *Word) Check(columns []string) error {
	var unknown []string
	for _, one := range w.parts {
		if one.tree == nil {
			continue
		}
		err := one.tree.every(func(n *node) error {
			if n.name != paragraph {
				return nil
			}
			for _, found := range places.FindAllStringSubmatch(said(n.words()), -1) {
				if _, ok := read(found[1], columns); !ok {
					unknown = append(unknown, strings.TrimSpace(found[1]))
				}
			}

			return nil
		})
		if err != nil {
			return err
		}
	}
	if err := refuseUnknown(unknown); err != nil {
		return err
	}
	for _, one := range w.parts {
		if one.tree == nil {
			continue
		}
		if err := balanced(one.tree.children, columns); err != nil {
			return err
		}
		if err := one.tree.every(func(n *node) error {
			if n.name != textBox {
				return nil
			}

			return balanced(n.children, columns)
		}); err != nil {
			return err
		}
	}

	return nil
}

// balanced makes sure that each block begins and ends at the same level of the document.
func balanced(nodes []*node, columns []string) error {
	open := 0
	for _, n := range nodes {
		least, net := 0, 0
		for _, one := range marks([]*node{n}, columns) {
			if one.word == each {
				net++
			} else {
				net--
			}
			least = min(least, net)
		}
		if open+least < 0 {
			return refuse("block")
		}
		open += net
		if net == 0 && least == 0 && n.name != paragraph && !(n.name == row && crosses(n, columns)) {
			if err := balanced(n.children, columns); err != nil {
				return err
			}
		}
	}
	if open != 0 {
		return refuse("block")
	}

	return nil
}

// crosses says whether a block goes from one cell of a row to another: it repeats the row.
func crosses(n *node, columns []string) bool {
	return slices.ContainsFunc(n.children, func(cell *node) bool { return net([]*node{cell}, columns) != 0 })
}

func net(nodes []*node, columns []string) (net int) {
	for _, one := range marks(nodes, columns) {
		if one.word == each {
			net++
		} else {
			net--
		}
	}

	return net
}

func (f *filler) children(nodes []*node, s scope) {
	for i := 0; i < len(nodes) && f.err == nil; i++ {
		n := nodes[i]
		found := marks([]*node{n}, s.Columns)
		open := net([]*node{n}, s.Columns)
		whole := n.name == row && open == 0 && crosses(n, s.Columns)
		if n.name == paragraph && open == 0 && len(found) > 0 {
			whole = alone(n, found)
		}
		if open == 0 && !whole {
			f.element(n, s)

			continue
		}
		last := i
		for open > 0 {
			last++
			open += net(nodes[last:last+1], s.Columns)
		}
		f.block(nodes[i:last+1], s)
		i = last
	}
}

// alone says that a paragraph is only one block, and not a sentence with some in it.
func alone(n *node, found []mark) bool {
	text := said(n.words())
	if strings.TrimSpace(text[:found[0].from]) != "" || strings.TrimSpace(text[found[len(found)-1].to:]) != "" {
		return false
	}
	depth := 0
	for _, one := range found[:len(found)-1] {
		if one.word == each {
			depth++
		} else {
			depth--
		}
		if depth == 0 {
			return false
		}
	}

	return true
}

// block repeats some elements, which begin with the mark that opens it and end with the one that
// closes it.
func (f *filler) block(nodes []*node, s scope) {
	found := marks(nodes, s.Columns)
	final := found[len(found)-1]
	nodes = without(nodes, final.in, final.from, final.to)
	first := marks(nodes, s.Columns)[0] // in the elements as they are now
	nodes = without(nodes, first.in, first.from, first.to)
	for i, piece := range s.split(first.place) {
		if first.page && i > 0 {
			f.write(`<w:p><w:pPr><w:spacing w:before="0" w:after="0" w:line="20" w:lineRule="exact"/></w:pPr><w:r><w:br w:type="page"/></w:r></w:p>`)
			f.before = paragraph
		}
		f.children(nodes, piece)
	}
}

// without takes a piece out of the text of a paragraph. One that had nothing else goes away, and so
// does its row.
func without(nodes []*node, in *node, from, to int) []*node {
	changed := make([]*node, 0, len(nodes))
	for _, n := range nodes {
		switch {
		case n == in:
			n = n.cut(from, to)
			if n.isBlank() {
				continue
			}
		case n.name != "" && n.name != written:
			copied := *n
			copied.children = without(n.children, in, from, to)
			if n.name == row && copied.isBlank() && !n.isBlank() {
				continue
			}
			n = &copied
		}
		changed = append(changed, n)
	}

	return changed
}

func (n *node) isBlank() bool {
	return n.every(func(one *node) error {
		if one.name == written && strings.TrimSpace(said([]*node{one})) != "" || slices.Contains([]string{"w:drawing", "w:pict", "w:sectPr", "w:br", "w:fldChar", "w:fldSimple"}, one.name) {
			return ErrTooLarge // any error: it has something
		}

		return nil
	}) == nil
}

// cut gives a paragraph without a piece of its text, which may be in many words.
func (n *node) cut(from, to int) *node {
	at := 0
	var visit func(*node) *node
	visit = func(n *node) *node {
		copied := *n
		copied.children = make([]*node, len(n.children))
		for i, child := range n.children {
			switch child.name {
			case "":
				copied.children[i] = child
			case paragraph:
				copied.children[i] = child
			case written:
				text := said([]*node{child})
				begins, ends := at, at+len(text)
				at = ends
				if ends > from && begins < to {
					text = text[:max(from-begins, 0)] + text[min(max(to-begins, 0), len(text)):]
				}
				copied.children[i] = textOf(child, text)
			default:
				copied.children[i] = visit(child)
			}
		}

		return &copied
	}

	return visit(n)
}

func textOf(n *node, text string) *node {
	return &node{name: n.name, open: `<w:t xml:space="preserve">`, shut: `</w:t>`, children: []*node{{open: escape(text), text: text}}}
}

func escape(text string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(text))

	return b.String()
}

func (f *filler) element(n *node, s scope) {
	switch n.name {
	case "":
		f.write(n.open)

		return
	case paragraph:
		f.paragraph(n, s)
	default:
		if n.name == table && f.before == table {
			f.write(`<w:p/>`)
		}
		f.write(n.open)
		f.before = ""
		f.children(n.children, s)
		if n.name == box && f.before != paragraph { // a cell without a paragraph is a broken file
			f.write(`<w:p/>`)
		}
		f.write(n.shut)
	}
	f.before = n.name
}

func (f *filler) paragraph(n *node, s scope) {
	words := n.words()
	text := said(words)
	found := places.FindAllStringSubmatchIndex(text, -1)
	if len(found) == 0 {
		f.plain(n, s, nil)

		return
	}
	// What a place says goes where it begins, with the look of its first letter.
	changed, at, next := map[*node]string{}, 0, 0
	for _, one := range words {
		size := len(said([]*node{one}))
		begins, ends := at, at+size
		at = ends
		var b strings.Builder
		b.WriteString(`<w:t xml:space="preserve">`)
		for from := begins; from < ends; {
			for next < len(found) && found[next][1] <= from {
				next++
			}
			if next == len(found) || found[next][0] >= ends {
				b.WriteString(escape(text[from:ends]))

				break
			}
			if found[next][0] >= from {
				b.WriteString(escape(text[from:found[next][0]]))
				p, _ := read(text[found[next][2]:found[next][3]], s.Columns)
				if p.word == each {
					// A block in the middle of a sentence is only text.
					end := closing(text, found[next:], s.Columns)
					b.WriteString(lines(inSentence(text[found[next][1]:found[next+end][0]], p, s)))
					found = slices.Concat(found[:next], [][]int{{found[next][0], found[next+end][1], 0, 0}}, found[next+end+1:])
				} else {
					b.WriteString(f.said(p, s))
				}
			}
			from = min(found[next][1], ends)
		}
		b.WriteString(`</w:t>`)
		changed[one] = b.String()
	}
	f.plain(n, s, changed)
}

// closing is how many places after the first one its block ends.
func closing(text string, found [][]int, columns []string) int {
	depth := 0
	for i, at := range found {
		switch p, _ := read(text[at[2]:at[3]], columns); p.word {
		case each:
			depth++
		case end:
			depth--
		}
		if depth == 0 {
			return i
		}
	}

	return len(found) - 1 // Check does not let this happen
}

func inSentence(text string, of place, s scope) string {
	var b strings.Builder
	for _, piece := range s.split(of) {
		rest := text
		for {
			found := places.FindAllStringSubmatchIndex(rest, -1)
			at := slices.IndexFunc(found, func(one []int) bool {
				p, _ := read(rest[one[2]:one[3]], s.Columns)

				return p.word == each
			})
			if at < 0 {
				b.WriteString(piece.fill(rest))

				break
			}
			inner, _ := read(rest[found[at][2]:found[at][3]], s.Columns)
			last := at + closing(rest, found[at:], s.Columns)
			b.WriteString(piece.fill(rest[:found[at][0]]))
			b.WriteString(inSentence(rest[found[at][1]:found[last][0]], inner, piece))
			rest = rest[found[last][1]:]
		}
	}

	return b.String()
}

// lines keeps the ones of a value.
func lines(text string) string {
	return strings.ReplaceAll(escape(strings.ReplaceAll(text, "\r\n", "\n")), "&#xA;", `</w:t><w:br/><w:t xml:space="preserve">`)
}

func (f *filler) said(p place, s scope) string {
	switch p.word {
	case logo:
		if s.Logo == nil {
			return ""
		}
		size := pictureSize(s.Logo)
		if size == 0 {
			return ""
		}
		height := p.size
		if height == 0 {
			height = 1.5
		}

		return f.picture(s.Logo, height*size, height)
	case code:
		value := s.cell(p.of).String()
		content, ratio, ok := p.code.PNG(value)
		if !ok {
			return lines(value)
		}
		width := p.size
		if width == 0 {
			width = map[Code]float64{QR: 2.5, Bar: 5}[p.code]
		}

		return f.picture(content, width, width/ratio)
	}

	return lines(s.text(p))
}

// picture is a drawing in the middle of a text, with its size in centimeters.
func (f *filler) picture(content []byte, width, height float64) string {
	const each = 360000 // of the units of Office in a centimeter
	name := f.pictures.name(content)
	id := "rId" + strings.TrimSuffix(name, ".png")
	if !f.linked[id] {
		f.linked[id] = true
		f.links.WriteString(`<Relationship Id="` + id + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/` + name + `"/>`)
	}
	f.drawn++
	size := fmt.Sprintf(`cx="%d" cy="%d"`, int(width*each), int(height*each))
	number := strconv.Itoa(900000 + f.drawn)

	return `</w:t><w:drawing><wp:inline xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" distT="0" distB="0" distL="0" distR="0"><wp:extent ` + size + `/>` +
		`<wp:docPr id="` + number + `" name="` + name + `"/><a:graphic xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">` +
		`<a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture">` +
		`<pic:nvPicPr><pic:cNvPr id="` + number + `" name="` + name + `"/><pic:cNvPicPr/></pic:nvPicPr>` +
		`<pic:blipFill><a:blip xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" r:embed="` + id + `"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>` +
		`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext ` + size + `/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr>` +
		`</pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing><w:t xml:space="preserve">`
}

// plain writes a paragraph, with other words where they changed. What is in a text box inside of it is
// a part of the document like any other.
func (f *filler) plain(n *node, s scope, changed map[*node]string) {
	if text, has := changed[n]; has {
		f.write(text)

		return
	}
	f.write(n.open)
	for _, child := range n.children {
		if child.name == textBox {
			f.element(child, s)
		} else {
			f.plain(child, s, changed)
		}
	}
	f.write(n.shut)
}
