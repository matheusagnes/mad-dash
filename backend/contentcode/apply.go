package contentcode

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/boards"
	"app/content"
	"app/customers"
	"app/engine/modelcode"
	"app/models"
	"app/permissions"
	"app/semantic"
	"app/solutions"
	"app/tenant"
	"app/timelines"
)

// Options are what somebody chose about applying some files.
type Options struct {
	// Prune puts in the trash what no file has.
	Prune bool
	// Publish makes a version of the dashboards whose files say that they are published.
	Publish bool
	// Review is the one of the plan that somebody read. Without it, whatever the plan is now.
	Review string
}

// Apply does what a plan of now says, all of it or nothing.
func Apply(ctx context.Context, may *permissions.Permissions, files modelcode.Files, options Options) (*Plan, error) {
	var plan *Plan
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		w, err := prepare(ctx, may, files, options.Prune)
		if err != nil {
			return err
		}
		plan = w.plan
		if options.Review != "" && options.Review != plan.Review {
			return api.Fail(http.StatusConflict, api.VersionConflict, "Something changed since the plan was made. Read it again.", map[string]string{"reason": "review_stale"})
		}
		if !plan.CanApply {
			return refusal(plan)
		}
		if err := w.write(ctx); err != nil {
			return err
		}
		if options.Publish {
			if err := w.publish(ctx); err != nil {
				return err
			}
		}
		plan.Applied = true
		if plan.Counts[string(modelcode.Created)]+plan.Counts[string(modelcode.Updated)]+plan.Counts[string(modelcode.Removed)]+plan.Published == 0 {
			return nil
		}

		return audit.Record(ctx, models.ContentApplied, audit.OfOrganization(ctx), audit.Details{
			"created": plan.Counts[string(modelcode.Created)], "updated": plan.Counts[string(modelcode.Updated)],
			"removed": plan.Counts[string(modelcode.Removed)], "published": plan.Published,
		})
	})
	if db.IsUniqueViolation(err) {
		return nil, api.Fail(http.StatusConflict, api.VersionConflict, "Somebody else created one of these in the meantime. Try again.")
	}

	return plan, err
}

func refusal(plan *Plan) error {
	var conflicts []any
	for _, entry := range plan.Entries {
		if entry.Status == modelcode.Conflict {
			conflicts = append(conflicts, map[string]any{"kind": entry.Kind, "key": entry.Key, "error": entry.Error})
		}
	}

	return refuse(fmt.Sprintf("%d files cannot be applied.", len(conflicts)), "reason", "conflicts", "conflicts", conflicts)
}

// write goes from what leads to nothing to what leads to the rest.
func (w *work) write(ctx context.Context) error {
	for _, step := range []func(context.Context) error{
		w.writeCollections, w.writeThemes, w.writeMaps, w.locate, w.writeModels, w.beginBoards, w.writeTimelines, w.writeCards, w.writeBoards,
		w.writeSnippets, w.writeTerms, w.remove,
	} {
		if err := step(ctx); err != nil {
			return err
		}
	}

	return nil
}

func (w *work) writeCollections(ctx context.Context) error {
	for _, slug := range sorted(w.collections.next) {
		if err := w.writeCollection(ctx, slug); err != nil {
			return err
		}
	}

	return nil
}

// writeCollection makes the one around it first.
func (w *work) writeCollection(ctx context.Context, slug string) error {
	next := w.collections.next[slug]
	if now := w.collections.stored[slug]; next == nil || now != nil {
		if next == nil || next == now {
			return nil
		}

		return model.Update(ctx, &now.Collection, db.Values{"name": next.Name, "description": next.Description, "color": next.Color, "official": next.Official})
	}
	if next.parent != "" {
		if err := w.writeCollection(ctx, next.parent); err != nil {
			return err
		}
		around := w.collections.stored[next.parent]
		next.ParentID, next.CustomerID = &around.ID, around.CustomerID
	}
	next.CreatedBy = tenant.Author(ctx)
	if err := customers.CreateFolder(ctx, &next.Collection); err != nil {
		return err
	}
	w.collections.stored[slug] = next

	return nil
}

// moving saves something that may go to another collection. The trail has it when it opens.
func (w *work) moving(ctx context.Context, kind models.Kind, id int64, from, to *int64, subject audit.Subject, save func(ctx context.Context) error) error {
	if from == to || from != nil && to != nil && *from == *to {
		return save(ctx)
	}
	move, err := content.Between(ctx, w.may, kind, id, from, to)
	if err != nil {
		return err
	}

	return move.Write(ctx, subject, save)
}

func (w *work) writeThemes(ctx context.Context) error {
	for _, name := range sorted(w.themes.next) {
		next, now := w.themes.next[name], w.themes.stored[name]
		if now == nil {
			if err := tenant.Create(ctx, next); err != nil {
				return err
			}
			if err := audit.Record(ctx, models.ThemeCreated, audit.OfTheme(next), nil); err != nil {
				return err
			}

			continue
		}
		err := audit.Change(ctx, models.ThemeChanged, audit.OfTheme(now), nil, func(ctx context.Context) error {
			return model.Update(ctx, now, db.Values{"body_json": next.Body})
		})
		if err != nil {
			return err
		}
	}

	return nil
}

func (w *work) writeMaps(ctx context.Context) error {
	for _, name := range sorted(w.maps.next) {
		next, now := w.maps.next[name], w.maps.stored[name]
		if now != nil {
			if err := model.Update(ctx, now, db.Values{"drawing": next.Drawing, "places": next.Places}); err != nil {
				return err
			}

			continue
		}
		next.CreatedBy = tenant.Author(ctx)
		if err := tenant.Create(ctx, next); err != nil {
			return err
		}
		w.slugs.Maps[next.ULID], w.ulids.Maps[ofMap+name] = ofMap+name, next.ULID
	}

	return nil
}

func (w *work) locate(ctx context.Context) error {
	w.folders, w.looks = map[string]int64{}, map[string]int64{}
	err := each(ctx, tenant.Query[models.Collection](ctx), func(one *models.Collection) { w.folders[one.Slug] = one.ID })
	if err != nil {
		return err
	}

	return each(ctx, tenant.Query[models.Theme](ctx), func(one *models.Theme) { w.looks[one.Name] = one.ID })
}

func idOf(ids map[string]int64, name string) *int64 {
	if id, ok := ids[name]; ok {
		return &id
	}

	return nil
}

func (w *work) writeModels(ctx context.Context) error {
	if err := w.models.Apply(ctx, w.modelPlan); err != nil {
		return err
	}
	// A model may name a collection that has no file, and then makes it.
	if err := w.locate(ctx); err != nil {
		return err
	}

	return each(ctx, tenant.Query[models.Dataset](ctx), func(one *models.Dataset) {
		w.datasets[one.Slug] = one
		w.slugs.Models[one.ULID], w.ulids.Models[one.Slug] = one.Slug, one.ULID
	})
}

// beginBoards creates the dashboards still empty, for the cards and the timelines to lead to.
func (w *work) beginBoards(ctx context.Context) error {
	for _, slug := range sorted(w.boards.next) {
		if w.boards.stored[slug] != nil {
			continue
		}
		next := w.boards.next[slug]
		created := &board{Dashboard: models.Dashboard{Name: next.Name, Slug: slug, Description: next.Description}}
		if err := boards.Create(ctx, &created.Dashboard); err != nil {
			return err
		}
		w.boards.stored[slug] = created
		w.slugs.Boards[created.ULID], w.ulids.Boards[slug] = slug, created.ULID
	}

	return nil
}

func (w *work) writeTimelines(ctx context.Context) error {
	if len(w.timelines.next) == 0 {
		return nil
	}
	for _, slug := range sorted(w.timelines.next) {
		next, now := w.timelines.next[slug], w.timelines.stored[slug]
		next.DashboardID, next.DatasetID = nil, nil
		if next.dashboard != "" {
			next.DashboardID = &w.boards.stored[next.dashboard].ID
		}
		if next.model != "" {
			next.DatasetID = &w.datasets[next.model].ID
		}
		if now == nil {
			next.CreatedBy = tenant.Author(ctx)
			if err := timelines.Create(ctx, &next.Timeline); err != nil {
				return err
			}
			w.timelineSlugs[next.ULID], w.timelineULIDs[slug] = slug, next.ULID
		} else if err := model.Update(ctx, &now.Timeline, db.Values{
			"name": next.Name, "description": next.Description, "icon": next.Icon, "color": next.Color, "archived": next.Archived,
			"dashboard_id": next.DashboardID, "dataset_id": next.DatasetID,
		}); err != nil {
			return err
		}
		if err := writeEvents(ctx, next, now); err != nil {
			return err
		}
	}

	return timelines.Changed(ctx)
}

// writeEvents leaves alone the ones that are the same.
func writeEvents(ctx context.Context, next, now *events) error {
	same := func(e *models.TimelineEvent) string {
		written, _ := json.Marshal([]any{e.OccurredAt.UTC(), e.AllDay, e.Title, e.Description, e.Icon, e.Color})

		return string(written)
	}
	kept := map[string][]int64{}
	if now != nil {
		for i := range now.list {
			key := same(&now.list[i])
			kept[key] = append(kept[key], now.list[i].ID)
		}
	}
	for i := range next.list {
		event := &next.list[i]
		if key := same(event); len(kept[key]) > 0 {
			kept[key] = kept[key][1:]

			continue
		}
		event.TimelineID, event.CreatedBy = next.ID, tenant.Author(ctx)
		if err := tenant.Create(ctx, event); err != nil {
			return err
		}
	}
	var gone []int64
	for _, ids := range kept {
		gone = append(gone, ids...)
	}
	if gone == nil {
		return nil
	}
	_, err := tenant.Query[models.TimelineEvent](ctx).WhereIn("id", gone).Update(ctx, inTrash(ctx))

	return err
}

func inTrash(ctx context.Context) db.Values {
	return db.Values{"deleted_at": date.Now(ctx), "deleted_by": tenant.Author(ctx)}
}

// writeCards reads the files again: now the ULIDs of what they lead to are the real ones.
func (w *work) writeCards(ctx context.Context) error {
	w.unsaved = nil
	waiting := map[string]bool{} // the ones that are not there yet
	for slug := range w.cards.next {
		waiting[slug] = w.cards.stored[slug] == nil
	}
	var again []item
	for _, it := range w.items[Cards] {
		if w.cards.next[it.key] == nil {
			continue
		}
		now := w.cards.stored[it.key]
		next, err := w.readCard(ctx, it, now)
		if err != nil {
			return err
		}
		next.CollectionID = idOf(w.folders, next.collection)
		if next.dashboard != "" {
			next.CollectionID = w.boards.stored[next.dashboard].CollectionID // and it goes on with it
		}
		written, _ := it.document.Get("spec")
		if _, goals := solutions.CardsRead(written); slices.ContainsFunc(goals, func(slug string) bool { return waiting[slug] }) {
			again = append(again, it) // two cards may be the goals of each other
		}
		if now != nil {
			save := func(ctx context.Context) error { return boards.SaveWidget(ctx, &now.Widget, &next.Widget) }
			if next.dashboard != "" {
				err = save(ctx)
			} else {
				err = w.moving(ctx, models.WidgetKind, now.ID, now.CollectionID, next.CollectionID, audit.OfWidget(&now.Widget), save)
			}
			if err != nil {
				return err
			}

			continue
		}
		if err := boards.CreateWidget(ctx, &next.Widget); err != nil {
			return err
		}
		w.slugs.Widgets[next.ULID], w.ulids.Widgets[it.key] = it.key, next.ULID
		w.cards.stored[it.key], waiting[it.key] = next, false
	}
	for _, it := range again {
		now := w.cards.stored[it.key]
		next, err := w.readCard(ctx, it, now)
		if err != nil {
			return err
		}
		if err := boards.SaveWidget(ctx, &now.Widget, &next.Widget); err != nil {
			return err
		}
	}

	return nil
}

func (w *work) writeBoards(ctx context.Context) error {
	for _, it := range w.items[Dashboards] {
		if w.boards.next[it.key] == nil {
			continue
		}
		now := w.boards.stored[it.key]
		next, err := w.readBoard(ctx, it, now)
		if err != nil {
			return err
		}
		next.CollectionID, next.ThemeID = idOf(w.folders, next.collection), idOf(w.looks, next.theme)
		err = w.moving(ctx, models.DashboardKind, now.ID, now.CollectionID, next.CollectionID, audit.OfDashboard(&now.Dashboard), func(ctx context.Context) error {
			return boards.Save(ctx, &now.Dashboard, &next.Dashboard)
		})
		if err != nil {
			return err
		}
	}

	return nil
}

func (w *work) writeSnippets(ctx context.Context) error {
	for _, name := range sorted(w.snippets.next) {
		next, now := w.snippets.next[name], w.snippets.stored[name]
		next.CollectionID = idOf(w.folders, next.collection)
		var err error
		if now == nil {
			next.CreatedBy = tenant.Author(ctx)
			err = tenant.Create(ctx, &next.SQLSnippet)
		} else {
			err = w.moving(ctx, models.SnippetKind, now.ID, now.CollectionID, next.CollectionID, audit.OfSnippet(&now.SQLSnippet), func(ctx context.Context) error {
				return model.Update(ctx, &now.SQLSnippet, db.Values{"description": next.Description, "sql": next.SQL, "collection_id": next.CollectionID})
			})
		}
		if err != nil {
			return err
		}
	}

	return nil
}

func (w *work) writeTerms(ctx context.Context) error {
	for _, name := range sorted(w.terms.next) {
		next, now := w.terms.next[name], w.terms.stored[name]
		var err error
		if now == nil {
			next.CreatedBy = tenant.Author(ctx)
			err = tenant.Create(ctx, next)
		} else {
			err = model.Update(ctx, now, db.Values{"definition": next.Definition})
		}
		if err != nil {
			return err
		}
	}

	return nil
}

// remove puts in the trash what no file has, when somebody asked for it. The dashboards go
// first: a card that goes away leaves the ones that show it.
func (w *work) remove(ctx context.Context) error {
	if !w.prune {
		return nil
	}
	w.gone = map[string]bool{}
	for _, kind := range []Kind{Dashboards, Cards, Timelines, Snippets, Glossary, Maps, Models} {
		for _, entry := range w.plan.Entries {
			if entry.Kind != kind || entry.Status != modelcode.Removed {
				continue
			}
			if kind == Cards && w.gone[w.cards.stored[entry.Key].dashboard] {
				continue // it went with its dashboard, and comes back with it
			}
			if err := w.removeOne(ctx, kind, entry.Key); err != nil {
				return err
			}
		}
	}

	return nil
}

func (w *work) removeOne(ctx context.Context, kind Kind, key string) error {
	switch kind {
	case Dashboards:
		w.gone[key] = true

		return boards.Delete(ctx, &w.boards.stored[key].Dashboard)
	case Cards:
		return boards.DeleteWidget(ctx, w.may, &w.cards.stored[key].Widget)
	case Timelines:
		gone := w.timelines.stored[key]
		if _, err := tenant.Query[models.TimelineEvent](ctx).WhereEq("timeline_id", gone.ID).Update(ctx, inTrash(ctx)); err != nil {
			return err
		}
		if err := model.Update(ctx, &gone.Timeline, inTrash(ctx)); err != nil {
			return err
		}

		return timelines.Changed(ctx)
	case Snippets:
		return model.Update(ctx, &w.snippets.stored[key].SQLSnippet, inTrash(ctx))
	case Maps:
		return model.Update(ctx, w.maps.stored[key], inTrash(ctx))
	case Glossary:
		return model.Update(ctx, w.terms.stored[key], inTrash(ctx))
	default:
		return semantic.Delete(ctx, w.models.Stored(key))
	}
}

// publish shows to the readers what the files say that they should see.
func (w *work) publish(ctx context.Context) error {
	for _, it := range w.items[Dashboards] {
		if published, _ := it.document.Get("published"); published != true {
			continue
		}
		// Its cards may have been saved after it was read.
		found, err := tenant.Query[models.Dashboard](ctx).WhereEq("slug", it.key).First(ctx)
		if err != nil {
			return err
		}
		_, again, err := boards.Publish(ctx, &found, nil)
		if err != nil {
			return err
		}
		if !again {
			w.plan.Published++
		}
	}

	return nil
}
