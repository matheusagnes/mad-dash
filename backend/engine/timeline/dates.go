package timeline

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"app/engine/timezone"
)

// ParseDate reads when something happened: a whole day, a time on the clock of the zone,
// or a moment with its own offset. A whole day is a date and not a moment: it is the same
// one in every zone, and comes as its midnight in UTC.
func ParseDate(text string, zone *time.Location) (at time.Time, allDay, ok bool) {
	text = strings.Replace(strings.ToUpper(strings.TrimSpace(text)), " ", "T", 1)
	for _, layout := range []string{"2006-01-02T15:04Z07:00", "2006-01-02T15:04Z0700", "2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05Z0700"} {
		if at, err := time.Parse(layout, text); err == nil {
			return at.UTC(), false, plausible(at)
		}
	}
	for _, layout := range []string{time.DateOnly, "2006-01-02T15:04", "2006-01-02T15:04:05"} {
		clock, err := time.Parse(layout, text)
		if err != nil {
			continue
		}
		if layout == time.DateOnly {
			return clock, true, plausible(clock)
		}
		at, err := timezone.Start(zone.String(), clock)

		return at, false, err == nil && plausible(clock)
	}

	return time.Time{}, false, false
}

// Row is one line of a list of events.
type Row struct {
	Title       string
	Description string
	At          time.Time
	AllDay      bool
}

type Skipped struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// Refusal is why a whole list cannot be read.
type Refusal struct {
	Reason string   `json:"reason"`
	Header []string `json:"header,omitzero"`
	Rows   int      `json:"rows,omitzero"`
	Max    int      `json:"max,omitzero"`
}

func (r *Refusal) Error() string {
	switch r.Reason {
	case "empty":
		return "The CSV is empty."
	case "missing_columns":
		return "The CSV needs a date column and a title column."
	case "too_many_rows":
		return fmt.Sprintf("A single import may carry at most %d rows.", r.Max)
	}

	return "The CSV cannot be read."
}

var (
	dates        = []string{"date", "data", "fecha", "when", "quando", "quand", "at", "timestamp"}
	titles       = []string{"title", "titulo", "título", "name", "nome", "nom", "titre", "event", "evento", "événement", "evenement"}
	descriptions = []string{"description", "descricao", "descrição", "descripcion", "descripción", "notes", "notas"}

	dayFirst = regexp.MustCompile(`^(\d{2})/(\d{2})/(\d{4})$`)
)

// ReadCSV reads events out of a spreadsheet, whose first line names the columns. What it
// could not understand comes with the line it is in.
func ReadCSV(text string, zone *time.Location, most int) ([]Row, []Skipped, error) {
	text = strings.TrimPrefix(text, "\ufeff")
	if strings.TrimSpace(text) == "" {
		return nil, nil, &Refusal{Reason: "empty"}
	}
	reader := csv.NewReader(strings.NewReader(text))
	reader.FieldsPerRecord, reader.LazyQuotes = -1, true
	if first, _, _ := strings.Cut(strings.TrimSpace(text), "\n"); strings.Count(first, ";") > strings.Count(first, ",") {
		reader.Comma = ';'
	}
	header, err := reader.Read()
	if err != nil {
		return nil, nil, &Refusal{Reason: "unreadable"}
	}
	for i, name := range header {
		header[i] = strings.ToLower(strings.Trim(name, " \t\"'"))
	}
	column := func(names []string) int {
		return slices.IndexFunc(header, func(name string) bool { return slices.Contains(names, name) })
	}
	date, title, description := column(dates), column(titles), column(descriptions)
	if date < 0 || title < 0 {
		return nil, nil, &Refusal{Reason: "missing_columns", Header: header}
	}

	var rows []Row
	skipped := []Skipped{}
	for count := 0; ; {
		cells, err := reader.Read()
		if errors.Is(err, io.EOF) {
			if count > most {
				return nil, nil, &Refusal{Reason: "too_many_rows", Rows: count, Max: most}
			}

			return rows, skipped, nil
		}
		if err != nil {
			return nil, nil, &Refusal{Reason: "unreadable"}
		}
		cell := func(column, longest int) string {
			if column < 0 || column >= len(cells) {
				return ""
			}
			text := []rune(strings.TrimSpace(cells[column]))

			return strings.TrimSpace(string(text[:min(len(text), longest)]))
		}
		line, _ := reader.FieldPos(0)
		row := Row{Title: cell(title, 255), Description: cell(description, 1000)}
		written := dayFirst.ReplaceAllString(cell(date, 64), "$3-$2-$1")
		if row.Title == "" && written == "" {
			continue
		}
		count++
		if row.Title == "" {
			skipped = append(skipped, Skipped{line, "title_missing"})

			continue
		}
		var ok bool
		if row.At, row.AllDay, ok = ParseDate(written, zone); !ok {
			skipped = append(skipped, Skipped{line, "date_invalid"})

			continue
		}
		rows = append(rows, row)
	}
}
