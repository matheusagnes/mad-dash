package lakes

import "testing"

// SmallParts makes a table of a test take several parts.
func SmallParts(t testing.TB, rows, page int) {
	oldRows, oldPage := partRows, pageRows
	partRows, pageRows = int64(rows), page
	t.Cleanup(func() { partRows, pageRows = oldRows, oldPage })
}
