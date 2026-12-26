package modelcode

import (
	"encoding/json/v2"
	"slices"

	"app/engine/model"
)

// Change says which part of a model is not the same, and never what is in it: it goes to
// the browser, where the SELECT of a model does not belong.
type Change struct {
	Section string   `json:"section"`
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
	Changed []string `json:"changed,omitempty"`
}

// Order is what changed in a section that has the same parts in another order.
const Order = "(order)"

// Compare takes what is stored and what a checked file says.
func Compare(stored, incoming *File) []Change {
	var changes []Change
	a, b := stored.Definition, incoming.Definition
	for _, part := range []struct {
		section  string
		old, new any
	}{
		{"name", stored.Name, incoming.Name},
		{"description", stored.Description, incoming.Description},
		{"source", stored.Source, incoming.Source},
		{"collection", stored.Collection, incoming.Collection},
		{"status", stored.Status, incoming.Status},
		{"base", a.Base, b.Base},
		{"primary", a.Primary, b.Primary},
		{"statement", a.SQL, b.SQL},
	} {
		if part.old != part.new {
			changes = append(changes, Change{Section: part.section})
		}
	}

	changes = append(changes, slices.Concat(
		compare("tables", a.Tables, b.Tables, func(t model.Table) string { return t.Alias }),
		compare("joins", a.Joins, b.Joins, func(j model.Join) string { return j.Left + "→" + j.Right }),
		compare("fields", a.Fields, b.Fields, func(f model.Field) string { return f.Name }),
		compare("metrics", a.Metrics, b.Metrics, func(m model.Metric) string { return m.Name }),
		compare("segments", a.Segments, b.Segments, func(s model.Segment) string { return s.Name }),
		compare("params", a.Params, b.Params, func(p model.Param) string { return p.Name }),
	)...)
	if !same(stored.Materialization, incoming.Materialization) {
		changes = append(changes, Change{Section: "materialization"})
	}

	return changes
}

func compare[T any](section string, stored, incoming []T, name func(T) string) []Change {
	change := Change{Section: section}
	before, after := map[string]T{}, map[string]bool{}
	for _, item := range stored {
		before[name(item)] = item
	}
	for _, item := range incoming {
		after[name(item)] = true
		if old, ok := before[name(item)]; !ok {
			change.Added = append(change.Added, name(item))
		} else if !same(old, item) {
			change.Changed = append(change.Changed, name(item))
		}
	}
	for _, item := range stored {
		if !after[name(item)] {
			change.Removed = append(change.Removed, name(item))
		}
	}

	if change.Added == nil && change.Removed == nil && change.Changed == nil {
		if slices.EqualFunc(stored, incoming, func(a, b T) bool { return name(a) == name(b) }) {
			return nil
		}
		change.Changed = []string{Order} // the columns of a preview follow it
	}

	return []Change{change}
}

// same compares what would be stored: 1 and 1.0 are one number there.
func same(a, b any) bool {
	x, errX := json.Marshal(a, json.Deterministic(true))
	y, errY := json.Marshal(b, json.Deterministic(true))

	return errX == nil && errY == nil && string(x) == string(y)
}
