package content

import (
	"context"
	"net/http"

	"app/api"
	"app/audit"
	"app/input"
	"app/models"
	"app/permissions"
)

// Move is where something goes, and who gets to see or change it there who could not.
type Move struct {
	To    *int64 // nil for no folder
	opens *permissions.Opening
}

// MoveFields are the ones that Moved reads.
var MoveFields = []input.Field{
	input.F("collectionUlid", "sometimes|nullable|string|max:26"),
	input.F("confirmAccess", "sometimes|boolean"),
}

// Moved reads the folder to file something in: the one sent, or none for null, or the one it is
// in when nothing was sent.
func Moved(ctx context.Context, may *permissions.Permissions, data input.Data, from *int64) (Move, error) {
	if !data.Has("collectionUlid") {
		return Move{To: from}, nil
	}

	return Into(ctx, may, data.String("collectionUlid"), from, data.Bool("confirmAccess"))
}

// Into checks that the member may put things in a folder, by its ULID or empty for none. When
// that shows them to more people, somebody has to have said that they know it.
func Into(ctx context.Context, may *permissions.Permissions, ulid string, from *int64, confirmed bool) (Move, error) {
	if ulid == "" {
		return Between(ctx, from, nil, confirmed)
	}
	folder, err := may.Collection(ctx, ulid)
	if err != nil {
		return Move{}, err
	}

	return Between(ctx, from, &folder.ID, confirmed)
}

// Between is Into for a folder that the member is known to be allowed to change.
func Between(ctx context.Context, from, to *int64, confirmed bool) (Move, error) {
	opens, err := permissions.Opens(ctx, from, to)
	if err != nil {
		return Move{}, err
	}
	if opens != nil && !confirmed {
		return Move{}, MustConfirm(opens)
	}

	return Move{to, opens}, nil
}

// MustConfirm asks for a yes to what a move opens.
func MustConfirm(opens *permissions.Opening) error {
	return api.Fail(http.StatusConflict, api.AccessOpens, "More people will have access to this there. Send confirmAccess to go on.", opens)
}

// Write makes the change that moves something. When it opens, the audit trail has it.
func (m Move) Write(ctx context.Context, subject audit.Subject, change func(ctx context.Context) error) error {
	if m.opens == nil {
		return change(ctx)
	}
	details := audit.Details{"moved": true, "members": m.opens.People, "everybody": m.opens.Everybody}

	return audit.Change(ctx, models.AccessChanged, subject, details, change)
}
