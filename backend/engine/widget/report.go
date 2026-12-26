package widget

import (
	"regexp"
	"slices"
)

// Report is how a table goes on pages: its groups, one inside of the other, and the paper.
type Report struct {
	Groups    []ReportGroup `json:"groups"`
	Paper     Paper         `json:"paper,omitzero"`     // A4 when nobody chose
	Landscape *bool         `json:"landscape,omitzero"` // nil for what fits the columns
	Size      int           `json:"size,omitzero"`      // of the letters
	Accent    string        `json:"accent,omitzero"`    // #rrggbb
	Stripes   bool          `json:"stripes,omitzero"`
	// Letterhead is the ULID of one that the organization shares. What the report has of its own
	// comes before it.
	Letterhead string       `json:"letterhead,omitzero"`
	Header     *ReportBand  `json:"header,omitzero"`
	Footer     *ReportBand  `json:"footer,omitzero"`
	Cover      *ReportCover `json:"cover,omitzero"`
}

// ReportGroup keeps together the rows with the same value of a column.
type ReportGroup struct {
	Col string `json:"col"`
	// NoTotal is for a level that is only a heading.
	NoTotal bool `json:"noTotal,omitzero"`
	Break   bool `json:"break,omitzero"` // each one begins a page
}

// ReportBand is what is at the top or at the bottom of each page. In its texts {title}, {date},
// {organization}, {page} and {pages} are filled in.
type ReportBand struct {
	Left   string `json:"left,omitzero"`
	Center string `json:"center,omitzero"`
	Right  string `json:"right,omitzero"`
}

type ReportCover struct {
	Title    string `json:"title,omitzero"` // the name of the widget when it is empty
	Subtitle string `json:"subtitle,omitzero"`
	Text     string `json:"text,omitzero"`
}

type Paper string

// Papers are the ones that a report may have.
var Papers = []Paper{"a4", "a3", "letter", "legal"}

const (
	maxLevels    = 4
	leastLetters = 6
	mostLetters  = 14
	maxBand      = 200
)

var (
	hex  = regexp.MustCompile(`\A#[0-9a-fA-F]{6}\z`)
	ulid = regexp.MustCompile(`\A[0-9A-Za-z]{26}\z`)
)

func (n node) report() *Report {
	if !n.object("must be an object.") {
		return nil
	}
	report := &Report{
		Groups: []ReportGroup{}, Paper: choice(n.at("paper"), "", Papers...), Stripes: n.at("stripes").flag(),
		Header: n.at("header").band(), Footer: n.at("footer").band(),
	}
	if size := n.at("size"); size.given() {
		report.Size = size.whole(leastLetters, mostLetters, "must be a whole number between 6 and 14.")
	}
	if accent := n.at("accent"); accent.given() {
		if report.Accent = accent.text("must be a color, such as #1d4ed8."); report.Accent != "" && !hex.MatchString(report.Accent) {
			accent.refuse("must be a color, such as #1d4ed8.")
		}
	}
	if letterhead := n.at("letterhead"); letterhead.given() {
		if report.Letterhead = letterhead.text("must be a letterhead."); report.Letterhead != "" && !ulid.MatchString(report.Letterhead) {
			letterhead.refuse("must be a letterhead.")
		}
	}
	if landscape := n.at("landscape"); landscape.given() {
		report.Landscape = new(landscape.flag())
	}
	if cover := n.at("cover"); cover.object("must be an object.") {
		report.Cover = &ReportCover{cover.at("title").within(maxBand), cover.at("subtitle").within(maxBand), cover.at("text").words()}
	}
	groups := n.at("groups")
	for _, group := range groups.items("must be a list of groups.") {
		if !group.isObject() {
			group.refuse("must be an object.")
		}
		report.Groups = append(report.Groups, ReportGroup{
			Col: group.at("col").column(), NoTotal: group.at("noTotal").flag(), Break: group.at("break").flag(),
		})
	}
	if len(report.Groups) > maxLevels {
		groups.refuse("must have at most 4 levels.")
	}

	return report
}

func (n node) band() *ReportBand {
	if !n.object("must be an object.") {
		return nil
	}

	return &ReportBand{n.at("left").within(maxBand), n.at("center").within(maxBand), n.at("right").within(maxBand)}
}

func (n node) within(most int) string {
	text := n.words()
	if len([]rune(text)) > most {
		n.refuse("is too long.")
	}

	return text
}

// checkReport is about what the groups are: columns of the question, each of them once.
func (s *Spec) checkReport(at node) {
	report := s.Display.Report
	switch {
	case report == nil:
		return
	case s.Display.Type != Table:
		at.refuse("is only for a table.", "reason", "report_table")

		return
	case len(report.Groups) > 0 && s.Kind != Model:
		at.at("groups").refuse("need an analysis of a model.", "reason", "report_groups")

		return
	}
	known := s.dimensions()
	seen := []string{}
	for i, group := range at.at("groups").items("") {
		if name := report.Groups[i].Col; !slices.Contains(known, name) || slices.Contains(seen, name) {
			group.at("col").refuse("must be a group of the analysis, and only once.", "reason", "report_groups")
		} else {
			seen = append(seen, name)
		}
	}
	if len(seen) > 0 && len(seen) == len(known) {
		at.at("groups").refuse("must leave a group of the analysis for the rows.", "reason", "report_rows")
	}
}
