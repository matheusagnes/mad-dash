package document

import (
	"slices"
	"strconv"
	"strings"

	"app/engine/paper"
)

// Labels are sheets of them, or a roll with one after the other. Sizes are in millimeters.
type Labels struct {
	Paper   string  `json:"paper"` // a4, letter, or roll: a page for each label
	Columns int     `json:"columns"`
	Rows    int     `json:"rows"`
	Width   float64 `json:"width"`
	Height  float64 `json:"height"`
	Top     float64 `json:"top"`
	Left    float64 `json:"left"`
	GapX    float64 `json:"gapX"`
	GapY    float64 `json:"gapY"`
	Size    float64 `json:"size"` // of the letters, in points
	Center  bool    `json:"center"`
	Border  bool    `json:"border"` // a line to cut
	// Lines have places, as {{Name}}, and the first one is in bold.
	Lines []string `json:"lines"`
	Code  Code     `json:"code,omitzero"`
	Of    string   `json:"of,omitzero"` // the column that the code has
	// Copies is the column that says how many of each one.
	Copies string `json:"copies,omitzero"`
}

const (
	Roll       = "roll"
	mostLines  = 8
	mostLabels = 5000
)

// papers are their sizes.
var papers = map[string][2]float64{"a4": {210, 297}, "letter": {215.9, 279.4}}

// Validate says what is wrong with the measures.
func (l *Labels) Validate() error {
	if l.Paper == Roll {
		l.Columns, l.Rows, l.Top, l.Left, l.GapX, l.GapY = 1, 1, 0, 0, 0, 0
	}
	page, isSheet := papers[l.Paper]
	between := func(value, least, most float64) bool { return value >= least && value <= most }
	switch {
	case !isSheet && l.Paper != Roll:
		return refuse("paper")
	case l.Columns < 1 || l.Rows < 1 || l.Columns > 20 || l.Rows > 60 || !between(l.Width, 10, 300) || !between(l.Height, 5, 300):
		return refuse("size")
	case !between(l.Top, 0, 300) || !between(l.Left, 0, 300) || !between(l.GapX, 0, 100) || !between(l.GapY, 0, 100) || !between(l.Size, 4, 72):
		return refuse("size")
	case isSheet && (l.Left+spread(l.Columns, l.Width, l.GapX) > page[0]+0.5 || l.Top+spread(l.Rows, l.Height, l.GapY) > page[1]+0.5):
		return refuse("does_not_fit")
	case len(l.Lines) > mostLines || slices.ContainsFunc(l.Lines, func(line string) bool { return len(line) > 500 }):
		return refuse("lines")
	case l.Code != "" && !slices.Contains(Codes, l.Code) || (l.Code == "") != (l.Of == ""):
		return refuse("code")
	case l.Code == "" && strings.TrimSpace(strings.Join(l.Lines, "")) == "":
		return refuse("blank")
	}

	return nil
}

func spread(count int, size, gap float64) float64 {
	return float64(count)*size + float64(count-1)*gap
}

// Check says which places the table cannot fill.
func (l *Labels) Check(columns []string) error {
	var unknown []string
	for _, name := range []string{l.Of, l.Copies} {
		if name != "" && find(columns, name) < 0 {
			unknown = append(unknown, name)
		}
	}
	if err := refuseUnknown(unknown); err != nil {
		return err
	}

	return check(strings.Join(l.Lines, "\n"), columns)
}

// Fill gives one label for each row, or as many as the row asks for.
func (l *Labels) Fill(table Table) (*paper.Labels, error) {
	if err := l.Check(table.Columns); err != nil {
		return nil, err
	}
	sheet := &paper.Labels{
		Title: table.Title, Paper: map[string]string{"a4": "a4", "letter": "us-letter"}[l.Paper], Columns: l.Columns, Rows: l.Rows, Width: l.Width, Height: l.Height,
		Top: l.Top, Left: l.Left, GapX: l.GapX, GapY: l.GapY, Size: l.Size, Center: l.Center, Border: l.Border, Wide: l.Code == Bar,
	}
	for i, row := range table.Rows {
		s := scope{&table, table.Rows[i : i+1], i + 1}
		copies := 1
		if l.Copies != "" {
			copies = 0
			switch value := s.cell(table.Columns[find(table.Columns, l.Copies)]).Value.(type) {
			case int64:
				copies = int(min(max(value, 0), mostLabels+1))
			case float64:
				copies = int(min(max(value, 0), mostLabels+1))
			case string:
				copies, _ = strconv.Atoi(strings.TrimSpace(value))
			}
		}
		if len(sheet.Labels)+copies > mostLabels {
			return nil, ErrTooLarge
		}
		if copies < 1 {
			continue
		}
		one := paper.Label{}
		for _, line := range l.Lines {
			if said := strings.TrimSpace(s.fill(line)); said != "" {
				one.Lines = append(one.Lines, said)
			}
		}
		if l.Code != "" {
			value := row[find(table.Columns, l.Of)].String()
			drawing, ok := l.Code.SVG(value)
			if one.Code = drawing; !ok && value != "" {
				one.Lines = append(one.Lines, value)
			}
		}
		sheet.Labels = append(sheet.Labels, slices.Repeat([]paper.Label{one}, copies)...)
	}

	return sheet, nil
}
