package comments

import (
	"context"
	"log/slog"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/appearance"
	"app/customers"
	"app/mailroom"
	"app/models"
	"app/notify"
	"app/services"
	"app/tenant"
)

// MaxMentions is how many people one comment may call.
const MaxMentions = 20

// A search for somebody to mention looks at a few, for each one takes some queries.
const looked, listed = 24, 8

// opens tells whether another member would read a conversation, as it is for them now.
func opens(ctx context.Context, member *models.Membership, thread *models.Comment, board string) (bool, error) {
	member.Organization = tenant.Organization(ctx)
	ctx = tenant.WithMembership(ctx, member)
	view, err := Of(ctx, board, false)
	if err == nil && view.External && !view.IsShared(thread) {
		return false, nil
	}
	if err == nil {
		stands, err := view.stands(ctx, thread.About)

		return stands != hidden, err
	}
	if isRefusal(err) {
		return false, nil
	}

	return false, err
}

func members(ctx context.Context) *model.Builder[models.Membership] {
	return tenant.People(ctx).WhereNull("deactivated_at").
		WhereIn("user_id", db.Table("users").WhereNull("deactivated_at").Select("id")).With("user")
}

// People are some members who could read a conversation, by a part of their name. The thread is
// one that may not be written yet.
func (v *View) People(ctx context.Context, thread *models.Comment, search string) ([]models.User, error) {
	named := db.Table("users").WhereContainsIf(search != "", "name", search).Select("id")
	candidates, err := members(ctx).WhereIn("user_id", named).WhereNotIn("user_id", []any{tenant.UserID(ctx)}).OrderBy("id").Limit(looked).Get(ctx)
	if err != nil {
		return nil, err
	}
	found := []models.User{}
	for i := range candidates {
		if len(found) == listed {
			break
		}
		if open, err := opens(ctx, &candidates[i], thread, v.Board.ULID); err != nil {
			return nil, err
		} else if open {
			found = append(found, *candidates[i].User)
		}
	}

	return found, nil
}

// Outsiders are the ones of these people who would not read the conversation, or are nobody here.
func (v *View) Outsiders(ctx context.Context, thread *models.Comment, ulids []string) ([]string, error) {
	mentioned, err := members(ctx).WhereIn("user_id", db.Table("users").WhereIn("ulid", ulids).Select("id")).Get(ctx)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(ulids)
	for i := range mentioned {
		open, err := opens(ctx, &mentioned[i], thread, v.Board.ULID)
		if err != nil {
			return nil, err
		}
		if open {
			out = slices.DeleteFunc(out, func(ulid string) bool { return ulid == mentioned[i].User.ULID })
		}
	}

	return out, nil
}

// Tell writes to one person who was mentioned.
type Tell struct {
	CommentID int64
	Person    string // ULID
}

func (Tell) JobName() string { return "comments.tell" }

// Call sends the emails after the comment is stored.
func Call(ctx context.Context, comment *models.Comment, people []string) error {
	for _, person := range people {
		if _, err := queue.Dispatch(ctx, Tell{comment.ID, person}); err != nil {
			return err
		}
	}

	return nil
}

// Handle looks again at who may read it: the comment waited in the queue.
func (j Tell) Handle(ctx context.Context) error {
	comment, err := tenant.Unscoped[models.Comment]("a job only knows the id, and works in the organization of the row").
		WhereEq("id", j.CommentID).With("author").First(ctx)
	if db.IsNotFound(err) || err == nil && !slices.Contains(comment.Mentions.V, j.Person) {
		return nil
	}
	if err != nil {
		return err
	}
	organization, err := model.Query[models.Organization]().WhereEq("id", comment.OrganizationID).WhereNull("deleted_at").First(ctx)
	if err != nil {
		return missing(err)
	}
	ctx = tenant.WithOrganization(ctx, &organization)
	board, err := tenant.Query[models.Dashboard](ctx).WhereEq("id", comment.DashboardID).First(ctx)
	if err != nil {
		return missing(err)
	}
	thread := comment
	if comment.ParentID != nil {
		if thread, err = tenant.Query[models.Comment](ctx).WhereEq("id", *comment.ParentID).First(ctx); err != nil {
			return missing(err)
		}
	}
	member, err := members(ctx).WhereIn("user_id", db.Table("users").WhereEq("ulid", j.Person).Select("id")).First(ctx)
	if err != nil {
		return missing(err)
	}
	if open, err := opens(ctx, &member, &thread, board.ULID); err != nil || !open {
		return err
	}

	return send(ctx, &comment, &board, &member)
}

func send(ctx context.Context, comment *models.Comment, board *models.Dashboard, to *models.Membership) error {
	customer, err := customers.Of(ctx, board.CollectionID)
	if err != nil {
		return err
	}
	brand, err := appearance.Mail(ctx, tenant.Organization(ctx), customer)
	if err != nil {
		return err
	}
	envelope, err := mailroom.Envelope(ctx)
	if err != nil {
		return err
	}
	message := notify.Message{
		Kind: notify.Mentioned, Brand: brand, Envelope: envelope, Title: board.Name, Quote: comment.Text,
		URL: services.From(ctx).Settings.StudioURL + "/dashboards/" + board.ULID + "?comment=" + comment.ULID,
	}
	if comment.Author != nil && !to.External { // a customer is not told who works for the organization
		message.By = comment.Author.Name
	}
	result := services.From(ctx).Sender.Send(ctx, notify.Channel{
		Type: notify.Email, Enabled: true, Config: notify.Config{Recipients: []string{to.User.Email}},
	}, message)
	if !result.OK {
		slog.WarnContext(ctx, "somebody was not told of a comment", "comment", comment.ULID)
	}

	return nil
}

func missing(err error) error {
	if db.IsNotFound(err) {
		return nil
	}

	return err
}
