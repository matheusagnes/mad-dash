package writes

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"go.laravel.com/crypt"
	"go.laravel.com/model"

	"app/api"
	"app/engine/ordered"
	"app/engine/writing"
	"app/models"
	"app/tenant"
)

// Past is something that was written, for who may see it.
type Past struct {
	ULID    string  `json:"ulid"`
	Kind    string  `json:"kind"`
	Status  string  `json:"status"`
	By      *string `json:"by"`
	At      *string `json:"at"`
	Entries []Entry `json:"entries"`
	// Undoable is false for what was undone, and for what cannot be.
	Undoable bool `json:"undoable"`
	Undone   bool `json:"undone"`
}

// Changes are the last ones of a target. Each person has their own, and administrators who see every
// row have everybody's.
func (a *Access) Changes(ctx context.Context) *model.Builder[models.WriteChange] {
	query := tenant.Query[models.WriteChange](ctx).WhereEq("write_target_id", a.Target.ID).OrderByDesc("id")
	switch {
	case a.Undoes:
		return query
	case a.by.token != nil:
		return query.WhereEq("embed_token_id", *a.by.token)
	}

	return query.WhereEq("user_id", tenant.UserID(ctx))
}

// Tell reads the values of some changes, without the fields that the person may not know of.
func (a *Access) Tell(ctx context.Context, changes ...models.WriteChange) ([]Past, error) {
	ids := make([]int64, len(changes))
	for i := range changes {
		ids[i] = changes[i].ID
	}
	undone, err := tenant.Query[models.WriteChange](ctx).WhereIn("undoes_id", ids).Pluck[int64](ctx, "undoes_id")
	if err != nil {
		return nil, err
	}
	past := make([]Past, len(changes))
	for i := range changes {
		change := &changes[i]
		entries, err := entriesOf(ctx, change)
		if err != nil {
			return nil, err
		}
		past[i] = Past{
			ULID: change.ULID, Kind: change.Kind, Status: change.Status, By: change.UserName, At: api.Time(&change.CreatedAt),
			Entries: entries, Undone: slices.Contains(undone, change.ID),
		}
		past[i].Undoable = !past[i].Undone && undoable(change, entries) == ""
		for j := range entries {
			entries[j].Version, entries[j].Before, entries[j].After = "", a.known(entries[j].Before), a.known(entries[j].After)
		}
	}

	return past, nil
}

func (a *Access) known(values map[string]any) map[string]any {
	for name := range values {
		if a.field(name) == nil {
			delete(values, name)
		}
	}

	return values
}

func entriesOf(ctx context.Context, change *models.WriteChange) ([]Entry, error) {
	text, err := crypt.DecryptString(ctx, change.Entries)
	if err != nil {
		return nil, fmt.Errorf("the change %s cannot be read: %w", change.ULID, err)
	}
	decoded, err := ordered.Decode([]byte(text))
	if err != nil {
		return nil, err
	}
	list, _ := decoded.([]any)
	entries := make([]Entry, len(list))
	for i, item := range list {
		values := func(name string) map[string]any {
			var found map[string]any
			for key, value := range ordered.Entries(get(item, name)) {
				if found == nil {
					found = map[string]any{}
				}
				found[key] = value
			}

			return found
		}
		entry := Entry{Before: values("before"), After: values("after")}
		entry.Do, _ = get(item, "do").(string)
		entry.Key, _ = get(item, "key").([]any)
		entry.Version, _ = get(item, "version").(string)
		entry.Whole, _ = get(item, "whole").(bool)
		entries[i] = entry
	}

	return entries, nil
}

func get(object any, name string) any {
	item, _ := object.(*ordered.Map)
	if item == nil {
		return nil
	}
	value, _ := item.Get(name)

	return value
}

// Why something stays as it was written.
const (
	NotRows  = "kind"
	NotDone  = "status"
	NotWhole = "columns" // the row had more than what is known of it
)

func undoable(change *models.WriteChange, entries []Entry) string {
	switch {
	case change.Kind != models.WriteRows:
		return NotRows
	case change.Status != models.WriteDone:
		return NotDone
	case slices.ContainsFunc(entries, func(e Entry) bool { return e.Do == Delete && !e.Whole }):
		return NotWhole
	}

	return ""
}

// Undo puts the rows back as they were, while they still are as the change left them. It takes no
// permission to create or to delete: it leaves nothing that was not there before.
func (a *Access) Undo(ctx context.Context, ulid string) (*models.WriteChange, error) {
	if a.Target.Kind != models.WriteTable {
		return nil, api.NotFound()
	}
	past, err := a.Changes(ctx).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, err
	}
	entries, err := entriesOf(ctx, &past)
	if err != nil {
		return nil, err
	}
	if reason := undoable(&past, entries); reason != "" {
		return nil, stays(reason)
	}
	undo := models.WriteChange{Kind: models.WriteUndo, RequestKey: "undo:" + past.ULID, UndoesID: &past.ID}

	return a.write(ctx, undo, nil, func(t *table) ([]Entry, error) {
		if t.source != past.DataSourceID {
			return nil, conflict(0, Gone) // it was in the database of another customer
		}
		undone := make([]Entry, 0, len(entries))
		for i, entry := range slices.Backward(entries) {
			back, err := t.undo(i, entry)
			if err != nil {
				return nil, err
			}
			undone = append(undone, back)
		}

		return undone, nil
	})
}

func stays(reason string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.WriteUnavailable, "This cannot be undone.", map[string]string{"reason": "undo_" + reason})
}

func (t *table) undo(at int, entry Entry) (Entry, error) {
	keys := key(t.access.Target)
	if len(entry.Key) != len(keys) {
		return Entry{}, stays(NotWhole)
	}
	key, ok := t.typed(keys, entry.Key)
	if !ok {
		return Entry{}, stays(NotWhole)
	}
	if entry.Do == Delete {
		values, ok := t.back(t.columns, entry.Before)
		if !ok {
			return Entry{}, stays(NotWhole)
		}
		back := Entry{Do: Create, Key: key}
		if err := t.do(t.Table.Again(t.columns, values)); err != nil {
			return back, err
		}

		return back, t.keep(at, &back, key)
	}

	row, err := t.read(key, true)
	if err != nil {
		return Entry{}, err
	}
	if row == nil {
		return Entry{}, conflict(at, Gone)
	}
	if version, err := writing.Version(t.columns, row); err != nil {
		return Entry{}, err
	} else if version != entry.Version {
		return Entry{}, conflict(at, Changed)
	}
	if entry.Do == Create {
		return Entry{Do: Delete, Key: key, Before: t.values(row)}, t.do(t.Table.Delete(key, t.access.only))
	}
	changed := slices.DeleteFunc(slices.Clone(t.columns), func(name string) bool {
		before, isKnown := entry.Before[name]

		return !isKnown || before == entry.After[name]
	})
	back := Entry{Do: Update, Key: key, Before: t.values(row)}
	if len(changed) > 0 {
		values, ok := t.back(changed, entry.Before)
		if !ok {
			return Entry{}, stays(NotWhole)
		}
		if err := t.do(t.Table.Update(changed, values, key, t.access.only)); err != nil {
			return back, err
		}
	}

	return back, t.keep(at, &back, key)
}

// back gives the values of some columns as they were.
func (t *table) back(columns []string, before map[string]any) ([]any, bool) {
	fields, read := make([]writing.Field, len(columns)), make([]any, len(columns))
	for i, name := range columns {
		value, isKnown := before[name]
		if !isKnown {
			return nil, false
		}
		fields[i], read[i] = t.fields[slices.Index(t.columns, name)], value
	}

	return t.typed(fields, read)
}
