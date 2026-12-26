package media

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"unicode/utf16"
)

const plain = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 20"><rect width="40" height="20" fill="#123456"/></svg>`

func TestADrawingKeepsWhatDraws(t *testing.T) {
	got, err := Picture([]byte(`<?xml version="1.0"?><!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/x.dtd">
<!-- made by a program --><svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="40px" height="20px">
<style><![CDATA[.a{fill:#fff;stroke:url(#g)}]]></style>
<defs><linearGradient id="g"><stop offset="0" stop-color="rgb(1, 2, 3)"/></linearGradient></defs>
<switch><foreignObject><p>no</p></foreignObject><g><path class="a" d="M0 0L1 1"/></g></switch>
<use xlink:href="#g" transform="translate(1 2)"/><text font-family="'Open Sans'">R&amp;D &lt;1&gt;</text></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	text := string(got.Content)
	for _, want := range []string{`viewBox="0 0 40 20"`, `.a{fill:#fff;stroke:url(#g)}`, `stop-color="rgb(1, 2, 3)"`, `d="M0 0L1 1"`, `<use href="#g" transform="translate(1 2)">`, `&#39;Open Sans&#39;`, `R&amp;D &lt;1&gt;`} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is gone: %s", want, text)
		}
	}
	if strings.Contains(text, "foreignObject") || strings.Contains(text, ">no<") || got.Width != 40 || got.Height != 20 || got.Type != SVG {
		t.Errorf("got %d x %d %s", got.Width, got.Height, text)
	}
	again, err := Picture(got.Content)
	if err != nil || !bytes.Equal(again.Content, got.Content) {
		t.Errorf("cleaning it twice gives %v %s", err, again.Content)
	}
}

func TestADrawingSaysEachThingOnce(t *testing.T) {
	got, err := Picture([]byte(`<svg xmlns:x="http://www.w3.org/1999/xlink" width="4" height="2" viewBox="0 0 0 0"><use href="#a" x:href="#b"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if text := string(got.Content); strings.Count(text, "viewBox") != 1 || strings.Count(text, "href=") != 1 || !strings.Contains(text, `viewBox="0 0 4 2"`) {
		t.Errorf("got %s", text)
	}
}

func TestNothingInADrawingRunsOrCalls(t *testing.T) {
	for name, inside := range map[string]string{
		"script":             `<script>evil()</script>`,
		"script of the link": `<script href="https://evil.example"/>`,
		"script of html":     `<h:script xmlns:h="http://www.w3.org/1999/xhtml">evil()</h:script>`,
		"event":              `<rect onload="evil()" onclick="evil()"/>`,
		"event of xml":       `<rect xmlns:ev="http://www.w3.org/2001/xml-events" ev:event="evil"/>`,
		"foreign":            `<foreignObject><iframe src="https://evil.example"/></foreignObject>`,
		"foreign in a group": `<g><foreignObject><g><rect id="evil"/></g></foreignObject></g>`,
		"link":               `<a href="https://evil.example" target="evil"><rect/></a>`,
		"link that runs":     `<a xmlns:xlink="http://www.w3.org/1999/xlink" xlink:href="javascript:evil()"><rect/></a>`,
		"image":              `<image href="https://evil.example/a.png"/>`,
		"image of data":      `<image href="data:image/svg+xml,evil"/>`,
		"use of another":     `<use href="https://evil.example/a.svg#b"/>`,
		"use of data":        `<use href="data:image/svg+xml;base64,evil"/>`,
		"animation":          `<set attributeName="href" to="javascript:evil()"/><animate attributeName="onload" values="evil()"/>`,
		"color from outside": `<rect fill="url(https://evil.example/a#b)"/>`,
		"color with quotes":  `<rect fill="url( 'https://evil.example/a#b' )"/>`,
		"color not closed":   `<rect fill="url(//evil.example/a"/>`,
		"escaped name":       `<rect style="fill:u\72l(https://evil.example)"/>`,
		"comment in a style": `<rect style="fill:url/**/(https://evil.example)"/>`,
		"image set":          `<rect style="background:image-set('https://evil.example' 1x)"/>`,
		"import":             `<style>@import 'https://evil.example';</style>`,
		"font":               `<style>@font-face{font-family:a;src:url(https://evil.example)}</style>`,
		"style in parts":     `<style>.a{fill:url<![CDATA[(https://evil.example)]]>}</style>`,
		"style with comment": `<style>.a{fill:url<!-- -->(https://evil.example)}</style>`,
		"style with element": `<style>.a{fill:url<g/>(https://evil.example)}</style>`,
		"html in a style":    `<style>&lt;/style&gt;&lt;script&gt;evil()&lt;/script&gt;</style>`,
		"program":            `<?xml-stylesheet href="https://evil.example"?>`,
		"handler":            `<handler type="application/ecmascript">evil()</handler>`,
	} {
		got, err := Picture([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1">` + inside + `</svg>`))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if strings.Contains(string(got.Content), "evil") {
			t.Errorf("%s: got %s", name, got.Content)
		}
	}
}

func TestWhatIsNotAPictureStaysOut(t *testing.T) {
	uses := strings.Repeat(`<use href="#a"/>`, maxUses+1)
	for name, content := range map[string]string{
		"nothing": "", "text": "hello", "html": "<!doctype html><html><body><svg></svg></body></html>", "gif": "GIF89a......",
		"half a png": "\x89PNG\r\n\x1a\nabc", "half a jpeg": "\xff\xd8\xff\xe0abc", "half a drawing": `<svg viewBox="0 0 1 1"><g>`,
		"entities":          `<!DOCTYPE svg [<!ENTITY a "aaaa"><!ENTITY b "&a;&a;">]><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><text>&b;</text></svg>`,
		"another namespace": `<svg xmlns="http://www.w3.org/1999/xhtml" viewBox="0 0 1 1"/>`, "no size": `<svg xmlns="http://www.w3.org/2000/svg"/>`,
		"deep":     `<svg viewBox="0 0 1 1">` + strings.Repeat("<g>", maxDepth) + strings.Repeat("</g>", maxDepth) + `</svg>`,
		"many":     `<svg viewBox="0 0 1 1">` + strings.Repeat("<g/>", maxElements) + `</svg>`,
		"multiply": `<svg viewBox="0 0 1 1">` + uses + `</svg>`,
	} {
		if got, err := Picture([]byte(content)); err == nil {
			t.Errorf("%s came in as %s", name, got.Type)
		}
	}
}

func TestAPhotoSaysNothingOfWhereItWasTaken(t *testing.T) {
	photo := image.NewRGBA(image.Rect(0, 0, 30, 10))
	photo.Set(3, 3, color.RGBA{200, 10, 10, 255})
	var asJPEG, asPNG bytes.Buffer
	if jpeg.Encode(&asJPEG, photo, nil) != nil || png.Encode(&asPNG, photo) != nil {
		t.Fatal("no pictures")
	}
	place := "GPS -23.5505 -46.6333"
	exif := append([]byte{0xff, 0xe1, 0, byte(len(place) + 2)}, place...)
	jpegs := append(append(append([]byte{}, asJPEG.Bytes()[:2]...), exif...), asJPEG.Bytes()[2:]...)
	chunk := append([]byte("tEXt"), place...)
	written := binary.BigEndian.AppendUint32(append(binary.BigEndian.AppendUint32(nil, uint32(len(place))), chunk...), crc32.ChecksumIEEE(chunk))
	pngs := append(append(append([]byte{}, asPNG.Bytes()[:33]...), written...), asPNG.Bytes()[33:]...)
	for kind, content := range map[string][]byte{JPEG: append(jpegs, "<script>evil()</script>"...), PNG: append(pngs, "<script>evil()</script>"...)} {
		got, err := Picture(content)
		if err != nil {
			t.Errorf("%s: %v", kind, err)
			continue
		}
		if got.Type != kind || got.Width != 30 || got.Height != 10 || bytes.Contains(got.Content, []byte("GPS")) || bytes.Contains(got.Content, []byte("evil")) {
			t.Errorf("got %s of %d x %d with %q", got.Type, got.Width, got.Height, got.Content)
		}
	}
}

func TestASmallFileDoesNotFillTheMemory(t *testing.T) {
	var small bytes.Buffer
	if err := png.Encode(&small, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	content := small.Bytes()
	binary.BigEndian.PutUint32(content[16:], 50_000)
	binary.BigEndian.PutUint32(content[20:], 50_000)
	binary.BigEndian.PutUint32(content[29:], crc32.ChecksumIEEE(content[12:29]))
	if _, err := Picture(content); err == nil || !strings.Contains(err.Error(), "too many pixels") {
		t.Errorf("got %v", err)
	}
}

// font has only the tables that are looked at.
func font(start, name string) []byte {
	var text []byte
	for _, unit := range utf16.Encode([]rune(name)) {
		text = binary.BigEndian.AppendUint16(text, unit)
	}
	names := []byte{0, 0, 0, 1, 0, 18, 0, 3, 0, 1, 4, 9, 0, 1, 0, byte(len(text)), 0, 0}
	tables := map[string][]byte{"cmap": {1}, "head": {1}, "hhea": {1}, "hmtx": {1}, "maxp": {1}, "name": append(names, text...)}
	content := append([]byte(start), 0, byte(len(tables)), 0, 0, 0, 0, 0, 0)
	at := 12 + 16*len(tables)
	var body []byte
	for tag, table := range tables {
		content = append(content, tag...)
		content = append(content, 0, 0, 0, 0)
		content = binary.BigEndian.AppendUint32(content, uint32(at+len(body)))
		content = binary.BigEndian.AppendUint32(content, uint32(len(table)))
		body = append(body, table...)
	}

	return append(content, body...)
}

func TestAFontIsKnownByWhatItIs(t *testing.T) {
	for start, kind := range map[string]string{"\x00\x01\x00\x00": TTF, "OTTO": OTF} {
		got, err := Font(font(start, "Açaí Sans"))
		if err != nil || got.Type != kind || got.Name != "Açaí Sans" {
			t.Errorf("got %+v %v", got, err)
		}
	}
	whole := font("OTTO", "A")
	for name, content := range map[string][]byte{
		"nothing": nil, "a drawing": []byte(plain), "woff": []byte("wOF2aaaaaaaaaaaaaaaaaaaa"), "the start": whole[:40], "all but the end": whole[:len(whole)-1], "no name": font("OTTO", ""),
	} {
		if _, err := Font(content); err == nil {
			t.Errorf("%s came in", name)
		}
	}
}

func FuzzPicture(f *testing.F) {
	f.Add([]byte(plain))
	f.Add([]byte(`<svg viewBox="0 0 1 1"><style>.a{fill:url(#b)}</style><use href="#c"/></svg>`))
	f.Fuzz(func(t *testing.T, content []byte) {
		got, err := Picture(content)
		if err != nil || got.Type != SVG {
			return
		}
		again, err := Picture(got.Content)
		if err != nil {
			t.Fatalf("what came out does not come in: %v %q", err, got.Content)
		}
		if bytes.Contains(bytes.ToLower(again.Content), []byte("<script")) {
			t.Fatalf("got %q", again.Content)
		}
	})
}
