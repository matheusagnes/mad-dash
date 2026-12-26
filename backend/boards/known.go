package boards

import (
	"context"
	"encoding/json/v2"
	"maps"
	"slices"
	"time"

	"app/engine/dashboard"
	enginemodel "app/engine/model"
	"app/engine/period"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/models"
	"app/rowaccess"
	"app/semantic"
	"app/tenant"
)

// Conceals tells whether the card asks for something that the member may not know of. They
// see that a permission is missing, and not of what.
func (c *Card) Conceals(ctx context.Context) (bool, error) {
	hidden, err := c.hidden(ctx)
	if err != nil || hidden == nil {
		return false, err
	}

	if hidden("") {
		return true, nil
	}
	// A color or a format can still name a column that left the question.
	drawing, err := json.Marshal(c.Spec.Display)
	if err != nil {
		return false, err
	}
	var display any
	if err := json.Unmarshal(drawing, &display); err != nil {
		return false, err
	}

	return mentions(display, hidden), nil
}

// mentions tells whether some text or key in a JSON value is a hidden name.
func mentions(value any, hidden func(name string) bool) bool {
	switch value := value.(type) {
	case string:
		return value != "" && hidden(value)
	case []any:
		return slices.ContainsFunc(value, func(one any) bool { return mentions(one, hidden) })
	case map[string]any:
		for key, one := range value {
			if hidden(key) || mentions(one, hidden) {
				return true
			}
		}
	}

	return false
}

// hidden is nil for a card of which the member may know everything. Of the others, it tells
// if a name is hidden, and with no name, if something in the card is.
func (c *Card) hidden(ctx context.Context) (func(name string) bool, error) {
	if c.Source == nil {
		return nil, nil
	}
	known, err := rowaccess.Known(ctx, *c.Source)
	if err != nil {
		return nil, err
	}
	rows := known[c.Source.ID]
	if rows == sqlgen.EveryRow {
		return nil, nil
	}
	if c.Model == nil || c.Kind == widget.SQL {
		return func(string) bool { return true }, nil
	}
	if c.stored != nil {
		if definition := c.stored.Definition(); definition.IsSQL() {
			return func(string) bool { return true }, nil
		}
	}
	if c.feeds != nil {
		// What it reads besides its model has names of its own, and one hidden part closes it.
		known, err := c.view(period.Day{Time: time.Unix(0, 0)}, func(m *sqlgen.Model) *sqlgen.Model { return m.Under(rows) })
		if err == nil {
			err = c.Spec.Check(known, c.Source.Engine)
		}
		if err != nil || c.typed() {
			return func(string) bool { return true }, nil
		}
	}
	if c.stored == nil {
		return nil, nil
	}
	names := c.stored.Hidden(rows)
	if names == nil {
		return nil, nil
	}
	segments := c.stored.HiddenSegments(rows)
	asks := slices.ContainsFunc(c.Spec.Refs(), func(name string) bool { return slices.Contains(names, name) }) ||
		slices.ContainsFunc(c.Spec.Segments(), func(name string) bool { return slices.Contains(segments, name) })

	return func(name string) bool { return name == "" && asks || slices.Contains(names, name) }, nil
}

// Conceals tells the same of a stored widget. One that cannot be read shows nothing.
func Conceals(ctx context.Context, w *models.Widget) (bool, error) {
	if tenant.InPage(ctx) && w.Kind == string(widget.SQL) {
		return true, nil
	}
	if tenant.Role(ctx).Includes(models.Admin) {
		return false, nil
	}
	card, err := read(ctx, w)
	if err != nil {
		return false, err
	}
	if err := card.open(w.Spec, kept(ctx, card.Source)); err != nil {
		return true, nil
	}

	return card.Conceals(ctx)
}

// ConcealsAt tells it of a version of a widget, which may ask for what its model does not
// have any more.
func ConcealsAt(ctx context.Context, w *models.Widget, version *models.ContentVersion) (bool, error) {
	if tenant.Role(ctx).Includes(models.Admin) {
		return false, nil
	}
	then := *w
	var frozen savedWidget
	if err := json.Unmarshal([]byte(version.Body), &frozen); err != nil {
		return false, err
	}
	then.Kind, then.DatasetID, then.DataSourceID = frozen.Kind, frozen.DatasetID, frozen.DataSourceID
	card, err := read(ctx, &then)
	if err != nil {
		return false, err
	}
	if card.Source == nil {
		return rowaccess.Enforced(ctx) // what it read is gone, and its rules too
	}
	known, err := rowaccess.Known(ctx, *card.Source)
	if err != nil {
		return false, err
	}
	rows := known[card.Source.ID]
	if rows == sqlgen.EveryRow {
		return false, nil
	}
	if card.Dataset == nil {
		return true, nil
	}
	if past, err := specOf(frozen.Kind, string(frozen.Spec)); err != nil || len(past.Sources()) > 0 {
		return true, nil // what hides in the others then cannot be told
	}
	past, err := semantic.PastOf(ctx, card.Dataset, rows)
	if err != nil || past.Closed {
		return true, err
	}
	var spec any
	if err := json.Unmarshal(frozen.Spec, &spec); err != nil {
		return false, err
	}

	return mentions(spec, func(name string) bool { return slices.Contains(past.Hidden, name) }), nil
}

// Veil takes out of the layout and the filters the names of the fields that the member may
// not know of. It tells whether there were any: they cannot save the dashboard then, or
// those would be lost.
func (d *Document) Veil(ctx context.Context) (bool, error) {
	if tenant.Role(ctx).Includes(models.Admin) {
		return false, nil
	}
	enforced, err := rowaccess.Guarded(ctx)
	if err != nil || !enforced {
		return false, err
	}

	veiled := false
	known := func(ulid string, bindings map[string]dashboard.Binding) (map[string]dashboard.Binding, error) {
		if len(bindings) == 0 {
			return bindings, nil
		}
		card, err := d.Card(ctx, ulid)
		if err != nil {
			return bindings, nil // it draws nothing either
		}
		hidden, err := card.hidden(ctx)
		if err != nil || hidden == nil {
			return bindings, err
		}
		bindings = maps.Clone(bindings)
		for key, binding := range bindings {
			if binding.Field != "" && hidden(binding.Field) {
				binding.Field, veiled = "", true
				bindings[key] = binding
			}
		}

		return bindings, nil
	}
	d.Layout.Items = slices.Clone(d.Layout.Items)
	for i := range d.Layout.Items {
		item := &d.Layout.Items[i]
		if item.Card == nil {
			continue
		}
		placed := *item.Card
		if placed.Bindings, err = known(placed.Widget, placed.Bindings); err != nil {
			return false, err
		}
		item.Card = &placed
	}
	d.Layout.Figures = slices.Clone(d.Layout.Figures)
	for i := range d.Layout.Figures {
		figure := &d.Layout.Figures[i]
		if figure.Bindings, err = known(figure.Widget, figure.Bindings); err != nil {
			return false, err
		}
	}

	d.Filters = slices.Clone(d.Filters)
	for i := range d.Filters {
		source, whole, err := d.visible(ctx, d.Filters[i].Source)
		if err != nil {
			return false, err
		}
		d.Filters[i].Source, veiled = source, veiled || !whole
	}

	return veiled, nil
}

// visible is where a filter reads its options from, without the fields that the member may not
// know of. Nothing is left when it is one of them that it reads.
func (d *Document) visible(ctx context.Context, from *dashboard.OptionsSource) (source *dashboard.OptionsSource, whole bool, err error) {
	if from == nil || tenant.Role(ctx).Includes(models.Admin) {
		return from, true, nil
	}
	dataset, err := d.Dataset(ctx, from.Dataset)
	if err != nil {
		return from, true, nil // it gives no options either
	}
	read, err := d.sourceOf(ctx, dataset)
	if err != nil {
		return from, true, nil
	}
	rows, err := rowaccess.Known(ctx, *read)
	if err != nil {
		return nil, false, err
	}
	m, err := semantic.Open(dataset)
	if err != nil {
		return from, true, nil
	}
	known, whole := semantic.Known(m, rows[read.ID])
	if whole {
		return from, true, nil
	}
	hidden := func(name string) bool {
		return m.Field(name) != nil && !slices.ContainsFunc(known.Fields, func(f enginemodel.Field) bool { return f.Name == name })
	}
	if hidden(from.Field) {
		return nil, false, nil
	}
	same := *from
	same.By = maps.Clone(from.By)
	maps.DeleteFunc(same.By, func(_, field string) bool { return hidden(field) })

	return &same, len(same.By) == len(from.By), nil
}

// blank takes out of the snapshot of a version everything that names a field, for who has
// rules over what they read.
func (s *snapshot) blank() error {
	for _, w := range s.Widgets {
		w.Spec = nil
	}
	layout, err := layoutOf(string(s.Layout))
	if err != nil {
		return err
	}
	nameless := func(bindings map[string]dashboard.Binding) {
		for key, binding := range bindings {
			binding.Field = ""
			bindings[key] = binding
		}
	}
	for i := range layout.Items {
		if card := layout.Items[i].Card; card != nil {
			nameless(card.Bindings)
		}
	}
	for _, figure := range layout.Figures {
		nameless(figure.Bindings)
	}
	filters, err := filtersOf(string(s.Filters))
	if err != nil {
		return err
	}
	for i := range filters {
		filters[i].Source = nil
	}
	if s.Layout, err = json.Marshal(layout); err != nil {
		return err
	}
	s.Filters, err = json.Marshal(filters)

	return err
}
