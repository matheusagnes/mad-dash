package dashboard

import (
	"cmp"
	"maps"
	"regexp"
	"slices"

	"app/engine/sqlgen"
	"app/engine/widget"
)

// Click is what the studio does when somebody clicks on a chart.
type Click struct {
	Mode string     `json:"mode"` // filter, dashboard, url
	Emit []EmitName `json:"emit"`
	// AutoBind: every value has a filter of the dashboard to go to.
	AutoBind    bool              `json:"autoBind"`
	Href        string            `json:"href,omitzero"`
	Params      map[string]string `json:"params,omitzero"`
	URLTemplate string            `json:"urlTemplate,omitzero"`
	NewTab      bool              `json:"newTab,omitzero"`
	// Columns of a table do something else, by their names.
	Columns map[string]*Click `json:"columns,omitzero"`
}

type EmitName struct {
	As string `json:"as"`
}

// TargetUnavailable is the warning for a chart that leads to a dashboard that is gone.
const TargetUnavailable = "drill_target_unavailable"

var webAddress = regexp.MustCompile(`(?i)\Ahttps?://`)

// Outside is what is left of a click for somebody outside the organization: only values for
// the filters they see. A click cannot take them anywhere else, and the columns it would have
// carried may be ones that the chart does not show. Emit is what the chart sends.
func Outside(drill *widget.Drill, emit []widget.Emit, filters []Filter) *widget.Drill {
	if drill == nil || !drill.Enabled {
		return nil
	}
	left := *drill
	left.Emit, left.Columns = nil, nil
	if drill.Mode == "filter" {
		left.Emit = slices.DeleteFunc(slices.Clone(emit), func(e widget.Emit) bool { return find(filters, e.As) == nil })
	}
	for name, column := range drill.Columns {
		if column := Outside(column, column.Emit, filters); column != nil && column.Emit != nil {
			if left.Columns == nil {
				left.Columns = map[string]*widget.Drill{}
			}
			left.Columns[name] = column
		}
	}

	return &left
}

// FilterOn is the key of the filter that the value of a group of a card goes into, when the
// person may change it. It is empty when there is none.
func (b *Board) FilterOn(ulid string, w Widget, access Access, field, bucket string) string {
	bindings, _ := b.Layout.bindings(ulid)
	for i := range b.Filters {
		filter := &b.Filters[i]
		to := destinationOf(filter, bindings, w)
		if !to.reached || to.binding.Target != ToField || to.binding.Field != field {
			continue
		}
		if _, locked := access.Locked[filter.Key]; locked || !b.may(access, filter, to) {
			continue
		}
		takes := false
		switch filter.Type {
		case Text, Number, Select, Boolean, Date:
			takes = bucket == "" && slices.Contains([]string{"", "=", "in"}, to.binding.Op)
		case DateRange:
			takes = (bucket == "" || slices.Contains(sqlgen.Calendar, bucket)) && slices.Contains([]string{"", "between"}, to.binding.Op)
		}
		if takes {
			return filter.Key
		}
	}

	return ""
}

// OnClick describes the click on a chart that was drawn with emit. It is nil when there is
// nothing to do. The function open tells if the person can open another dashboard now,
// because it may have changed since the chart was saved.
func OnClick(drill *widget.Drill, emit []widget.Emit, filters []Filter, open func(ulid string) (bool, error)) (*Click, []string, error) {
	click, warnings, err := onClick(drill, emit, filters, open)
	if err != nil || drill == nil || !drill.Enabled {
		return nil, nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(drill.Columns)) {
		column, more, err := onClick(drill.Columns[name], drill.Columns[name].Emit, filters, open)
		if err != nil {
			return nil, nil, err
		}
		warnings = append(warnings, more...)
		if column == nil {
			continue
		}
		if click == nil {
			click = &Click{Mode: "none", Emit: []EmitName{}}
		}
		if click.Columns == nil {
			click.Columns = map[string]*Click{}
		}
		click.Columns[name] = column
	}

	return click, warnings, nil
}

func onClick(drill *widget.Drill, emit []widget.Emit, filters []Filter, open func(ulid string) (bool, error)) (*Click, []string, error) {
	if drill == nil || !drill.Enabled || len(emit) == 0 {
		return nil, nil, nil
	}

	click := &Click{Mode: drill.Mode, AutoBind: true}
	for _, e := range emit {
		as := cmp.Or(e.As, e.From)
		click.Emit = append(click.Emit, EmitName{as})
		click.AutoBind = click.AutoBind && find(filters, as) != nil
	}

	var target widget.DrillTarget
	if drill.Target != nil {
		target = *drill.Target
	}
	switch drill.Mode {
	case "filter":
	case "dashboard":
		ok, err := open(target.Dashboard)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			return nil, []string{TargetUnavailable}, nil
		}
		click.Href = "/dashboards/" + target.Dashboard
		click.Params = target.Params
	case "url":
		if !webAddress.MatchString(target.URLTemplate) {
			return nil, nil, nil
		}
		click.URLTemplate, click.NewTab = target.URLTemplate, target.NewTab
	default:
		return nil, nil, nil
	}

	return click, nil, nil
}
