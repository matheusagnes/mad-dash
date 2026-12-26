package document

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
)

// signatures are how the files of pictures begin. Programs look at that and not at the name, so a
// drawing with the name of a photo would be read as a drawing.
var signatures = [][]byte{
	[]byte("\x89PNG\r\n\x1a\n"), {0xff, 0xd8, 0xff}, []byte("GIF8"), []byte("BM"), []byte("II*\x00"), []byte("MM\x00*"),
	{1, 0, 0, 0}, {0xd7, 0xcd, 0xc6, 0x9a}, {1, 0, 9, 0}, {2, 0, 9, 0}, // EMF, and three kinds of WMF
}

func isPicture(name string, content []byte) bool {
	if strings.HasSuffix(strings.ToLower(name), ".svg") {
		return isDrawing(content)
	}

	return slices.ContainsFunc(signatures, func(signature []byte) bool { return bytes.HasPrefix(content, signature) })
}

var (
	// inside is where a drawing may point to: itself, and a photo written in it.
	inside = regexp.MustCompile(`(?i)^\s*(#|data:image/(png|jpe?g|gif);)`)
	// A style may write any letter as its number, after a slash.
	loads = regexp.MustCompile(`(?i)@import|\\|url\(\s*["']?\s*([^#"'\s]|$)|image-set|image\(`)
)

// isDrawing tells whether a file is an SVG that runs nothing and looks for nothing outside of it, which
// a program that makes a PDF would do from the network of the server.
func isDrawing(content []byte) bool {
	tree, err := parse(content)
	if err != nil {
		return false
	}

	return tree.every(func(n *node) error {
		_, local, prefixed := strings.Cut(n.name, ":")
		if !prefixed {
			local = n.name
		}
		if slices.Contains([]string{"script", "foreignobject", "handler", "listener"}, strings.ToLower(local)) ||
			strings.HasPrefix(n.open, "<?") && !strings.HasPrefix(n.open, "<?xml ") || loads.MatchString(n.text) {
			return refuse("foreign_part")
		}
		for _, one := range n.attributes {
			switch name := strings.ToLower(one.Name.Local); {
			case name == "href" && !inside.MatchString(one.Value),
				name == "src", name == "base", strings.HasPrefix(name, "on"),
				name == "attributename" && strings.HasSuffix(strings.ToLower(strings.TrimSpace(one.Value)), "href"),
				one.Name.Space != "xmlns" && name != "xmlns" && loads.MatchString(one.Value):
				return refuse("foreign_part")
			}
		}

		return nil
	}) == nil && slices.ContainsFunc(tree.children, func(n *node) bool { return n.name == "svg" || strings.HasSuffix(n.name, ":svg") })
}
