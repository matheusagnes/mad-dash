package lineage

import (
	"context"
	"slices"
	"strings"

	"app/content"
	"app/engine/lineage"
	"app/engine/sqlgen"
	"app/lakes"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// Readers is what would stop working without a table: models, widgets and copies in the lake.
type Readers struct {
	Items  []lineage.Ref `json:"items"`
	Hidden int           `json:"hidden"` // what the member may not know of
}

func (r *Readers) add(ref lineage.Ref, known bool) {
	if !known {
		r.Hidden++

		return
	}
	r.Items = append(r.Items, ref)
}

// ReadersOf tells what reads each of the tables of a connection. Only who may read every row of the
// connection may ask.
func ReadersOf(ctx context.Context, may *permissions.Permissions, source *models.DataSource, tables ...string) (map[string]*Readers, error) {
	b := newBuilder(ctx)
	b.scopes = map[int64]*sqlgen.RowScope{source.ID: sqlgen.EveryRow}
	b.addSource(source)
	datasets, err := tenant.Query[models.Dataset](ctx).WhereEq("data_source_id", source.ID).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	widgets, err := tenant.Query[models.Widget](ctx).WhereEq("data_source_id", source.ID).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	for i := range datasets {
		b.addDataset(&datasets[i])
	}
	for i := range widgets {
		b.addWidget(&widgets[i])
	}
	b.addAnswers(widgets)
	copies, err := tenant.Query[models.LakeTable](ctx).WhereEq("data_source_id", source.ID).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}

	knownDatasets, err := content.Query[models.Dataset](ctx, may).WhereEq("data_source_id", source.ID).Pluck[string](ctx, "ulid")
	if err != nil {
		return nil, err
	}
	knownWidgets, err := content.Query[models.Widget](ctx, may).WhereEq("data_source_id", source.ID).Pluck[string](ctx, "ulid")
	if err != nil {
		return nil, err
	}
	mine, err := lakes.Tables(ctx, may)
	if err != nil {
		return nil, err
	}
	knownCopies, err := mine.WhereEq("data_source_id", source.ID).Pluck[string](ctx, "ulid")
	if err != nil {
		return nil, err
	}
	known := slices.Concat(knownDatasets, knownWidgets, knownCopies)

	all := map[string]*Readers{}
	for _, table := range tables {
		readers := &Readers{Items: []lineage.Ref{}}
		all[table] = readers
		if id := lineage.ID(lineage.Table, source.ULID+":"+table); b.graph.Has(id) {
			for _, ref := range b.graph.Reached(id, everything, lineage.Dataset, lineage.Widget) {
				readers.add(ref, slices.Contains(known, *ref.ULID))
			}
		}
		for i := range copies {
			one := &copies[i]
			if strings.TrimPrefix(one.SourceTable, "main.") == table {
				readers.add(lineage.Ref{
					ID: lineage.ID(lineage.Table, one.ULID), Type: lineage.Table, ULID: &one.ULID, Name: one.Label, Href: "/lake/" + one.ULID,
				}, slices.Contains(known, one.ULID))
			}
		}
	}

	return all, nil
}
