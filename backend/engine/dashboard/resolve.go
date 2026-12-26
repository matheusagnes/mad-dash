package dashboard

import (
	"cmp"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/period"
	"app/engine/sqlgen"
)

// Board is the part of a dashboard that decides what its cards ask, all of it from the
// same draft or the same published version.
type Board struct {
	Layout  Layout
	Filters []Filter
}

// Widget is what a filter can reach in a widget, from the same version as the board.
type Widget struct {
	// Params are the defaults of all the parameters: of the spec, and of the SQL of the
	// model. A name that is missing here is never filled in.
	Params map[string]any
	// Lists are the parameters that take several values.
	Lists []string
	// Model is nil for a SELECT, which has no fields.
	Model *sqlgen.Model
	// Periods are the fields that its question groups by a period of the calendar.
	Periods []string
}

// Access is what the person asking may change. Its zero value is nothing at all.
type Access struct {
	// Studio is for members of the organization, who may change everything.
	Studio bool
	// Allowed are names of filters, or of parameters that no filter is named after.
	// A public link allows its filters.
	Allowed []string
	// Locked are values that nobody can change, by the name of a filter or a parameter.
	Locked map[string]any
	// Goals lets a visitor see the goals of the organization in the cards that have them.
	Goals bool
	// Points opens to a visitor what a click opens to a member, whatever the author of the card
	// marked. Asks lets them ask the model of a card something else.
	Points, Asks bool
}

// Sent is what came in the URL. Nothing in it is trusted.
type Sent struct {
	Filters map[string]any // by the key of the filter
	Params  map[string]any // by the name of the parameter
}

// Applied is what one widget is asked with.
type Applied struct {
	// Params still have to be checked against what the widget and its model declare.
	Params map[string]any
	// Conditions are added to the ones of the question.
	Conditions []model.Filter
	// Periods are the ones to group by in place of the ones of the question, by the field.
	Periods map[string]string
	// Filters are the values in effect of the filters that reach the widget.
	Filters map[string]any
}

// Resolve decides the values one widget is asked with. The conditions and the destination
// of each value come from the board, the values from whoever is allowed to give them. Periods
// like "last-30-days" become dates, counted from today.
func (b *Board) Resolve(ulid string, w Widget, access Access, sent Sent, today period.Day) (*Applied, error) {
	bindings, placed := b.Layout.bindings(ulid)
	if !placed && !access.Studio {
		// Its bindings are what carries a lock. In the studio, a card can be drawn before
		// the layout is saved.
		return nil, &failure.Error{Status: http.StatusNotFound, Code: failure.NotFound, Message: "The widget is not part of the dashboard."}
	}
	held, err := b.held(bindings, w, access)
	if err != nil {
		return nil, err
	}

	applied := &Applied{Params: map[string]any{}, Filters: map[string]any{}}
	for name, value := range sent.Params {
		if b.mayParam(access, name) {
			applied.Params[name] = value
		}
	}
	maps.Copy(applied.Params, held)

	params := map[string]string{} // the parameter each filter went to
	chosen := map[string]bool{}   // whether the value of a parameter is more than a default
	for i := range b.Filters {
		filter := &b.Filters[i]
		to := destinationOf(filter, bindings, w)
		if !to.reached {
			continue
		}

		value, isChosen := filter.Default, false
		if v, ok := to.held(filter, held, access); ok {
			value, isChosen = v, true
		} else if v, ok := sent.value(filter, to); ok && b.may(access, filter, to) {
			value, isChosen = v, true
		}
		if filter.Required && filter.blank(value) {
			return nil, failure.New(failure.InvalidParams, "A required dashboard filter is missing.", failure.Details("param", filter.Key))
		}
		if value == nil && !isChosen {
			continue
		}
		written := scalarText(filter.joined(value))
		value = filter.dated(value, today)
		if filter.Type == Period {
			if filter.blank(value) {
				continue // the one that the author of the chart chose
			}
			if !filter.offers(value) {
				return nil, failure.New(failure.InvalidParams, "The period is not one of the options of the filter.", failure.Details("param", filter.Key))
			}
			if to.param == "" {
				applied.group(filter.regrouped(to.binding, w), scalarText(value))
				applied.Filters[filter.Key] = value

				continue
			}
		}

		if to.param == "" {
			conditions, err := filter.conditions(to.binding, value, w)
			if err != nil {
				return nil, err
			}
			if _, ok := period.Parse(written); ok && filter.Type == DateRange {
				for i := range conditions {
					conditions[i].Period = written
				}
			}
			applied.Conditions = append(applied.Conditions, conditions...)
			applied.Filters[filter.Key] = value

			continue
		}
		if _, declared := w.Params[to.param]; !declared {
			return nil, failure.New(failure.InvalidParams, "A dashboard binding references an undeclared widget parameter.",
				failure.Details("param", to.param, "reason", "binding_parameter_missing"))
		}

		if slices.Contains(w.Lists, to.param) {
			value = filter.listed(value)
		} else {
			value = filter.joined(value)
		}
		before, taken := chosen[to.param]
		if taken && before == isChosen && !same(applied.Params[to.param], value) {
			return nil, conflict(filter.Key, "conflicting_bindings")
		}
		if !taken || isChosen {
			applied.Params[to.param] = value
			chosen[to.param] = isChosen
		}
		params[filter.Key] = to.param
	}
	for key, param := range params {
		applied.Filters[key] = applied.Params[param]
	}

	return applied, nil
}

// destination is where a filter puts its value in one widget.
type destination struct {
	reached bool
	binding Binding
	param   string // empty for a field
}

func destinationOf(filter *Filter, bindings map[string]Binding, w Widget) destination {
	binding := bindings[filter.Key]
	switch binding.Target {
	case Ignore:
		return destination{}
	case ToField:
		return destination{reached: true, binding: binding}
	case ToParam:
		return destination{reached: true, binding: binding, param: cmp.Or(binding.Param, filter.Key)}
	}
	if _, declared := w.Params[filter.Key]; declared {
		return destination{reached: true, param: filter.Key}
	}

	// A period reaches every chart with one, so nobody has to connect them one by one.
	return destination{reached: filter.Type == Period && len(w.Periods) > 0}
}

// regrouped are the fields of a widget whose period the filter changes.
func (f *Filter) regrouped(binding Binding, w Widget) []string {
	if binding.Target != ToField {
		return w.Periods
	}

	return slices.DeleteFunc(slices.Clone(w.Periods), func(field string) bool { return field != binding.Field })
}

func (a *Applied) group(fields []string, period string) {
	if a.Periods == nil {
		a.Periods = map[string]string{}
	}
	for _, field := range fields {
		a.Periods[field] = period
	}
}

func (to destination) held(filter *Filter, held map[string]any, access Access) (value any, ok bool) {
	if to.param == "" {
		value, ok = access.Locked[filter.Key]
	} else {
		value, ok = held[to.param]
	}

	return value, ok
}

func (s Sent) value(filter *Filter, to destination) (value any, ok bool) {
	if value, ok = s.Filters[filter.Key]; !ok && to.param != "" {
		value, ok = s.Params[to.param]
	}

	return value, ok
}

func (b *Board) may(access Access, filter *Filter, to destination) bool {
	return access.Studio || slices.Contains(access.Allowed, filter.Key) || to.param != "" && b.mayParam(access, to.param)
}

// mayParam does not take the key of a filter for a parameter that happens to have the same
// name: whoever allowed the filter never saw that parameter.
func (b *Board) mayParam(access Access, name string) bool {
	return access.Studio || slices.Contains(access.Allowed, name) && find(b.Filters, name) == nil
}

// held gives the parameters of a widget that the person asking cannot change, however
// they are reached: by a lock on a filter, by a lock on the parameter, or because a filter
// they may not touch has a default.
func (b *Board) held(bindings map[string]Binding, w Widget, access Access) (map[string]any, error) {
	held := map[string]any{}
	for i := range b.Filters {
		filter := &b.Filters[i]
		to := destinationOf(filter, bindings, w)
		value, locked := access.Locked[filter.Key]
		if !locked || !to.reached || to.param == "" {
			continue
		}
		other, ok := held[to.param]
		if !ok && find(b.Filters, to.param) == nil {
			other, ok = access.Locked[to.param]
		}
		if ok && !same(other, value) {
			return nil, conflict(filter.Key, "conflicting_locks")
		}
		held[to.param] = value
	}
	for name, value := range access.Locked {
		if _, ok := held[name]; !ok {
			held[name] = value
		}
	}

	defaults := map[string]any{}
	for i := range b.Filters {
		filter := &b.Filters[i]
		to := destinationOf(filter, bindings, w)
		if !to.reached || to.param == "" || filter.blank(filter.Default) || b.may(access, filter, to) {
			continue
		}
		value := filter.joined(filter.Default)
		if other, ok := defaults[to.param]; ok && !same(other, value) {
			return nil, conflict(filter.Key, "conflicting_bindings")
		}
		defaults[to.param] = value
	}
	maps.Copy(defaults, held)

	return defaults, nil
}

// MayChange tells whether somebody may choose the value of a filter.
func (b *Board) MayChange(key string, access Access) bool {
	filter := find(b.Filters, key)
	if filter == nil {
		return false
	}
	_, isLocked := access.Locked[key]

	return !isLocked && b.may(access, filter, destination{})
}

// Holds tells whether a lock with a name would hold anything in some card. One that does not
// protects nothing, and whoever wrote it thinks that it does.
func (b *Board) Holds(name string, widgets map[string]Widget) bool {
	filter := find(b.Filters, name)
	for _, ulid := range b.Layout.Widgets() {
		if filter == nil {
			if _, declared := widgets[ulid].Params[name]; declared {
				return true
			}

			continue
		}
		bindings, _ := b.Layout.bindings(ulid)
		if destinationOf(filter, bindings, widgets[ulid]).reached {
			return true
		}
	}

	return false
}

// Chooses tells whether a filter leaves in a card only the rows with its value in some field.
func (b *Board) Chooses(name, ulid string, w Widget) bool {
	filter := find(b.Filters, name)
	if filter == nil {
		return false
	}
	bindings, _ := b.Layout.bindings(ulid)
	to := destinationOf(filter, bindings, w)

	return to.reached && to.binding.Target == ToField && slices.Contains([]string{"", "=", "in", "between"}, to.binding.Op)
}

// Hold tells how the locks choose the rows of one widget: by which fields, and by which of its
// parameters. It is not ok when one of them does not, as in a card that compares with everybody.
func (b *Board) Hold(ulid string, w Widget, access Access) (fields, params []string, ok bool) {
	bindings, _ := b.Layout.bindings(ulid)
	for name := range access.Locked {
		filter := find(b.Filters, name)
		if filter == nil {
			if _, declared := w.Params[name]; !declared {
				return nil, nil, false
			}
			params = append(params, name)

			continue
		}
		to := destinationOf(filter, bindings, w)
		switch {
		case !to.reached:
			return nil, nil, false
		case to.param != "":
			params = append(params, to.param)
		case !b.Chooses(name, ulid, w):
			return nil, nil, false
		default:
			fields = append(fields, to.binding.Field)
		}
	}

	return fields, params, true
}

func conflict(key, reason string) error {
	return failure.New(failure.InvalidParams, "Dashboard filters assign conflicting values to one parameter.",
		failure.Details("param", key, "reason", reason))
}

func same(a, b any) bool {
	if isScalar(a) && isScalar(b) {
		return scalarText(a) == scalarText(b)
	}

	return reflect.DeepEqual(a, b)
}

// ShownFilter is a filter as somebody outside the organization sees it.
type ShownFilter struct {
	Filter
	Locked bool `json:"locked"`
	// PerWidget: it is fixed, to a different value in each card.
	PerWidget bool `json:"fixedPerWidget,omitzero"`
	// Choices are there when they may ask for its options. Where these are read is not told.
	Choices *Choices `json:"choices,omitzero"`
}

// Choices has the keys of the filters that leave fewer options.
type Choices struct {
	By []string `json:"by"`
}

// Shown describes the filters to somebody who may not change them all. The value of a
// locked one is told, and what else it could have been is not.
func (b *Board) Shown(widgets map[string]Widget, access Access) ([]ShownFilter, error) {
	type card struct {
		widget   Widget
		bindings map[string]Binding
		held     map[string]any
	}
	var cards []card
	for _, ulid := range b.Layout.Widgets() {
		c := card{widget: widgets[ulid]}
		c.bindings, _ = b.Layout.bindings(ulid)
		var err error
		if c.held, err = b.held(c.bindings, c.widget, access); err != nil {
			return nil, err
		}
		cards = append(cards, c)
	}

	shown := make([]ShownFilter, len(b.Filters))
	for i := range b.Filters {
		filter := &b.Filters[i]
		var fixed []any
		adjustable := false
		for _, c := range cards {
			to := destinationOf(filter, c.bindings, c.widget)
			if !to.reached {
				continue
			}
			value, held := to.held(filter, c.held, access)
			if !held {
				adjustable = adjustable || b.may(access, filter, to)
				value = filter.Default
				if value == nil {
					value = c.widget.Params[to.param]
				}
			}
			fixed = append(fixed, value)
		}
		if len(fixed) == 0 { // no card uses it
			value, locked := access.Locked[filter.Key]
			adjustable = !locked && b.may(access, filter, destination{})
			if !locked {
				value = filter.Default
			}
			fixed = []any{value}
		}

		shown[i].Filter = *filter
		if shown[i].Source = nil; filter.Source != nil && b.choosable(filter, access) {
			shown[i].Choices = &Choices{append([]string{}, slices.Sorted(maps.Keys(filter.Source.By))...)}
		}
		if !adjustable {
			shown[i].lock(fixed)
		}
	}

	return shown, nil
}

func (f *ShownFilter) lock(values []any) {
	f.Locked = true
	f.PerWidget = slices.ContainsFunc(values, func(v any) bool { return !same(f.joined(v), f.joined(values[0])) })
	f.Default = values[0]
	if f.PerWidget || f.Default == nil {
		f.Default = ""
	}

	// The other options may be the names of other customers.
	f.Choices = nil
	inUse := scalarText(f.joined(f.Default))
	options := slices.DeleteFunc(slices.Clone(f.Options), func(o Option) bool {
		return o.Value != inUse && !slices.Contains(strings.Split(inUse, ","), o.Value)
	})
	f.Options = nil
	if len(options) > 0 {
		f.Options = options
	}
}
