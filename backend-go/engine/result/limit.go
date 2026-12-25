package result

import "unicode/utf8"

// Truncate drops the rows over the limit, and tells whether there were any.
func Truncate(rows [][]any, limit int) ([][]any, bool) {
	if len(rows) <= limit {
		return rows, false
	}

	return rows[:limit], true
}

// CapCells cuts in place the cells longer than size bytes, and tells whether there were
// any. A character is never cut in half.
func CapCells(rows [][]any, size int) bool {
	size = max(1, size)
	capped := false
	for _, row := range rows {
		for i, value := range row {
			switch value := value.(type) {
			case string:
				if len(value) > size {
					end := size
					for end > 0 && !utf8.RuneStart(value[end]) {
						end--
					}
					row[i], capped = value[:end], true
				}
			case Binary:
				if len(value) > size {
					row[i], capped = value[:size], true
				}
			}
		}
	}

	return capped
}
