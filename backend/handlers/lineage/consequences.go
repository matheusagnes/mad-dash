package lineage

import (
	"context"
	"reflect"
	"slices"

	"app/engine/lineage"
	enginemodel "app/engine/model"
	"app/engine/modelcode"
	"app/models"
	"app/semantic"
	"app/services"
)

// Consequence is a part of a model that something uses, and that would not be there any more,
// or a segment that would be about other rows.
type Consequence struct {
	Kind   lineage.Type  `json:"kind"`
	Name   string        `json:"name"`
	Change string        `json:"change"` // removed or changed
	UsedBy []lineage.Ref `json:"usedBy"`
}

// Consequences are the ones of giving a model another definition, as far as the member may know.
func Consequences(ctx context.Context, dataset *models.Dataset, definition enginemodel.Definition) ([]Consequence, error) {
	now, err := semantic.Open(dataset)
	if err != nil {
		return nil, err
	}
	graph, err := build(ctx)
	if err != nil {
		return nil, err
	}
	limits := services.From(ctx).Settings.Lineage
	var all []Consequence
	add := func(kind lineage.Type, change string, names []string) {
		for _, name := range names {
			if used := users(graph, dataset.ULID, kind, name, limits); len(used) > 0 {
				all = append(all, Consequence{kind, name, change, used})
			}
		}
	}
	for _, change := range modelcode.Compare(&modelcode.File{Definition: now.Definition()}, &modelcode.File{Definition: definition}) {
		switch change.Section {
		case "fields":
			add(lineage.Field, "removed", change.Removed)
		case "metrics":
			add(lineage.Metric, "removed", change.Removed)
		case "segments":
			add(lineage.Segment, "removed", change.Removed)
			add(lineage.Segment, "changed", slices.DeleteFunc(change.Changed, func(name string) bool {
				return reflect.DeepEqual(conditions(now.Definition(), name), conditions(definition, name))
			}))
		}
	}

	return all, nil
}

// conditions are nil for a name that is of no segment.
func conditions(definition enginemodel.Definition, name string) []enginemodel.Filter {
	for _, segment := range definition.Segments {
		if segment.Name == name {
			return segment.Filter
		}
	}

	return nil
}

// users are the widgets that use a part of a model. The ones of a segment may do it through a
// metric, which is one of them too.
func users(graph *lineage.Graph, dataset string, kind lineage.Type, name string, limits lineage.Limits) []lineage.Ref {
	id := lineage.ID(kind, dataset+":"+name)
	if kind == lineage.Segment {
		return graph.Reached(id, limits, lineage.Metric, lineage.Widget)
	}

	return graph.Users(id, lineage.Widget)
}
