package tools

import (
	"embed"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/template"

	"app/engine/cells"
	"app/engine/dashboard"
	"app/engine/live"
	"app/engine/model"
	"app/engine/widget"
)

//go:embed reference
var files embed.FS

var pages = template.Must(template.ParseFS(files, "reference/*.md"))

// Reference is a document that an agent reads before it writes one of ours. The lists in
// it come from the code that checks them.
type Reference struct{ Name, Description string }

func (r Reference) URI() string { return "mad-dash://reference/" + r.Name }

var References = []Reference{
	{"widget-spec", "How to write the spec of a widget: kinds, types of chart, columns and style."},
	{"dashboard-layout", "The layout of a dashboard: tabs, grid, notes, the style of a card, filters and documents."},
	{"content-files", "The content as YAML files: which ones there are and what each one has."},
	{"errors", "The errors a tool may return, and what to do about each one."},
	{"embed", "How to put a dashboard inside another product, with each customer seeing only their rows."},
}

func (r Reference) Text() string {
	return written(r.Name, map[string]any{
		"Kinds": joined([]widget.Kind{widget.SQL, widget.Model, widget.Pivot}), "Types": joined(widget.Types),
		"Ops": joined(model.FilterOps), "MetricOps": joined(model.MetricOps), "Icons": joined(dashboard.Icons),
		"FilterTypes": joined([]dashboard.FilterType{
			dashboard.Text, dashboard.Number, dashboard.Date, dashboard.DateRange, dashboard.Select, dashboard.Boolean, dashboard.Period,
			dashboard.Location, dashboard.ID,
		}),
		"MaxItems": dashboard.MaxItems, "MaxTabs": dashboard.MaxTabs, "MaxFilters": dashboard.MaxFilters, "MaxNote": dashboard.MaxNote,
		"MaxColumns": cells.MaxColumns, "MaxRows": cells.MaxRows, "MaxSheets": cells.MaxSheets, "Formulas": strings.Join(cells.Functions(), ", "),
		"Quotes":   `"` + strings.Join(slices.Sorted(maps.Keys(live.Quotes)), `", "`) + `"`,
		"MaxParts": dashboard.MaxParts, "MaxPassage": dashboard.MaxPassage, "MaxFigures": dashboard.MaxFigures,
	})
}

// ChartURI is of the page that shows a card inside the client, for the ones that have MCP Apps.
const ChartURI = "ui://mad-dash/chart"

//go:embed reference/chart.html
var ChartPage string

// Instructions are for an agent that has just arrived.
func Instructions() string { return written("instructions", nil) }

// BuildDashboard is what a person asks when they want a whole dashboard. The source may be
// empty.
func BuildDashboard(brief, source string) string {
	return written("build-dashboard", map[string]string{"Brief": brief, "Source": source})
}

func written(page string, values any) string {
	var out strings.Builder
	if err := pages.ExecuteTemplate(&out, page+".md", values); err != nil {
		panic(err) // the pages are part of the program
	}

	return out.String()
}

func joined[T ~string](values []T) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = fmt.Sprintf("`%s`", string(value))
	}

	return strings.Join(quoted, ", ")
}
