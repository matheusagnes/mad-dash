package media

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	svgSpace   = "http://www.w3.org/2000/svg"
	xlinkSpace = "http://www.w3.org/1999/xlink"

	maxElements = 10_000
	maxDepth    = 64
	// Each use of something that has two uses doubles what the browser draws.
	maxUses = 16
)

// Only what draws. There is no script, animation, link, foreignObject or image, which would
// bring something else in.
var elements = strings.Fields(`svg g defs symbol use title desc path rect circle ellipse line polyline polygon text tspan
	linearGradient radialGradient stop clipPath mask pattern style`)

var attributes = strings.Fields(`id class style transform d x y x1 y1 x2 y2 cx cy r rx ry fx fy fr dx dy width height points
	viewBox preserveAspectRatio version offset gradientUnits gradientTransform spreadMethod patternUnits patternContentUnits patternTransform
	clipPathUnits maskUnits maskContentUnits fill fill-opacity fill-rule stroke stroke-width stroke-opacity stroke-linecap stroke-linejoin
	stroke-miterlimit stroke-dasharray stroke-dashoffset opacity color stop-color stop-opacity clip-path clip-rule mask display visibility
	font-family font-size font-style font-weight letter-spacing word-spacing text-anchor dominant-baseline paint-order vector-effect
	mix-blend-mode isolation shape-rendering text-rendering rotate textLength lengthAdjust pathLength`)

var (
	calls    = regexp.MustCompile(`([a-zA-Z-]*)\s*\(\s*([^)]*)`)
	internal = regexp.MustCompile(`\A["']?#[A-Za-z_][\w.-]*["']?\s*\z`)
	harmless = []string{
		"rgb", "rgba", "hsl", "hsla", "matrix", "translate", "translatex", "translatey", "scale", "scalex", "scaley", "rotate",
		"skewx", "skewy", "calc", "var",
	}
)

// safe tells whether a value, or a style, only speaks of the drawing itself. A browser reads
// more forms than this knows, so what could be one of them is refused.
func safe(value string) bool {
	if strings.ContainsAny(value, "\\@<") || strings.Contains(value, "/*") {
		return false
	}
	for _, call := range calls.FindAllStringSubmatch(value, -1) {
		name := strings.ToLower(call[1])
		if name == "url" {
			if !internal.MatchString(call[2]) {
				return false
			}
		} else if name != "" && !slices.Contains(harmless, name) {
			return false
		}
	}
	lower := strings.ToLower(value)

	return !strings.Contains(lower, "javascript") && !strings.Contains(lower, "expression") && !strings.Contains(lower, "data:")
}

// drawing writes an SVG again with only what is in the lists.
func drawing(content []byte) (*File, error) {
	broken := refuse("broken", "The drawing cannot be read.")
	reader := xml.NewDecoder(bytes.NewReader(content))
	var out bytes.Buffer
	var box [4]float64
	var width, height float64
	depth, count, uses, skipped := 0, 0, 0, 0
	inStyle := false
	var style strings.Builder
	for {
		token, err := reader.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, broken // also an entity of its own, which is how a small file grows
		}
		switch token := token.(type) {
		case xml.StartElement:
			if depth++; depth > maxDepth {
				return nil, refuse("complex", "The drawing is too complex.")
			}
			if count++; count > maxElements {
				return nil, refuse("complex", "The drawing is too complex.")
			}
			first := count == 1
			if first && (token.Name.Local != "svg" || token.Name.Space != svgSpace && token.Name.Space != "") {
				return nil, refuse("type", "The file is not a PNG, a JPEG or an SVG.")
			}
			name := group(token.Name.Local)
			known := !inStyle && slices.Contains(elements, name) && (token.Name.Space == svgSpace || token.Name.Space == "")
			if skipped > 0 || !known {
				skipped++
				continue
			}
			if name == "use" {
				if uses++; uses > maxUses {
					return nil, refuse("complex", "The drawing is too complex.")
				}
			}
			inStyle = name == "style"
			out.WriteString("<" + name)
			if first {
				out.WriteString(` xmlns="` + svgSpace + `"`)
				width, height, box = measures(token.Attr)
				if box[2] <= 0 || box[3] <= 0 {
					if width <= 0 || height <= 0 {
						return nil, refuse("size", "The drawing says no size: it needs a viewBox.")
					}
					out.WriteString(` viewBox="0 0 ` + number(width) + ` ` + number(height) + `"`)
				}
			}
			var written []string // twice the same one, as href and xlink:href are, is no XML
			if first && (box[2] <= 0 || box[3] <= 0) {
				written = append(written, "viewBox")
			}
			for _, a := range token.Attr {
				name, value := a.Name.Local, a.Value
				if slices.Contains(written, name) {
					continue
				}
				if name == "href" && (a.Name.Space == "" || a.Name.Space == xlinkSpace) {
					if !strings.HasPrefix(value, "#") || !internal.MatchString(value) {
						continue
					}
				} else if a.Name.Space != "" || !slices.Contains(attributes, name) || !safe(value) {
					continue
				}
				written = append(written, name)
				out.WriteString(" " + name + `="`)
				_ = xml.EscapeText(&out, []byte(value)) // a buffer never fails
				out.WriteString(`"`)
			}
			out.WriteString(">")
		case xml.EndElement:
			depth--
			if skipped > 0 {
				skipped--
				continue
			}
			// It is looked at whole: a comment in the middle would hide what its parts make.
			if inStyle && safe(style.String()) {
				_ = xml.EscapeText(&out, []byte(style.String()))
			}
			inStyle = false
			style.Reset()
			out.WriteString("</" + group(token.Name.Local) + ">")
		case xml.CharData:
			if skipped > 0 || depth == 0 {
				continue
			}
			if inStyle {
				style.Write(token)
			} else {
				_ = xml.EscapeText(&out, token)
			}
		}
	}
	if count == 0 || depth != 0 {
		return nil, broken
	}
	if box[2] > 0 && box[3] > 0 {
		width, height = box[2], box[3]
	}

	return &File{Type: SVG, Width: pixels(width), Height: pixels(height), Content: out.Bytes()}, nil
}

// group keeps what is inside of a link, or of the ways to draw something, without the rest.
func group(name string) string {
	if name == "a" || name == "switch" {
		return "g"
	}

	return name
}

func measures(attrs []xml.Attr) (width, height float64, box [4]float64) {
	for _, a := range attrs {
		if a.Name.Space != "" {
			continue
		}
		switch a.Name.Local {
		case "width":
			width = length(a.Value)
		case "height":
			height = length(a.Value)
		case "viewBox":
			if parts := strings.FieldsFunc(a.Value, func(r rune) bool { return r == ',' || r <= ' ' }); len(parts) == 4 {
				for i, part := range parts {
					box[i] = length(part)
				}
			}
		}
	}

	return width, height, box
}

// length is zero for what depends on something else, as 100% does.
func length(text string) float64 {
	n, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(text), "px"), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}

	return n
}

func number(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

func pixels(n float64) int { return int(min(max(math.Round(n), 1), maxSide)) }
