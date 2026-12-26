package boards

import (
	"context"
	"slices"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/sqlgen"
	"app/engine/widget"
)

const (
	maxAskedMetrics = 4
	maxAskedGroups  = 2
)

// Ask is what a visitor asks of the model of a card in place of the question of the author. The
// filters of the card, the ones of the dashboard and the locks go on choosing the rows.
type Ask struct {
	Metrics []string
	By      []sqlgen.Dimension
	Where   []model.Filter
	Type    widget.Type
}

// asking are the charts that answer any question of this size.
var asking = []widget.Type{widget.Table, widget.KPIs, widget.Bar, widget.Bars, widget.Line, widget.Area, widget.Donut}

func parseAsk(written any) (*Ask, error) {
	refused := failure.New(failure.InvalidParams, "A question is metrics, by, where and a type.", failure.Details("reason", "ask"))
	object, _ := written.(*ordered.Map)
	if object == nil {
		return nil, refused
	}
	list := func(name string, most int) ([]any, bool) {
		value, sent := object.Get(name)
		items, isList := value.([]any)

		return items, (isList || !sent) && len(items) <= most
	}
	metrics, ok := list("metrics", maxAskedMetrics)
	groups, okBy := list("by", maxAskedGroups)
	where, okWhere := list("where", maxConditions)
	if !ok || !okBy || !okWhere || len(metrics) == 0 {
		return nil, refused
	}
	kind, _ := object.Get("type")
	name, _ := kind.(string)
	asked := &Ask{Type: widget.Type(name)}
	if !slices.Contains(asking, asked.Type) {
		return nil, refused
	}
	for _, item := range metrics {
		metric, isText := item.(string)
		if !isText || slices.Contains(asked.Metrics, metric) {
			return nil, refused
		}
		asked.Metrics = append(asked.Metrics, metric)
	}
	for _, item := range groups {
		dimension, ok := sqlgen.ParseDimension(item)
		if !ok {
			return nil, refused
		}
		dimension.Label = "" // the one of the model
		asked.By = append(asked.By, dimension)
	}
	for _, item := range where {
		filter := model.ParseFilter(item)
		if filter.Field == "" || filter.Param != "" || !slices.Contains(model.FilterOps, filter.Op) {
			return nil, refused
		}
		asked.Where = append(asked.Where, filter)
	}

	return asked, nil
}

// Askable is what a visitor may ask of the model of a card. Nothing else is taken.
type Askable struct {
	Metrics []Number   `json:"metrics"`
	Fields  []AskField `json:"fields"`
	// Now is what the card asks, for the reader to go on from there.
	Now AskedNow `json:"now"`
}

type AskField struct {
	Field string          `json:"field"`
	Label string          `json:"label"`
	Type  model.FieldType `json:"type"`
}

type AskedNow struct {
	Metrics []string           `json:"metrics"`
	By      []sqlgen.Dimension `json:"by"`
	Type    widget.Type        `json:"type"`
}

// trust decides whether what the credential of a visitor opens holds in this card. A card that a
// lock does not reach shows what is of everybody, and going into it would tell who they are.
func (d *drawer) trust() {
	access := d.request.Access
	if access.Studio || !access.Points && !access.Asks || d.own || d.DatasetID() == nil || d.Spec.Display.Style.Mix != nil {
		return
	}
	fields, params, ok := d.request.Board.Hold(d.Widget.ULID, d.reach(), access)
	// A condition on the groups does not choose rows, and the steps leave it behind.
	if !ok || slices.ContainsFunc(d.applied.Conditions, d.isAboutGroups) {
		return
	}
	for _, name := range params {
		if slices.ContainsFunc(d.Model.Definition().Params, func(param model.Param) bool { return param.Name == name }) {
			continue // the SELECT of the model uses each one that it declares
		}
		own := d.rowFilters()
		at := slices.IndexFunc(own, func(filter model.Filter) bool {
			return filter.Param == name && (filter.Op == "=" || filter.Op == "in")
		})
		if at < 0 {
			return
		}
		fields = append(fields, own[at].Field)
	}
	d.trusted, d.locks = true, fields
}

// askable is nil when the visitor may not ask anything.
func (d *drawer) askable() *Askable {
	if !d.trusted || !d.request.Access.Asks || d.over {
		return nil
	}
	may := &Askable{Metrics: []Number{}, Fields: []AskField{}, Now: AskedNow{Metrics: d.metrics(), By: d.Spec.Dimensions(), Type: d.Spec.Display.Type}}
	for _, metric := range d.Model.Definition().Metrics {
		may.Metrics = append(may.Metrics, Number{metric.Name, metric.Label})
	}
	for _, field := range d.Model.Definition().Fields {
		if !slices.Contains(d.locks, field.Name) {
			may.Fields = append(may.Fields, AskField{field.Name, field.Label, field.Type})
		}
	}
	if may.Now.By == nil {
		may.Now.By = []sqlgen.Dimension{}
	}

	return may
}

// askInstead puts the question of a visitor in the place of the one of the card.
func (d *drawer) askInstead(ctx context.Context, asked *Ask) error {
	may := d.askable()
	if may == nil {
		return noPoint()
	}
	hasField := func(name string) bool {
		return slices.ContainsFunc(may.Fields, func(field AskField) bool { return field.Field == name })
	}
	for _, name := range asked.Metrics {
		if !slices.ContainsFunc(may.Metrics, func(metric Number) bool { return metric.Metric == name }) {
			return noPoint()
		}
	}
	for _, dimension := range asked.By {
		if !hasField(dimension.Field) {
			return noPoint()
		}
	}
	for _, filter := range asked.Where {
		if !hasField(filter.Field) {
			return noPoint()
		}
	}
	filters, err := d.within(nil)
	if err != nil {
		return err
	}
	question := &sqlgen.Question{Dimensions: asked.By, Metrics: asked.Metrics, Filters: slices.Concat(filters, asked.Where)}
	kind := asked.Type
	if len(asked.By) == 0 && kind != widget.Table {
		kind = widget.KPIs
	}
	if len(asked.By) > 0 {
		question.OrderBy = []sqlgen.Order{{Ref: asked.Metrics[0], Descending: true}}
		if asked.By[0].Bucket != "" {
			question.OrderBy = []sqlgen.Order{{Ref: asked.By[0].Field}}
		}
	}
	d.becomes(question, widget.Display{Type: kind, Style: widget.Style{Title: d.Spec.Display.Style.Title}})
	if err := d.Spec.Check(d.Model, d.Source.Engine); err != nil {
		return err
	}

	return d.regroup(ctx)
}
