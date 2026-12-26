package content

import (
	"context"
	"slices"

	"app/api"
	"app/models"
	"app/permissions"
)

// Subject is a piece of content of any kind.
type Subject struct {
	Item
	Kind        models.Kind
	ULID        string
	Name        string
	Description *string
	Extra       any // what only this kind has to say
}

// Card is a subject in the lists that mix all the kinds.
type Card struct {
	Type         models.Kind `json:"type"`
	ULID         string      `json:"ulid"`
	Name         string      `json:"name"`
	Description  *string     `json:"description"`
	Collection   *Collection `json:"collection"`
	Verification *Badge      `json:"verification"`
	Extra        any         `json:"extra"`
	Marks
	LastSeenAt *string `json:"lastSeenAt,omitzero"` // of the recent ones

	Ref Ref `json:"-"`
}

type loader func(ctx context.Context, may *permissions.Permissions, column string, values []any) ([]Subject, error)

var loaders = map[models.Kind]loader{
	models.DashboardKind: load(func(d *models.Dashboard) Subject {
		return Subject{
			Item: Item{d.ID, permissions.Place{Collection: d.CollectionID}, d.Verification, nil},
			ULID: d.ULID, Name: d.Name, Description: d.Description,
			Extra: struct {
				Slug      string `json:"slug"`
				Published bool   `json:"published"`
			}{d.Slug, d.PublishedAt != nil},
		}
	}),
	models.WidgetKind: load(func(w *models.Widget) Subject {
		return Subject{
			Item: Item{ID: w.ID, Place: permissions.Place{Collection: w.CollectionID, Source: &w.DataSourceID}},
			ULID: w.ULID, Name: w.Name, Description: w.Description, Extra: map[string]string{"kind": w.Kind},
		}
	}),
	models.DatasetKind: load(func(d *models.Dataset) Subject {
		return Subject{
			Item: Item{d.ID, permissions.Place{Collection: d.CollectionID, Source: &d.DataSourceID}, d.Verification, nil},
			ULID: d.ULID, Name: d.Name, Description: d.Description, Extra: map[string]string{"status": d.Status},
		}
	}),
	models.CollectionKind: load(func(c *models.Collection) Subject {
		return Subject{
			Item: Item{ID: c.ID}, ULID: c.ULID, Name: c.Name, Description: c.Description,
			Extra: map[string]*string{"color": c.Color},
		}
	}),
}

func load[M any](describe func(*M) Subject) loader {
	return func(ctx context.Context, may *permissions.Permissions, column string, values []any) ([]Subject, error) {
		rows, err := Query[M](ctx, may).WhereIn(column, values).Get(ctx)
		subjects := make([]Subject, len(rows))
		for i := range rows {
			subjects[i] = describe(&rows[i])
		}

		return subjects, err
	}
}

// Resolve finds a subject the member may know of.
func Resolve(ctx context.Context, may *permissions.Permissions, kind models.Kind, ulid string) (*Subject, error) {
	load := loaders[kind]
	if load == nil {
		return nil, api.NotFound()
	}
	found, err := load(ctx, may, "ulid", []any{ulid})
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, api.NotFound()
	}
	found[0].Kind = kind

	return &found[0], nil
}

// Ref points to a subject.
type Ref struct {
	Kind models.Kind
	ID   int64
}

// Cards reads the subjects in the order given, until there are as many as asked. The ones
// that were deleted or that the member may not know of are left out.
func Cards(ctx context.Context, may *permissions.Permissions, most int, refs []Ref) ([]Card, error) {
	cards := []Card{}
	for part := range slices.Chunk(refs, most) {
		ids := map[models.Kind][]any{}
		for _, ref := range part {
			ids[ref.Kind] = append(ids[ref.Kind], ref.ID)
		}
		found := map[Ref]Card{}
		for kind, ids := range ids {
			load := loaders[kind]
			if load == nil {
				continue
			}
			subjects, err := load(ctx, may, "id", ids)
			if err != nil {
				return nil, err
			}
			described, err := describe(ctx, may, kind, subjects)
			if err != nil {
				return nil, err
			}
			for _, card := range described {
				found[card.Ref] = card
			}
		}
		for _, ref := range part {
			if card, ok := found[ref]; ok {
				cards = append(cards, card)
			}
		}
		if len(cards) >= most {
			return cards[:most], nil
		}
	}

	return cards, nil
}

// Card shows one subject.
func (s *Subject) Card(ctx context.Context, may *permissions.Permissions) (*Card, error) {
	cards, err := describe(ctx, may, s.Kind, []Subject{*s})
	if err != nil {
		return nil, err
	}

	return &cards[0], nil
}

func describe(ctx context.Context, may *permissions.Permissions, kind models.Kind, subjects []Subject) ([]Card, error) {
	items := make([]Item, len(subjects))
	for i := range subjects {
		items[i] = subjects[i].Item
	}
	details, err := Describe(ctx, may, kind, items...)
	if err != nil {
		return nil, err
	}
	cards := make([]Card, len(subjects))
	for i, s := range subjects {
		cards[i] = Card{
			Type: kind, ULID: s.ULID, Name: s.Name, Description: s.Description, Extra: s.Extra,
			Collection: details[i].Collection, Verification: details[i].Verification, Marks: details[i].Marks,
			Ref: Ref{kind, s.ID},
		}
	}

	return cards, nil
}
