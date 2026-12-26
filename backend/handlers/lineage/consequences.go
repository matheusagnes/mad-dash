package lineage

import (
	"context"
	"math"
	"net/http"
	"slices"

	"go.laravel.com/model"

	"app/api"
	"app/boards"
	"app/content"
	"app/engine/lineage"
	enginemodel "app/engine/model"
	"app/engine/modelcode"
	"app/engine/sqlgen"
	"app/models"
	"app/permissions"
	"app/semantic"
	"app/tenant"
)

// Consequence is a part of a model that widgets use, and that would not be there any more or
// would give other numbers. Of the kind dataset, it is what the whole model reads.
type Consequence struct {
	Kind   lineage.Type  `json:"kind"`
	Name   string        `json:"name"`
	Change string        `json:"change"` // removed or changed
	UsedBy []lineage.Ref `json:"usedBy"` // the widgets, and the metrics between them and the part
	Hidden int           `json:"hidden"` // the widgets that the member may not know of
}

// MustKeep refuses to give a model another definition when that changes widgets.
func MustKeep(ctx context.Context, may *permissions.Permissions, dataset *models.Dataset, definition enginemodel.Definition) error {
	found, err := consequences(ctx, may, dataset, definition)
	if err != nil || len(found) == 0 {
		return err
	}

	return api.Fail(http.StatusConflict, api.VersionBreaks, "Widgets use something that would not be there any more, or would give other numbers.",
		map[string]any{"consequences": found})
}

func consequences(ctx context.Context, may *permissions.Permissions, dataset *models.Dataset, definition enginemodel.Definition) ([]Consequence, error) {
	now, err := semantic.Open(dataset)
	if err != nil {
		return nil, err
	}
	changes := modelcode.Compare(&modelcode.File{Definition: calculation(now.Definition())}, &modelcode.File{Definition: calculation(definition)})
	if len(changes) == 0 {
		return nil, nil
	}
	graph, shown, err := usersOf(ctx, may, dataset)
	if err != nil {
		return nil, err
	}

	var all []Consequence
	add := func(kind lineage.Type, name, change string, used []lineage.Ref) {
		one := Consequence{Kind: kind, Name: name, Change: change, UsedBy: []lineage.Ref{}}
		widgets := 0
		for _, ref := range used {
			if ref.Type == lineage.Widget {
				widgets++
				if !shown[*ref.ULID] {
					one.Hidden++

					continue
				}
			}
			one.UsedBy = append(one.UsedBy, ref)
		}
		if widgets > 0 {
			all = append(all, one)
		}
	}
	id := lineage.ID(lineage.Dataset, dataset.ULID)
	whole := slices.ContainsFunc(changes, changesAll)
	if whole {
		add(lineage.Dataset, dataset.Name, "changed", graph.Users(id, lineage.Widget))
	}
	for _, change := range changes {
		kind, ok := parts[change.Section]
		if !ok {
			continue
		}
		for _, name := range change.Removed {
			add(kind, name, "removed", graph.Users(lineage.ID(kind, dataset.ULID+":"+name), lineage.Widget))
		}
		if whole {
			continue // every widget is there already
		}
		for _, name := range change.Changed {
			if id := lineage.ID(kind, dataset.ULID+":"+name); graph.Has(id) {
				add(kind, name, "changed", graph.Reached(id, everything, lineage.Metric, lineage.Widget))
			}
		}
	}

	return all, nil
}

var (
	parts      = map[string]lineage.Type{"fields": lineage.Field, "metrics": lineage.Metric, "segments": lineage.Segment}
	everything = lineage.Limits{Depth: math.MaxInt, Nodes: math.MaxInt}
)

// changesAll tells of a change in where the rows come from. One more table is not one: no
// widget reads it yet.
func changesAll(change modelcode.Change) bool {
	switch change.Section {
	case "base", "primary", "statement":
		return true
	case "tables", "joins", "params":
		return change.Removed != nil || slices.ContainsFunc(change.Changed, func(name string) bool { return name != modelcode.Order })
	}

	return false
}

// calculation is a definition without what only says how to show it.
func calculation(d enginemodel.Definition) enginemodel.Definition {
	d.Fields, d.Metrics, d.Segments = slices.Clone(d.Fields), slices.Clone(d.Metrics), slices.Clone(d.Segments)
	for i := range d.Fields {
		f := &d.Fields[i]
		f.Label, f.Description, f.SemanticType, f.FormatOptions = "", "", "", nil
	}
	for i := range d.Metrics {
		m := &d.Metrics[i]
		m.Label, m.Description, m.SemanticType, m.FormatOptions = "", "", "", nil
	}
	for i := range d.Segments {
		d.Segments[i].Label, d.Segments[i].Description = "", ""
	}

	return d
}

// usersOf has the model and every widget of it, also the ones that the member may not know
// of, for their number to be told. shown are the others, by ULID.
func usersOf(ctx context.Context, may *permissions.Permissions, dataset *models.Dataset) (*lineage.Graph, map[string]bool, error) {
	reading := func(query *model.Builder[models.Widget]) *model.Builder[models.Widget] {
		return query.WhereGroup(func(q *model.Builder[models.Widget]) *model.Builder[models.Widget] {
			return q.WhereEq("dataset_id", dataset.ID).OrWhereGroup(func(q *model.Builder[models.Widget]) *model.Builder[models.Widget] {
				return q.WhereRaw("CAST(spec AS TEXT) LIKE ?", "%"+dataset.ULID+"%")
			})
		})
	}
	all, err := reading(tenant.Query[models.Widget](ctx)).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	known, err := reading(content.Query[models.Widget](ctx, may)).Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	// The ULID may be in a spec for something else, as where a click leads.
	another := func(w models.Widget) bool {
		if w.DatasetID != nil && *w.DatasetID == dataset.ID {
			return false
		}
		sources, err := boards.Reads(&w)

		return err == nil && !slices.Contains(sources, sqlgen.Source{Model: dataset.ULID})
	}
	all, known = slices.DeleteFunc(all, another), slices.DeleteFunc(known, another)
	b := newBuilder(ctx)
	// Only who knows the whole model gets here.
	b.scopes = map[int64]*sqlgen.RowScope{dataset.DataSourceID: sqlgen.EveryRow}
	b.addDataset(dataset)
	for i := range all {
		b.addWidget(&all[i])
	}
	b.addAnswers(all)
	shown := map[string]bool{}
	for i := range known {
		shown[known[i].ULID] = true
	}

	return b.graph, shown, nil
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
