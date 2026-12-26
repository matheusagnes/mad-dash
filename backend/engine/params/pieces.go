package params

import (
	"strings"

	"app/engine/failure"
	"app/engine/sqltext"
)

// Pieces takes out of the SQL each [[ piece ]] where some :name has no value, and leaves the
// others without their brackets. An array of arrays, as in [[1, 2], [3]], has no :name and
// stays as it is.
func Pieces(sql, engine string, given func(name string) bool) (string, error) {
	if !strings.Contains(sql, "[[") {
		return sql, nil
	}
	// Where [name] is a quoted name, the whole piece would be one.
	read, err := sqltext.Dialects(engine)[0].WithoutBrackets().Split(sql)
	if err != nil {
		return "", err
	}

	var out strings.Builder
	written := 0 // of sql, in out
	open, inside, names, keep := -1, false, 0, true
	offset := 0
	for _, part := range read {
		start, end := offset, offset+len(part.Text)
		offset = end
		if part.Kind != sqltext.Code {
			continue
		}
		for i := start; i < end; i++ {
			switch rest := sql[i:end]; {
			case strings.HasPrefix(rest, "[["):
				if open < 0 {
					open, inside, names, keep = i, false, 0, true
				} else {
					inside = true
				}
				i++
			case strings.HasPrefix(rest, "]]") && open >= 0:
				for strings.HasPrefix(sql[i+2:end], "]") { // of an array that ends the piece
					i++
				}
				if names > 0 {
					if inside {
						return "", badPiece("An optional piece cannot be inside another one.")
					}
					out.WriteString(sql[written:open] + " ")
					if keep {
						out.WriteString(sql[open+2:i] + " ")
					}
					written = i + 2
				}
				open = -1
				i++
			case open >= 0:
				if name := nameAt(sql, i, end); name != "" {
					names++
					keep = keep && given(name)
					i += len(name)
				}
			}
		}
	}
	if open >= 0 && names > 0 {
		return "", badPiece("An optional piece that starts with [[ has no ]] to end it.")
	}

	return out.String() + sql[written:], nil
}

func badPiece(message string) error {
	return failure.New(failure.SQLForbidden, message, failure.Details("reason", "optional_piece"))
}
