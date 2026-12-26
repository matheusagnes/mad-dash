package outside

import (
	"context"
	"net/http"
	"slices"

	"app/api"
	"app/boards"
	"app/customers"
	"app/engine/dashboard"
	"app/engine/writing"
	"app/models"
	"app/tenant"
	"app/writes"
)

// Writable are the targets that the visitor may use. Only the token of an embed names any: a public
// link is of whoever has it.
func (v *Visit) Writable() []string {
	if v.Channel != models.EmbedChannel || v.TokenID == 0 {
		return nil
	}

	return v.writes
}

// Writing is what the visitor may do with a target that is on the dashboard that they see, inside of
// the values that the token locks.
func (v *Visit) Writing(ctx context.Context, ulid string) (*writes.Access, error) {
	if !slices.Contains(v.Writable(), ulid) {
		return nil, api.NotFound()
	}
	document, err := v.Open(ctx)
	if err != nil {
		return nil, err
	}
	held, isThere := columns(document, ulid, v.locked)
	if !isThere {
		return nil, api.NotFound()
	}
	token, err := tenant.Query[models.EmbedToken](ctx).WhereEq("id", v.TokenID).First(ctx)
	if err != nil {
		return nil, err
	}

	access, err := writes.Visitor(ctx, ulid, v.TokenID, token.Subject, held)
	if err != nil {
		return nil, err
	}
	if closed, err := customers.Closed(ctx, v.Dashboard.CollectionID, customers.Parts{Sources: []string{access.Source.ULID}}); err != nil {
		return nil, err
	} else if closed {
		return nil, api.NotFound()
	}

	return access, nil
}

// columns gives the locked values by the columns that they hold. It is false when the target has no
// place on the dashboard, or one of them does not say what each lock is about.
func columns(document *boards.Document, ulid string, locks map[string]any) (map[string]any, bool) {
	held, of, isThere := map[string]any{}, map[string]string{}, false
	for _, item := range document.Layout.Items {
		if item.Note == nil || item.Write != ulid {
			continue
		}
		isThere = true
		for name, value := range locks {
			column := item.Limits[name]
			if column == "" || of[column] != "" && of[column] != name {
				return nil, false
			}
			of[column], held[column] = name, value
		}
	}

	return held, isThere
}

// limits tells whether a lock chooses the rows of a card that the token writes in.
func limits(document *boards.Document, lock string, writes []string) bool {
	return slices.ContainsFunc(document.Layout.Items, func(item dashboard.Item) bool {
		return item.Note != nil && item.Limits[lock] != "" && slices.Contains(writes, item.Write)
	})
}

// mayGiveWriting refuses a token that would write more than who asks for it, or outside of what it
// locks.
func mayGiveWriting(ctx context.Context, document *boards.Document, locks map[string]any, ulid string) error {
	refused := func(reason string) error {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This token cannot write there.",
			map[string]any{"writes": []string{reason}, "ulid": ulid})
	}
	access, err := writes.Find(ctx, ulid)
	if err != nil {
		return refused("exists")
	}
	if !access.Target.Embeds {
		return refused("embeds")
	}
	// The database of a customer is not for the dashboard of another.
	if closed, err := customers.Closed(ctx, document.Dashboard.CollectionID, customers.Parts{Sources: []string{access.Source.ULID}}); err != nil {
		return err
	} else if closed {
		return refused("customer")
	}
	held, isThere := columns(document, ulid, locks)
	if !isThere {
		return refused("place")
	}
	for column := range held {
		if !slices.ContainsFunc(access.Fields, func(f writing.Field) bool { return f.Name == column }) {
			return refused("place")
		}
	}

	return nil
}
