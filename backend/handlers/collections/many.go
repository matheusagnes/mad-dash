package collections

import (
	"context"
	"errors"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/audit"
	"app/boards"
	"app/content"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/permissions"
	"app/semantic"
	"app/tenant"
)

// most is how many things go together. All of them do, or none.
const most = "200"

type done struct {
	Count int `json:"count"`
}

// MoveMany files several things in a folder, or in none.
func MoveMany(r *web.Request) *web.Response {
	data, may, err := chosen(r, content.MoveFields...)
	if err != nil {
		return web.Fail(err)
	}
	if !data.Has("collectionUlid") {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "Say which folder, or null for none.",
			map[string]string{"field": "collectionUlid"}))
	}
	folder, confirmed := data.String("collectionUlid"), data.Bool("confirmAccess")
	var opens *content.Opening
	move := func(ctx context.Context, item *content.Subject) error {
		err := moveOne(ctx, may, item, folder, confirmed)
		// Somebody says yes once, to all that opens.
		if failure, ok := errors.AsType[*api.Error](err); ok && failure.Code == api.AccessOpens {
			more, _ := failure.Details.(*content.Opening)
			opens = opens.And(more)

			return nil
		}

		return err
	}

	return all(r, data, may, move, func() error { return content.MustConfirm(opens, confirmed) })
}

func moveOne(ctx context.Context, may *permissions.Permissions, item *content.Subject, folder string, confirmed bool) error {
	if item.Kind == models.CollectionKind {
		if err := may.MustEdit(models.CollectionSubject, item.ID); err != nil {
			return err
		}
		collection, err := tenant.Query[models.Collection](ctx).WhereEq("id", item.ID).First(ctx)
		if err != nil {
			return err
		}

		return moveFolder(ctx, may, &collection, folder, confirmed)
	}
	if err := may.MustEditContent(item.Place); err != nil {
		return err
	}
	if item.Kind == models.WidgetKind { // nobody is asked about what cannot be done
		w, err := tenant.Query[models.Widget](ctx).WhereEq("id", item.ID).First(ctx)
		if err != nil {
			return err
		}
		if w.DashboardID != nil {
			return boards.OnlyThere()
		}
	}
	move, err := content.Into(ctx, may, folder, item.Kind, item.ID, item.Collection)
	if err != nil {
		return err
	}
	if err := content.MustConfirm(move.Opens, confirmed); err != nil {
		return err
	}

	return move.Write(ctx, audit.Subject{Kind: string(item.Kind), Ref: item.ULID, Name: item.Name}, func(ctx context.Context) error {
		switch item.Kind {
		case models.DashboardKind:
			board, err := tenant.Query[models.Dashboard](ctx).WhereEq("id", item.ID).First(ctx)
			if err != nil {
				return err
			}
			edited := board
			edited.CollectionID = move.To

			return boards.Save(ctx, &board, &edited)
		case models.WidgetKind:
			w, err := tenant.Query[models.Widget](ctx).WhereEq("id", item.ID).First(ctx)
			if err != nil {
				return err
			}

			return model.Update(ctx, &w, db.Values{"collection_id": move.To})
		default:
			_, err := tenant.Query[models.Dataset](ctx).WhereEq("id", item.ID).Update(ctx, db.Values{"collection_id": move.To, "updated_at": date.Now(ctx)})

			return err
		}
	})
}

// TrashMany moves several things to the trash.
func TrashMany(r *web.Request) *web.Response {
	data, may, err := chosen(r)
	if err != nil {
		return web.Fail(err)
	}

	return all(r, data, may, func(ctx context.Context, item *content.Subject) error { return trashOne(ctx, may, item) }, nil)
}

// trashOne asks for what the button of one alone asks for.
func trashOne(ctx context.Context, may *permissions.Permissions, item *content.Subject) error {
	if item.Kind != models.WidgetKind && !tenant.Role(ctx).Includes(models.Admin) {
		return api.Fail(http.StatusForbidden, api.AuthForbidden, "Insufficient role.", map[string]string{"requiredRole": string(models.Admin)})
	}
	if item.Kind == models.CollectionKind {
		collection, err := tenant.Query[models.Collection](ctx).WhereEq("id", item.ID).First(ctx)
		if err != nil {
			return err
		}

		return destroy(ctx, &collection)
	}
	if err := may.MustEditContent(item.Place); err != nil {
		return err
	}
	switch item.Kind {
	case models.DashboardKind:
		board, err := tenant.Query[models.Dashboard](ctx).WhereEq("id", item.ID).First(ctx)
		if err != nil {
			return err
		}

		return boards.Delete(ctx, &board)
	case models.WidgetKind:
		w, err := tenant.Query[models.Widget](ctx).WhereEq("id", item.ID).First(ctx)
		if err != nil {
			return err
		}

		return boards.DeleteWidget(ctx, may, &w)
	default:
		dataset, err := tenant.Query[models.Dataset](ctx).WhereEq("id", item.ID).First(ctx)
		if err != nil {
			return err
		}

		return semantic.Delete(ctx, &dataset)
	}
}

func chosen(r *web.Request, more ...input.Field) (input.Data, *permissions.Permissions, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, nil, err
	}
	data, err = data.Validate(r, append(more,
		input.F("items", "required|list|min:1|max:"+most),
		input.F("items.*.type", "required|string", input.In(string(models.DashboardKind), string(models.WidgetKind), string(models.DatasetKind), string(models.CollectionKind))),
		input.F("items.*.ulid", "required|string|max:26"),
	)...)
	if err != nil {
		return data, nil, err
	}
	may, err := permissions.Of(r)

	return data, may, err
}

// all does something to each thing that was sent, or to none of them. Finish is asked at the
// end, and may be nil.
func all(r *web.Request, data input.Data, may *permissions.Permissions, do func(context.Context, *content.Subject) error, finish func() error) *web.Response {
	seen := map[content.Ref]bool{}
	err := db.Transaction(r, func(ctx context.Context) error {
		items, _ := data.Get("items")
		for _, item := range ordered.Entries(items) {
			sent := input.NewData(item)
			kind := models.Kind(sent.String("type"))
			if err := access.MustChange(r, kind); err != nil {
				return err
			}
			subject, err := content.Resolve(ctx, may, kind, sent.String("ulid"))
			if err != nil {
				return err
			}
			ref := content.Ref{Kind: subject.Kind, ID: subject.ID}
			if seen[ref] {
				continue
			}
			seen[ref] = true
			if err := do(ctx, subject); err != nil {
				return err
			}
		}
		if finish != nil {
			return finish()
		}

		return nil
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(done{len(seen)})
}
