package posting

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/api"
	"app/appearance"
	"app/audit"
	"app/customers"
	"app/mails"
	"app/models"
	"app/outside"
	"app/tenant"
	"app/webhooks"
)

const (
	// maxInLink is how many posts one page shows.
	maxInLink = 60
	// maxAnswers is how much people without an account write in one post.
	maxAnswers = 200
	// gathering is how long the answers wait for the next ones, to be told in one email.
	gathering = 5 * time.Minute
	// Watching is for how long the files of a page open. The page asks for new addresses when it is
	// read again, and ending the link does not end the ones that are out.
	Watching = time.Hour
)

// Links are the ones that work or could work again, of the customers that the member knows.
func Links(ctx context.Context) *model.Builder[models.PostLink] {
	return customers.Known(ctx, tenant.Query[models.PostLink](ctx)).WhereNull("revoked_at")
}

// LinkTerms are what somebody decides about a link. Nil leaves it as it is.
type LinkTerms struct {
	Name     *string
	Posts    []string // public ids
	Password *string  // empty for none
	LastDay  *string  // empty for no end
}

// SaveLink makes a link or changes one. All its posts are of the same customer, or all of the
// organization, so that nobody sees what is of somebody else. The posts that nobody was asked about
// wait for an answer from then on.
func SaveLink(ctx context.Context, link *models.PostLink, terms LinkTerms, author string) error {
	var password *string
	if terms.Password != nil && *terms.Password != "" {
		hashed, err := hash.Make(ctx, *terms.Password)
		if err != nil {
			return err
		}
		password = &hashed
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		query := Posts(ctx).WhereIn("id", link.Posts.V)
		if terms.Posts != nil {
			query = Posts(ctx).WhereIn("ulid", terms.Posts)
		}
		posts, err := query.OrderBy("id").Get(ctx)
		if err != nil {
			return err
		}
		if len(posts) == 0 || len(posts) != len(terms.Posts) && terms.Posts != nil {
			return refuse("posts", "exists", "A post is not there.")
		}
		if len(posts) > maxInLink {
			return refuse("posts", "max", "These are too many posts for one link.")
		}
		ids := make([]int64, len(posts))
		for i := range posts {
			ids[i] = posts[i].ID
			if !same(posts[i].CustomerID, posts[0].CustomerID) {
				return refuse("posts", "customer", "A post is of another customer.")
			}
		}
		if stands, err := customers.Stands(ctx, posts[0].CustomerID, nil); err != nil {
			return err
		} else if !stands {
			return refuse("posts", "archived", "The customer is archived.")
		}
		changes := db.Values{"customer_id": posts[0].CustomerID, "posts": db.NewJSON(ids), "stopped_at": nil}
		if terms.Name != nil {
			changes["name"] = short(strings.TrimSpace(*terms.Name), 120)
		}
		if terms.Password != nil {
			changes["password"] = password
		}
		if terms.LastDay != nil {
			changes["last_day"] = nullable(*terms.LastDay)
		}
		action := models.PostLinkChanged
		if link.ID == 0 {
			action = models.PostLinkOpened
			link.Token, link.CreatedBy, link.CustomerID, link.Posts = outside.NewToken(), tenant.Author(ctx), posts[0].CustomerID, db.NewJSON(ids)
			if err := tenant.Create(ctx, link); err != nil {
				return err
			}
		}
		if err := model.Update(ctx, link, changes); err != nil {
			return err
		}
		for i := range posts {
			if posts[i].Review != "" || posts[i].Status != models.PostDraft && posts[i].Status != models.PostScheduled {
				continue
			}
			if _, err := say(ctx, &posts[i], Said{Kind: models.ReviewAsked, Author: author}); err != nil {
				return err
			}
		}

		return audit.Record(ctx, action, ofLink(link), audit.Details{"posts": len(ids), "password": link.Password != nil, "until": link.LastDay})
	})
}

func ofLink(link *models.PostLink) audit.Subject {
	return audit.Subject{Kind: audit.PostLink, Ref: link.ULID, Name: link.Name}
}

// EndLink makes it stop working for good.
func EndLink(ctx context.Context, link *models.PostLink) error {
	return audit.Change(ctx, models.PostLinkClosed, ofLink(link), nil, func(ctx context.Context) error {
		return model.Update(ctx, link, db.Values{"revoked_at": date.Now(ctx)})
	})
}

type visitKey struct{}

// LinkOf panics out of the routes that a link opens.
func LinkOf(ctx context.Context) *models.PostLink { return ctx.Value(visitKey{}).(*models.PostLink) }

func byToken(ctx context.Context, token string) (context.Context, *models.PostLink, error) {
	if token = outside.LinkToken(token); token == "" {
		return nil, nil, api.NotFound()
	}
	link, err := tenant.Unscoped[models.PostLink]("the link says which organization it is of").WhereEq("token", token).WhereNull("revoked_at").First(ctx)
	if err != nil {
		return nil, nil, err
	}
	home, err := model.Query[models.Organization]().WhereEq("id", link.OrganizationID).WhereNull("deleted_at").First(ctx)
	if err != nil {
		return nil, nil, err
	}
	// Who comes with a link has no role.
	ctx = context.WithValue(tenant.WithOrganization(ctx, &home), visitKey{}, &link)
	day, err := outside.Day(ctx)
	if err != nil {
		return nil, nil, err
	}
	if link.LastDay != nil && *link.LastDay < day {
		return nil, nil, api.NotFound()
	}
	if closed, err := Closed(ctx, &link); err != nil {
		return nil, nil, err
	} else if closed {
		if err := tellStopped(ctx, &link); err != nil {
			return nil, nil, err
		}

		return nil, nil, api.NotFound()
	}

	return ctx, &link, nil
}

// EnterWithLink returns the context of who has the address of a link. Whatever is wrong with it, it
// does not exist.
func EnterWithLink(ctx context.Context, token, key string) (context.Context, error) {
	ctx, link, err := byToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if !door(link).Opens(ctx, key) {
		return nil, outside.Locked(ctx)
	}

	return ctx, nil
}

func door(link *models.PostLink) outside.Door {
	return outside.Door{Kind: "post link", ID: link.ID, Password: link.Password}
}

// Unlock gives the key that opens a link with a password.
func Unlock(ctx context.Context, token, password, network string) (string, error) {
	ctx, link, err := byToken(ctx, token)
	if err != nil {
		return "", err
	}

	return door(link).Unlock(ctx, password, network)
}

// Closed tells whether a link has something of another customer now, or its customer was archived.
// Whoever made it did not know, so it stays closed until a person saves it again.
func Closed(ctx context.Context, link *models.PostLink) (bool, error) {
	if stands, err := customers.Stands(ctx, link.CustomerID, nil); err != nil || !stands {
		return true, err
	}
	others := tenant.Query[models.Post](ctx).WhereIn("id", link.Posts.V)
	if link.CustomerID == nil {
		return others.WhereNotNull("customer_id").Exists(ctx)
	}

	return others.WhereGroup(func(q *model.Builder[models.Post]) *model.Builder[models.Post] {
		return q.WhereNull("customer_id").OrWhereGroup(func(q *model.Builder[models.Post]) *model.Builder[models.Post] {
			return q.Where("customer_id", "<>", *link.CustomerID)
		})
	}).Exists(ctx)
}

// Reviewed are the posts of a link, in the order in which they go out. The ones without a time are the
// last.
func Reviewed(ctx context.Context, link *models.PostLink) ([]*Whole, error) {
	posts, err := tenant.Query[models.Post](ctx).WhereIn("id", link.Posts.V).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(posts, func(a, b models.Post) int {
		switch {
		case a.PublishAt == nil || b.PublishAt == nil:
			return cmp.Compare(isNil(a.PublishAt), isNil(b.PublishAt))
		default:
			return a.PublishAt.Compare(*b.PublishAt)
		}
	})
	opened := make([]*Whole, len(posts))
	for i := range posts {
		if opened[i], err = Open(ctx, &posts[i]); err != nil {
			return nil, err
		}
	}

	return opened, nil
}

func isNil(at *time.Time) int {
	if at == nil {
		return 1
	}

	return 0
}

// Heard are the notes that who has a link may read: their own, and what the team wrote for them.
func Heard(ctx context.Context, link *models.PostLink) (map[int64][]models.PostNote, error) {
	found, err := tenant.Query[models.PostNote](ctx).WhereIn("post_id", link.Posts.V).
		WhereGroup(func(q *model.Builder[models.PostNote]) *model.Builder[models.PostNote] {
			return q.WhereEq("shared", true).OrWhereEq("post_link_id", link.ID)
		}).OrderBy("id").Limit(maxInLink * maxAnswers).Get(ctx)
	if err != nil {
		return nil, err
	}
	notes := map[int64][]models.PostNote{}
	for _, note := range found {
		notes[note.PostID] = append(notes[note.PostID], note)
	}

	return notes, nil
}

// Answer is what somebody with a link says of one of its posts. It approves the content or asks for
// another one, and never confirms, cancels or publishes.
func Answer(ctx context.Context, ulid string, said Said) error {
	link := LinkOf(ctx)
	post, err := tenant.Query[models.Post](ctx).WhereIn("id", link.Posts.V).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return err
	}
	if said.Kind != models.ReviewComment && slices.Contains([]models.PostStatus{models.PostPublishing, models.PostPublished, models.PostUnknown}, post.Status) {
		return api.Fail(http.StatusConflict, api.PostIsOut, "This post is out already.")
	}
	count, err := tenant.Query[models.PostNote](ctx).WhereEq("post_id", post.ID).WhereNotNull("post_link_id").Count(ctx)
	if err != nil {
		return err
	}
	if count >= maxAnswers {
		return refuse("text", "max", "This post has too many comments.")
	}
	said.Link, said.Shared = link, false
	_, err = Say(ctx, &post, said)

	return err
}

func answered(ctx context.Context, link *models.PostLink) error {
	_, err := tenant.Query[models.PostLink](ctx).WhereEq("id", link.ID).WhereNull("answered_at").Update(ctx, db.Values{"answered_at": date.Now(ctx)})

	return err
}

// tellAnswers writes to who made each link what came through it, in one email for the ones that came
// together.
func tellAnswers(ctx context.Context, now time.Time) error {
	links, err := tenant.Unscoped[models.PostLink]("the schedule is of the whole installation, and each one is told in its organization").
		Where("answered_at", "<=", now.Add(-gathering)).OrderBy("answered_at").Limit(200).Get(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for i := range links {
		if home, err := within(ctx, links[i].OrganizationID); err == nil {
			failed = append(failed, tellAnswersOf(home, &links[i]))
		} else if !db.IsNotFound(err) {
			failed = append(failed, err)
		}
	}

	return errors.Join(failed...)
}

func tellAnswersOf(ctx context.Context, link *models.PostLink) error {
	from := *link.AnsweredAt
	var kinds []string
	// Nobody answers between the two, and of two servers one gets it.
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		taken, err := tenant.Query[models.PostLink](ctx).WhereEq("id", link.ID).WhereEq("answered_at", from).Update(ctx, db.Values{"answered_at": nil})
		if err != nil || taken == 0 {
			return err
		}
		kinds, err = tenant.Query[models.PostNote](ctx).WhereEq("post_link_id", link.ID).Where("created_at", ">=", from).Pluck[string](ctx, "kind")

		return err
	})
	if err != nil || len(kinds) == 0 {
		return err
	}
	said := mails.PostAnswers{Link: link.Name, URL: webhooks.Page(ctx, "/posts")}
	for _, kind := range kinds {
		switch kind {
		case models.ReviewApproved:
			said.Approved++
		case models.ReviewChanges:
			said.Changes++
		default:
			said.Comments++
		}
	}
	if len(link.Posts.V) == 1 {
		names, err := tenant.Query[models.Post](ctx).WhereEq("id", link.Posts.V[0]).Pluck[string](ctx, "ulid")
		if err != nil {
			return err
		}
		if len(names) > 0 {
			said.URL = webhooks.Page(ctx, "/posts/"+names[0])
		}
	}

	return write(ctx, link, func(brand mails.Brand, to *models.User) error { return said.Send(ctx, brand, to) })
}

// tellStopped says once to who made a link that it is closed.
func tellStopped(ctx context.Context, link *models.PostLink) error {
	first, err := tenant.Query[models.PostLink](ctx).WhereEq("id", link.ID).WhereNull("stopped_at").Update(ctx, db.Values{"stopped_at": date.Now(ctx)})
	if err != nil || first == 0 {
		return err
	}

	return write(ctx, link, func(brand mails.Brand, to *models.User) error {
		return mails.PostLinkStopped(ctx, brand, to, link.Name, webhooks.Page(ctx, "/posts"))
	})
}

// write sends to who made the link while they may still see it, and to the administrators after that.
func write(ctx context.Context, link *models.PostLink, send func(mails.Brand, *models.User) error) error {
	people, err := admins(ctx)
	if err != nil {
		return err
	}
	if allowed, err := stillMay(ctx, link.CreatedBy, link.CustomerID); err != nil {
		return err
	} else if allowed {
		if people, err = model.Query[models.User]().WhereEq("id", *link.CreatedBy).Get(ctx); err != nil {
			return err
		}
	}
	brand, err := appearance.Mail(ctx, tenant.Organization(ctx), nil)
	if err != nil {
		return err
	}
	var failed []error
	for i := range people {
		failed = append(failed, send(brand, &people[i]))
	}

	return errors.Join(failed...)
}
