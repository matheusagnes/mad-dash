package trash

import (
	"context"

	"go.laravel.com/db"

	"app/boards"
	"app/tenant"
)

// Note is a consequence of deleting something, or of bringing it back. The studio has the
// words, by the key.
type Note struct {
	Key   string `json:"key"`
	Count int    `json:"count,omitzero"`

	// keeps is for what would hurt who still uses it, if it was erased.
	keeps bool
}

// Kept tells whether the item stays in the trash for as long as things are like this.
func Kept(notes []Note) bool { return keeper(notes) != nil }

func keeper(notes []Note) *Note {
	for i := range notes {
		if notes[i].keeps {
			return &notes[i]
		}
	}

	return nil
}

// Describe is what the studio shows beside the items, which are of any kind.
func Describe(ctx context.Context, items []Item) (map[string][]Note, error) {
	of := map[string][]Item{}
	for _, item := range items {
		of[item.Kind] = append(of[item.Kind], item)
	}
	all := map[string][]Note{}
	for name, items := range of {
		notes, err := describe(ctx, name, items, false)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			all[item.ULID] = notes[item.ID]
		}
	}

	return all, nil
}

// describe tells, by id, what happened to the items of a kind, or what happens as they
// come back.
func describe(ctx context.Context, name string, items []Item, back bool) (map[int64][]Note, error) {
	d := &describer{ctx: ctx, items: items, back: back, notes: map[int64][]Note{}}
	for _, item := range items {
		d.ids = append(d.ids, item.ID)
		d.notes[item.ID] = []Note{}
		if item.WaitsFor != nil {
			d.add(item.ID, Note{Key: name + ".parentTrashed"})
		}
	}
	switch name {
	case "dashboard":
		d.dashboards()
	case "widget":
		d.widgets()
	case "dataset":
		d.count(d.tell("dataset.widgets", "dataset.reenabled"), d.readers("widgets", "dataset_id"))
		d.count(d.tell("dataset.sources", "dataset.sourcesBack"), d.asking("datasets"))
	case "datasource":
		d.count(d.tell("datasource.widgets", "datasource.reenabled"), d.readers("widgets", "data_source_id"))
		d.closedReports("w.data_source_id", "datasource.closedReports")
		if !back {
			d.count("datasource.datasets", d.readers("datasets", "data_source_id"))
		}
		d.grants("data_sources", "datasource.grantsLost")
	case "collection":
		d.collections()
	case "channel":
		for _, id := range d.ids {
			d.add(id, Note{Key: "channel.detached"})
		}
	case "goal":
		for _, id := range d.ids {
			d.add(id, Note{Key: d.tell("goal.cards", "goal.back")})
		}
	case "letterhead":
		for _, id := range d.ids {
			d.add(id, Note{Key: "letterhead.reports"})
		}
	case "region":
		for _, id := range d.ids {
			d.add(id, Note{Key: "region.cards"})
		}
	case "timeline":
		d.count("timeline.events", db.Table("timeline_events as e").Join("timelines as t", "t.id", "=", "e.timeline_id").
			WhereColumn("e.deleted_at", "=", "t.deleted_at").
			WhereEq("e.organization_id", tenant.Organization(ctx).ID).WhereIn("e.timeline_id", d.ids).
			Select("e.timeline_id as id").SelectRaw("COUNT(*) as amount").GroupBy("e.timeline_id"))
	}

	return d.notes, d.err
}

type describer struct {
	ctx   context.Context
	items []Item
	ids   []int64
	back  bool
	notes map[int64][]Note
	err   error
}

func (d *describer) add(id int64, note Note) { d.notes[id] = append(d.notes[id], note) }

func (d *describer) tell(gone, back string) string {
	if d.back {
		return back
	}

	return gone
}

type counted struct {
	ID     int64
	Amount int
}

func (d *describer) counts(query *db.Query) map[int64]int {
	if d.err != nil {
		return nil
	}
	rows, err := query.Get[counted](d.ctx)
	if d.err = err; err != nil {
		return nil
	}
	counts := map[int64]int{}
	for _, row := range rows {
		counts[row.ID] += row.Amount
	}

	return counts
}

func (d *describer) count(key string, query *db.Query) {
	for id, amount := range d.counts(query) {
		d.add(id, Note{Key: key, Count: amount})
	}
}

// readers counts the rows of a table, not deleted, that name the items.
func (d *describer) readers(table, column string) *db.Query {
	return db.Table(table).WhereEq("organization_id", tenant.Organization(d.ctx).ID).WhereNull("deleted_at").
		WhereIn(column, d.ids).Select(column + " as id").SelectRaw("COUNT(*) as amount").GroupBy(column)
}

// asking counts the widgets, not deleted, whose question reads the items as another source.
func (d *describer) asking(table string) *db.Query {
	return db.Table(table+" as t").JoinOn("widgets as w", func(on *db.Query) *db.Query {
		return on.WhereColumn("w.organization_id", "=", "t.organization_id")
	}).WhereEq("t.organization_id", tenant.Organization(d.ctx).ID).WhereIn("t.id", d.ids).WhereNull("w.deleted_at").
		WhereRaw("CAST(w.spec AS TEXT) LIKE '%' || t.ulid || '%'").
		Select("t.id").SelectRaw("COUNT(*) as amount").GroupBy("t.id")
}

// grants warns that who had access has to get it again.
func (d *describer) grants(table, key string) map[int64]bool {
	restricted := map[int64]bool{}
	if d.err != nil {
		return restricted
	}
	var ids []int64
	ids, d.err = db.Table(table).WhereEq("organization_id", tenant.Organization(d.ctx).ID).
		WhereIn("id", d.ids).WhereEq("restricted", true).Pluck[int64](d.ctx, "id")
	for _, id := range ids {
		restricted[id] = true
		if d.back {
			d.add(id, Note{Key: key})
		}
	}

	return restricted
}

func (d *describer) dashboards() {
	for _, item := range d.items {
		if d.err != nil {
			return
		}
		var missing int
		if missing, d.err = boards.InTrash(d.ctx, item.ID); missing > 0 {
			d.add(item.ID, Note{Key: "dashboard.trashedWidgets", Count: missing})
		}
	}
}

// closedReports are kept until somebody deletes them, and not because of a date.
func (d *describer) closedReports(column, key string) {
	if d.back {
		return
	}
	for id, amount := range d.counts(db.Table("closed_reports as c").Join("widgets as w", "w.id", "=", "c.widget_id").
		WhereEq("c.organization_id", tenant.Organization(d.ctx).ID).WhereIn(column, d.ids).
		Select(column + " as id").SelectRaw("COUNT(*) as amount").GroupBy(column)) {
		d.add(id, Note{Key: key, Count: amount, keeps: true})
	}
}

func (d *describer) widgets() {
	d.closedReports("w.id", "widget.closedReports")
	organization := tenant.Organization(d.ctx).ID
	holding := func(document string) *db.Query {
		return db.Table("widgets as w").JoinOn("dashboards as b", func(on *db.Query) *db.Query {
			return on.WhereColumn("b.organization_id", "=", "w.organization_id")
		}).WhereEq("w.organization_id", organization).WhereIn("w.id", d.ids).
			WhereRaw("CAST(" + document + " AS TEXT) LIKE '%' || w.ulid || '%'").
			Select("w.id").SelectRaw("COUNT(*) as amount").GroupBy("w.id")
	}
	if !d.back {
		published := d.counts(holding("v.snapshot").Join("dashboard_versions as v", "v.id", "=", "b.published_version_id").
			WhereNull("b.deleted_at"))
		for id, amount := range published {
			d.add(id, Note{Key: "widget.published", Count: amount, keeps: true})
		}
	}
	d.count(d.tell("widget.sources", "widget.sourcesBack"), d.asking("widgets"))
	drafts := d.counts(holding("b.layout_json"))
	for _, id := range d.ids {
		if amount := drafts[id]; amount > 0 {
			d.add(id, Note{Key: "widget.returns", Count: amount})
		} else {
			d.add(id, Note{Key: "widget.reattach"})
		}
	}
}

// collections: what was in one is in the one around it, or out of any, unless it was restricted.
// Then it stayed inside, and would open to more people without the collection.
func (d *describer) collections() {
	inside := map[int64]int{}
	for table, column := range map[string]string{
		"dashboards": "collection_id", "widgets": "collection_id", "datasets": "collection_id", "collections": "parent_id", "sql_snippets": "collection_id",
	} {
		found := d.counts(db.Table(table).WhereEq("organization_id", tenant.Organization(d.ctx).ID).WhereIn(column, d.ids).
			Select(column + " as id").SelectRaw("COUNT(*) as amount").GroupBy(column))
		for id, amount := range found {
			inside[id] += amount
		}
	}
	restricted := d.grants("collections", "collection.grantsLost")
	for _, id := range d.ids {
		if amount := inside[id]; amount > 0 {
			d.add(id, Note{Key: d.tell("collection.holds", "collection.returns"), Count: amount, keeps: restricted[id]})
		} else {
			d.add(id, Note{Key: "collection.uncollected"})
		}
	}
}
