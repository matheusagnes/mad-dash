package dashboard

import (
	"maps"
	"net/http"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/period"
	"app/engine/sqlgen"
)

// Choices finds the filter whose options somebody asks for, and what the other filters leave
// of them: the values they send, and the ones they cannot change.
func (b *Board) Choices(key string, m *sqlgen.Model, access Access, sent map[string]any, today period.Day) (conditions []model.Filter, err error) {
	filter := b.Sourced(key)
	if filter == nil || !b.choosable(filter, access) {
		return nil, NoChoices()
	}
	for i := range b.Filters {
		parent := &b.Filters[i]
		field := filter.Source.By[parent.Key]
		if field == "" || parent.Key == key {
			continue
		}
		value := b.inEffect(parent, access, sent)
		found, err := parent.conditions(Binding{Target: ToField, Field: field}, parent.dated(value, today), Widget{Model: m})
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, found...)
	}

	return conditions, nil
}

// Sourced is a filter whose options are read from a model, or nil.
func (b *Board) Sourced(key string) *Filter {
	if filter := find(b.Filters, key); filter != nil && filter.Source != nil {
		return filter
	}

	return nil
}

// choosable tells whether somebody may see the options of a filter. When their numbers are
// held to some value, the options have to be too: the others may be the names of other
// customers.
func (b *Board) choosable(filter *Filter, access Access) bool {
	if access.Studio {
		return true
	}
	if _, locked := access.Locked[filter.Key]; locked || !b.may(access, filter, destination{}) {
		return false
	}
	held := maps.Clone(access.Locked)
	for i := range b.Filters {
		other := &b.Filters[i]
		if _, locked := held[other.Key]; !locked && !other.blank(other.Default) && !b.may(access, other, destination{}) {
			if held == nil {
				held = map[string]any{}
			}
			held[other.Key] = other.Default
		}
	}
	for name := range held {
		if filter.Source == nil || filter.Source.By[name] == "" || find(b.Filters, name) == nil {
			return false
		}
	}

	return true
}

// Settled gives what somebody cannot change in the parameters of a widget, and the names of the
// ones that they can. Reached tells whether the filter does anything in the widget.
func (b *Board) Settled(key, ulid string, w Widget, access Access) (held map[string]any, open []string, reached bool, err error) {
	bindings, _ := b.Layout.bindings(ulid)
	if held, err = b.held(bindings, w, access); err != nil {
		return nil, nil, false, err
	}
	for i := range b.Filters {
		filter := &b.Filters[i]
		to := destinationOf(filter, bindings, w)
		reached = reached || to.reached && filter.Key == key
		if _, fixed := held[to.param]; to.param != "" && !fixed && b.may(access, filter, to) {
			open = append(open, to.param)
		}
	}
	for name := range w.Params {
		if _, fixed := held[name]; !fixed && b.mayParam(access, name) {
			open = append(open, name)
		}
	}

	return held, open, reached, nil
}

// inEffect is the value of a filter that is not about any card.
func (b *Board) inEffect(filter *Filter, access Access, sent map[string]any) any {
	if value, locked := access.Locked[filter.Key]; locked && !access.Studio {
		return value
	}
	if value, ok := sent[filter.Key]; ok && b.may(access, filter, destination{}) {
		return value
	}

	return filter.Default
}

// NoChoices refuses a filter without options to read, for who asks.
func NoChoices() error {
	return &failure.Error{Status: http.StatusNotFound, Code: failure.NotFound, Message: "The filter has no options to choose from."}
}
