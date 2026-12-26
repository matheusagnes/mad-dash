package comments

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/appearance"
	"app/customers"
	"app/mailroom"
	"app/mails"
	"app/models"
	"app/notify"
	"app/services"
	"app/tenant"
)

// pause is how long a person rests from the emails of one conversation. What is written
// meanwhile goes in the next one.
const pause = 10 * time.Minute

// Announce remembers who is to be told of a new comment, and tells them once it is stored. Called
// are the people that it mentions.
func (v *View) Announce(ctx context.Context, comment, first *models.Comment, called []string) error {
	people, err := v.listeners(ctx, first)
	if err != nil {
		return err
	}
	mentioned, err := usersOf(ctx, called)
	if err != nil {
		return err
	}

	return tell(ctx, comment, first, append(people, mentioned...))
}

// Call tells the people that a comment mentions since it was changed.
func (v *View) Call(ctx context.Context, comment, first *models.Comment, called []string) error {
	mentioned, err := usersOf(ctx, called)
	if err != nil {
		return err
	}

	return tell(ctx, comment, first, mentioned)
}

func usersOf(ctx context.Context, ulids []string) ([]int64, error) {
	if len(ulids) == 0 {
		return nil, nil
	}

	return members(ctx).WhereIn("user_id", db.Table("users").WhereIn("ulid", ulids).Select("id")).Pluck[int64](ctx, "user_id")
}

func tell(ctx context.Context, comment, first *models.Comment, people []int64) error {
	slices.Sort(people)
	for _, person := range slices.Compact(people) {
		if person == tenant.UserID(ctx) {
			continue
		}
		follow, err := followed(ctx, first, person)
		if err != nil {
			return err
		}
		if _, err := db.Table("comment_notices").InsertOrIgnore(ctx, db.Values{
			"organization_id": tenant.Organization(ctx).ID, "follow_id": follow.ID, "comment_id": comment.ID,
		}); err != nil {
			return err
		}
		if _, err := queue.Dispatch(ctx, Tell{follow.ID}); err != nil {
			return err
		}
	}

	return nil
}

// listeners are who hears of every new comment of a conversation: whoever wrote in it or asked to
// follow it, but for who asked not to. What a customer writes and nobody of the team answered is
// also for who takes care of the dashboard.
func (v *View) listeners(ctx context.Context, first *models.Comment) ([]int64, error) {
	wrote, err := v.within(ctx).WhereNotNull("author_id").
		WhereGroup(func(q *model.Builder[models.Comment]) *model.Builder[models.Comment] {
			return q.WhereEq("id", first.ID).OrWhereEq("parent_id", first.ID)
		}).Distinct().Pluck[int64](ctx, "author_id")
	if err != nil {
		return nil, err
	}
	listening := map[int64]bool{}
	for _, person := range wrote {
		listening[person] = true
	}
	if v.External {
		isAnswered, err := tenant.People(ctx).WhereIn("user_id", wrote).WhereEq("external", false).Exists(ctx)
		if err != nil {
			return nil, err
		}
		if !isAnswered {
			keepers, err := v.keepers(ctx, first)
			if err != nil {
				return nil, err
			}
			for _, person := range keepers {
				listening[person] = true
			}
		}
	}
	chosen, err := tenant.Query[models.CommentFollow](ctx).WhereEq("comment_id", first.ID).WhereNotNull("following").Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, one := range chosen {
		listening[one.UserID] = *one.Following
	}
	maps.DeleteFunc(listening, func(_ int64, isListening bool) bool { return !isListening })

	return slices.Collect(maps.Keys(listening)), nil
}

// keepers are who published the dashboard last, while they still edit it, or else the
// administrators.
func (v *View) keepers(ctx context.Context, first *models.Comment) ([]int64, error) {
	last, err := model.Query[models.DashboardVersion]().WhereEq("dashboard_id", v.Board.ID).OrderByDesc("version").First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return nil, err
	}
	if last.CreatedBy != nil {
		member, err := members(ctx).WhereEq("user_id", *last.CreatedBy).First(ctx)
		if err != nil && !db.IsNotFound(err) {
			return nil, err
		}
		if err == nil {
			view, err := as(ctx, &member, first, v.Board.ULID)
			if err != nil {
				return nil, err
			}
			if view != nil && view.Edits {
				return []int64{member.UserID}, nil
			}
		}
	}

	return members(ctx).WhereIn("role", []models.Role{models.Owner, models.Admin}).Pluck[int64](ctx, "user_id")
}

// followed is what one person chose about a conversation, which is made when there is nothing yet.
func followed(ctx context.Context, first *models.Comment, person int64) (models.CommentFollow, error) {
	if _, err := db.Table("comment_follows").InsertOrIgnore(ctx, db.Values{
		"organization_id": tenant.Organization(ctx).ID, "comment_id": first.ID, "user_id": person,
	}); err != nil {
		return models.CommentFollow{}, err
	}

	return tenant.Query[models.CommentFollow](ctx).WhereEq("comment_id", first.ID).WhereEq("user_id", person).First(ctx)
}

// Follow keeps whether whoever asks wants to hear of what is written in a conversation.
func Follow(ctx context.Context, first *models.Comment, following bool) error {
	one, err := followed(ctx, first, tenant.UserID(ctx))
	if err != nil {
		return err
	}

	return model.Update(ctx, &one, db.Values{"following": following})
}

// Following are the choices of whoever asks, by the conversation.
func Following(ctx context.Context, threads ...int64) (map[int64]bool, error) {
	chosen, err := tenant.Query[models.CommentFollow](ctx).WhereEq("user_id", tenant.UserID(ctx)).
		WhereIn("comment_id", threads).WhereNotNull("following").Get(ctx)
	following := map[int64]bool{}
	for _, one := range chosen {
		following[one.CommentID] = *one.Following
	}

	return following, err
}

// Tell writes to one person what is new in a conversation. It does nothing while they rest from it.
type Tell struct{ FollowID int64 }

func (Tell) JobName() string { return "comments.tell" }

// Again puts in the queue whoever rested enough, in every organization.
func Again(ctx context.Context) (int, error) {
	waiting := tenant.Unscoped[models.CommentNotice]("the server tells the people of every organization").Select("follow_id")
	due, err := tenant.Unscoped[models.CommentFollow]("the server tells the people of every organization").
		WhereIn("id", waiting).WhereGroup(rested(ctx)).OrderBy("id").Limit(500).Pluck[int64](ctx, "id")
	for _, id := range due {
		if err == nil {
			_, err = queue.Dispatch(ctx, Tell{id})
		}
	}

	return len(due), err
}

func rested(ctx context.Context) func(*model.Builder[models.CommentFollow]) *model.Builder[models.CommentFollow] {
	return func(q *model.Builder[models.CommentFollow]) *model.Builder[models.CommentFollow] {
		return q.WhereNull("told_at").OrWhere("told_at", "<=", date.Now(ctx).Add(-pause))
	}
}

// Handle looks again at who may read it: the comments waited.
func (j Tell) Handle(ctx context.Context) error {
	follow, err := tenant.Unscoped[models.CommentFollow]("a job only knows the id, and works in the organization of the row").
		WhereEq("id", j.FollowID).With("comment").First(ctx)
	if err != nil {
		return missing(err)
	}
	organization, err := model.Query[models.Organization]().WhereEq("id", follow.OrganizationID).WhereNull("deleted_at").First(ctx)
	if err != nil {
		return missing(err)
	}
	ctx = tenant.WithOrganization(ctx, &organization)
	news, err := take(ctx, &follow)
	if err != nil || len(news) == 0 {
		return err
	}
	board, err := tenant.Query[models.Dashboard](ctx).WhereEq("id", follow.Comment.DashboardID).First(ctx)
	if err != nil {
		return missing(err)
	}
	member, err := members(ctx).WhereEq("user_id", follow.UserID).First(ctx)
	if err != nil {
		return missing(err)
	}
	calls := func(c models.Comment) bool { return slices.Contains(c.Mentions.V, member.User.ULID) }
	if follow.Following != nil && !*follow.Following {
		news = slices.DeleteFunc(news, func(c models.Comment) bool { return !calls(c) })
	}
	if len(news) == 0 || member.User.QuietComments {
		return nil
	}
	view, err := as(ctx, &member, follow.Comment, board.ULID)
	if err != nil || view == nil {
		return err
	}

	return send(ctx, &board, &member, news, slices.IndexFunc(news, calls))
}

// take gives what waits for a person who rested enough, and nobody gets it twice.
func take(ctx context.Context, follow *models.CommentFollow) (news []models.Comment, err error) {
	err = db.Transaction(ctx, func(ctx context.Context) error {
		waiting := tenant.Query[models.CommentNotice](ctx).WhereEq("follow_id", follow.ID)
		ids, err := waiting.Pluck[int64](ctx, "comment_id")
		if err != nil || len(ids) == 0 {
			return err
		}
		taken, err := tenant.Query[models.CommentFollow](ctx).WhereEq("id", follow.ID).WhereGroup(rested(ctx)).
			Update(ctx, db.Values{"told_at": date.Now(ctx)})
		if err != nil || taken == 0 {
			return err
		}
		if news, err = tenant.Query[models.Comment](ctx).WhereIn("id", ids).With("author").OrderBy("id").Get(ctx); err != nil {
			return err
		}
		_, err = waiting.WhereIn("comment_id", ids).Delete(ctx)

		return err
	})

	return news, err
}

// send writes one email. Call is which of the comments mentions the person, or -1.
func send(ctx context.Context, board *models.Dashboard, to *models.Membership, news []models.Comment, call int) error {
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
	outsiders, err := Outside(ctx)
	if err != nil {
		return err
	}
	at := services.From(ctx).Settings.StudioURL + "/dashboards/" + board.ULID + "?comment=" + news[max(call, 0)].ULID
	message := notify.Message{
		Kind: notify.Commented, Brand: brand, Envelope: envelope, Title: board.Name, URL: at, StopURL: at + "&follow=off",
	}
	if call >= 0 {
		message.Kind, message.Call = notify.Mentioned, call
	}
	for _, one := range news {
		said := notify.Said{Text: one.Text}
		switch {
		case one.Author == nil:
		case to.External && !slices.Contains(outsiders, one.Author.ID):
			said.ByTeam = true // a customer is not told who works for the organization
		default:
			said.By = one.Author.Name
		}
		message.Said = append(message.Said, said)
	}
	result := services.From(ctx).Sender.Send(mails.Speaking(ctx, to.User), notify.Channel{
		Type: notify.Email, Enabled: true, Config: notify.Config{Recipients: []string{to.User.Email}},
	}, message)
	if !result.OK {
		slog.WarnContext(ctx, "somebody was not told of a comment", "comment", news[0].ULID)
	}

	return nil
}

func missing(err error) error {
	if db.IsNotFound(err) {
		return nil
	}

	return err
}
