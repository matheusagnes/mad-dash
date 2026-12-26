package dashboard

import (
	"regexp"
	"slices"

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
}

type EmitName struct {
	As string `json:"as"`
}

// TargetUnavailable is the warning for a chart that leads to a dashboard that is gone.
const TargetUnavailable = "drill_target_unavailable"

var webAddress = regexp.MustCompile(`(?i)\Ahttps?://`)

// EmitOutside is what a chart may send to somebody outside the organization: only values
// for the filters they see. A click cannot take them anywhere else, and the columns it
// would have carried may be ones that the chart does not show.
func EmitOutside(drill *widget.Drill, emit []widget.Emit, filters []Filter) []widget.Emit {
	if drill == nil || drill.Mode != "filter" {
		return nil
	}

	return slices.DeleteFunc(slices.Clone(emit), func(e widget.Emit) bool { return find(filters, e.As) == nil })
}

// OnClick describes the click on a chart that was drawn with emit. It is nil when there is
// nothing to do. The function open tells if the person can open another dashboard now,
// because it may have changed since the chart was saved.
func OnClick(drill *widget.Drill, emit []widget.Emit, filters []Filter, open func(ulid string) (bool, error)) (*Click, []string, error) {
	if drill == nil || !drill.Enabled || len(emit) == 0 {
		return nil, nil, nil
	}

	click := &Click{Mode: drill.Mode, AutoBind: true}
	for _, e := range emit {
		click.Emit = append(click.Emit, EmitName{e.As})
		click.AutoBind = click.AutoBind && find(filters, e.As) != nil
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
