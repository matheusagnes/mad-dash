package sqltext

import (
	"fmt"
	"strings"
)

// TrimSemicolon takes the semicolon that ends the statement away, with the comments
// after it, so that the statement can go inside another one.
func TrimSemicolon(sql, engine string) (string, error) {
	pieces, err := Split(sql, engine)
	if err != nil {
		return "", err
	}
	end := len(sql)
	for i := len(pieces) - 1; i >= 0; i-- {
		piece := pieces[i]
		end -= len(piece.Text)
		code := strings.TrimSpace(piece.Text)
		if piece.Kind == Comment || piece.Kind == Code && code == "" {
			continue
		}
		if piece.Kind == Code && strings.HasSuffix(code, ";") {
			sql = sql[:end+strings.LastIndexByte(piece.Text, ';')]
		}
		break
	}

	return strings.TrimRight(sql, " \t\r\n"), nil
}

// Limited makes the statement return at most one row more than limit: that row tells
// that there was more.
func Limited(sql, engine string, limit int) (string, error) {
	inner, err := TrimSemicolon(strings.TrimSpace(sql), engine)
	if err != nil {
		return "", err
	}
	rows := max(1, limit) + 1
	// The line break ends a comment on the last line.
	if engine == "sqlsrv" {
		return fmt.Sprintf("SELECT TOP (%d) * FROM (%s\n) AS __md", rows, inner), nil
	}

	return fmt.Sprintf("SELECT * FROM (%s\n) AS __md LIMIT %d", inner, rows), nil
}
