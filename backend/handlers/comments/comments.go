// Package comments has the routes of what people write to each other about a dashboard.
package comments

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/comments"
	"app/content"
	"app/customers"
	"app/input"
	"app/models"
	"app/tenant"
)

const maxReplies = 200

// tally is always written in the same order.
type tally map[string]int

func (t tally) MarshalJSONTo(encoder *jsontext.Encoder) error {
	return json.MarshalEncode(encoder, map[string]int(t), json.Deterministic(true))
}

type comment struct {
	ULID      string           `json:"ulid"`
	Text      string           `json:"text"`
	Author    *content.Person  `json:"author"`   // nil after they left, and for the customer when Team
	Team      bool             `json:"team"`     // written by the organization, whose people a customer is not told
	Mentions  []content.Person `json:"mentions"` // empty for the people of a customer
	EditedAt  *string          `json:"editedAt"`
	CreatedAt *string          `json:"createdAt"`
	Mine      bool             `json:"mine"`
	Deletable bool             `json:"deletable"` // by who asks
}

type thread struct {
	comment
	About      string          `json:"about"` // a widget, the id of a text, or empty for all of it
	Card       string          `json:"card"`  // its name, or empty
	Gone       bool            `json:"gone"`  // what it is about is not on the dashboard any more
	Shared     bool            `json:"shared"`
	ResolvedAt *string         `json:"resolvedAt"`
	ResolvedBy *content.Person `json:"resolvedBy"`
	Resolvable bool            `json:"resolvable"` // by who asks
	Following  bool            `json:"following"`  // who asks is told by email of what is written
	Replies    []comment       `json:"replies"`
}

// Index is a page of the conversations, the newest first.
func Index(r *web.Request) *web.Response {
	data, view, err := read(r,
		input.F("resolved", "sometimes|boolean"),
		input.F("about", "sometimes|nullable|string|max:64"),
		input.F("comment", "sometimes|string|size:26"),
		input.F("perPage", "sometimes|integer|between:1,100"),
	)
	if err != nil {
		return web.Fail(err)
	}
	threads, err := view.Threads(r)
	if err != nil {
		return web.Fail(err)
	}
	open, err := threads.WhereNull("resolved_at").Pluck[string](r, "about")
	if err != nil {
		return web.Fail(err)
	}
	switch {
	case data.Has("comment"):
		_, first, err := view.Find(r, data.String("comment"))
		if err != nil {
			return web.Fail(err)
		}
		threads = threads.WhereEq("id", first.ID)
	case data.Bool("resolved"):
		threads = threads.WhereNotNull("resolved_at")
	default:
		threads = threads.WhereNull("resolved_at")
	}
	if data.Has("about") {
		threads = threads.WhereEq("about", data.String("about"))
	}
	size := 25
	if asked := data.IntOrNil("perPage"); asked != nil {
		size = int(*asked)
	}
	page, err := threads.With("author").With("resolver").OrderByDesc("id").Paginate(r, r.Page(size))
	if err != nil {
		return web.Fail(err)
	}
	shown, err := present(r, view, page.Items()...)
	if err != nil {
		return web.Fail(err)
	}
	counts := tally{}
	for _, about := range open {
		counts[about]++
	}

	return api.WithMeta(shown, struct {
		Page    int   `json:"page"`
		PerPage int   `json:"perPage"`
		Total   int   `json:"total"`
		Open    tally `json:"open"` // the conversations that go on, by what they are about
		// Customer is who a conversation may be shared with, for who may do it.
		Customer *customers.Name `json:"customer"`
	}{page.CurrentPage(), page.PerPage(), page.Total(), counts, shareable(view)})
}

func Store(r *web.Request) *web.Response {
	data, view, err := read(r,
		input.F("text", "required|string|max:4000"),
		input.F("about", "sometimes|nullable|string|max:64"),
		input.F("replyTo", "sometimes|string|size:26"),
		input.F("shared", "sometimes|boolean"),
		input.F("mentions", "sometimes|array|max:20"),
		input.F("mentions.*", "string|size:26"),
	)
	if err != nil {
		return web.Fail(err)
	}
	c := models.Comment{
		DashboardID: view.Board.ID, About: data.String("about"), Text: data.String("text"), AuthorID: tenant.Author(r),
	}
	first := &c
	if data.Has("replyTo") {
		if _, first, err = view.Find(r, data.String("replyTo")); err != nil {
			return web.Fail(err)
		}
		c.ParentID, c.About = &first.ID, first.About
		if err := haveRoom(r, view, first); err != nil {
			return web.Fail(err)
		}
	} else if known, err := view.Knows(r, c.About); err != nil {
		return web.Fail(err)
	} else if !known {
		return web.Fail(refuse("about", "exists"))
	}
	share := data.Bool("shared") && c.ParentID == nil
	if share && shareable(view) == nil {
		return web.Fail(cannotShare())
	}
	if share || view.External && c.ParentID == nil {
		c.CustomerID = &view.Customer.ID
	}
	if c.Mentions.V, err = mentioned(r, data, view, first); err != nil {
		return web.Fail(err)
	}
	write := func(ctx context.Context) error {
		if err := tenant.Create(ctx, &c); err != nil {
			return err
		}

		return view.Announce(ctx, &c, first, c.Mentions.V)
	}
	if share {
		err = audit.Change(r, models.CommentShared, audit.OfDashboard(view.Board), audit.Details{"shared": true}, write)
	} else {
		err = db.Transaction(r, write)
	}
	if err != nil {
		return web.Fail(err)
	}

	return answer(r, view, c.ULID, api.Created)
}

func Update(r *web.Request) *web.Response {
	data, view, err := read(r,
		input.F("text", "sometimes|required|string|max:4000"),
		input.F("mentions", "sometimes|array|max:20"),
		input.F("mentions.*", "string|size:26"),
		input.F("resolved", "sometimes|boolean"),
		input.F("shared", "sometimes|boolean"),
		input.F("following", "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	c, first, err := view.Find(r, r.PathValue("comment"))
	if err != nil {
		return web.Fail(err)
	}
	changes := db.Values{}
	var called []string
	if data.Has("text") || data.Has("mentions") {
		if !isMine(r, c) {
			return web.Fail(refused("Only who wrote a comment may change it."))
		}
		if data.Has("text") {
			changes["text"], changes["edited_at"] = data.String("text"), date.Now(r)
		}
	}
	if data.Has("mentions") {
		people, err := mentioned(r, data, view, first)
		if err != nil {
			return web.Fail(err)
		}
		called = slices.DeleteFunc(slices.Clone(people), func(ulid string) bool { return slices.Contains(c.Mentions.V, ulid) })
		changes["mentions"] = db.JSON[[]string]{V: people}
	}
	if (data.Has("resolved") || data.Has("shared")) && c.ParentID != nil {
		return web.Fail(refused("This is of the whole conversation, and not of an answer in it."))
	}
	if data.Has("resolved") {
		if !view.Edits && !isMine(r, c) {
			return web.Fail(refused("Only who began a conversation, or edits the dashboard, may close it."))
		}
		changes["resolved_at"], changes["resolved_by"] = nil, nil
		if data.Bool("resolved") {
			changes["resolved_at"], changes["resolved_by"] = date.Now(r), tenant.Author(r)
		}
	}
	turned := data.Has("shared") && data.Bool("shared") != view.IsShared(c)
	if turned {
		if shareable(view) == nil {
			return web.Fail(cannotShare())
		}
		changes["customer_id"] = nil
		if data.Bool("shared") {
			changes["customer_id"] = view.Customer.ID
		}
	}
	if data.Has("following") {
		if err := comments.Follow(r, first, data.Bool("following")); err != nil {
			return web.Fail(err)
		}
	}
	write := func(ctx context.Context) error {
		if err := model.Update(ctx, c, changes); err != nil {
			return err
		}

		return view.Call(ctx, c, first, called)
	}
	switch {
	case len(changes) == 0:
	case turned:
		err = audit.Change(r, models.CommentShared, audit.OfDashboard(view.Board), audit.Details{"shared": data.Bool("shared")}, write)
	default:
		err = db.Transaction(r, write)
	}
	if err != nil {
		return web.Fail(err)
	}

	return answer(r, view, c.ULID, api.OK)
}

// Destroy takes the answers of a conversation with it.
func Destroy(r *web.Request) *web.Response {
	_, view, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	c, _, err := view.Find(r, r.PathValue("comment"))
	if err != nil {
		return web.Fail(err)
	}
	if !view.Edits && !isMine(r, c) {
		return web.Fail(refused("Only who wrote a comment, or edits the dashboard, may delete it."))
	}
	if err := model.Delete(r, c); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// People are who could be mentioned in a conversation, or in a new one.
func People(r *web.Request) *web.Response {
	data, view, err := read(r,
		input.F("search", "sometimes|nullable|string|max:255"),
		input.F("about", "sometimes|nullable|string|max:64"),
		input.F("replyTo", "sometimes|string|size:26"),
	)
	if err != nil {
		return web.Fail(err)
	}
	first := &models.Comment{About: data.String("about")}
	if data.Has("replyTo") {
		if _, first, err = view.Find(r, data.String("replyTo")); err != nil {
			return web.Fail(err)
		}
	} else if known, err := view.Knows(r, first.About); err != nil {
		return web.Fail(err)
	} else if !known {
		return web.Fail(refuse("about", "exists"))
	}
	found, err := view.People(r, first, data.String("search"))
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]content.Person, len(found))
	for i := range found {
		shown[i] = *person(&found[i])
	}

	return api.OK(shown)
}

// read finds the dashboard as whoever asks is looking at it.
func read(r *web.Request, fields ...input.Field) (input.Data, *comments.View, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, nil, err
	}
	if data, err = data.Validate(r, append(fields, input.F("draft", "sometimes|boolean"))...); err != nil {
		return data, nil, err
	}
	view, err := comments.Of(r, r.PathValue("ulid"), data.Bool("draft"))

	return data, view, err
}

// mentioned are the people of a comment, who all have to be able to read it.
func mentioned(r *web.Request, data input.Data, view *comments.View, first *models.Comment) ([]string, error) {
	people := slices.Compact(slices.Sorted(slices.Values(data.Strings("mentions"))))
	if len(people) == 0 {
		return []string{}, nil
	}
	if view.External {
		return nil, refused("Only the organization mentions people.")
	}
	out, err := view.Outsiders(r, first, people)
	if err != nil {
		return nil, err
	}
	if len(out) > 0 {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"Somebody mentioned cannot open this conversation.", map[string][]string{"mentions": out})
	}

	return people, nil
}

func haveRoom(r *web.Request, view *comments.View, first *models.Comment) error {
	replies, err := view.Replies(r, first.ID)
	if err == nil && len(replies) >= maxReplies {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This conversation is too long. Begin another one.",
			map[string]int{"limit": maxReplies})
	}

	return err
}

func shareable(view *comments.View) *customers.Name {
	if !view.Edits || view.Customer == nil {
		return nil
	}

	return &customers.Name{ULID: view.Customer.ULID, Name: view.Customer.Name}
}

func cannotShare() error {
	return refused("Only who edits a dashboard of a customer may share a conversation with that customer.")
}

func refused(message string) error {
	return api.Fail(http.StatusForbidden, api.AuthForbidden, message)
}

func refuse(field, rule string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The request payload is invalid.", map[string][]string{field: {rule}})
}

func isMine(ctx context.Context, c *models.Comment) bool {
	return c.AuthorID != nil && *c.AuthorID == tenant.UserID(ctx)
}

func person(user *models.User) *content.Person {
	if user == nil {
		return nil
	}

	return &content.Person{ULID: user.ULID, Name: user.Name}
}

// answer is the whole conversation that a comment is in.
func answer(r *web.Request, view *comments.View, ulid string, write func(any) *web.Response) *web.Response {
	_, first, err := view.Find(r, ulid)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Load(r, first, "author", "resolver"); err != nil {
		return web.Fail(err)
	}
	shown, err := present(r, view, *first)
	if err != nil {
		return web.Fail(err)
	}

	return write(shown[0])
}

func present(ctx context.Context, view *comments.View, threads ...models.Comment) ([]thread, error) {
	ids := make([]int64, len(threads))
	all := slices.Clone(threads)
	for i := range threads {
		ids[i] = threads[i].ID
	}
	replies, err := view.Replies(ctx, ids...)
	if err != nil {
		return nil, err
	}
	names, err := namesIn(ctx, view, append(all, replies...))
	if err != nil {
		return nil, err
	}
	var ofCustomer []int64
	if view.Customer != nil {
		if ofCustomer, err = comments.Outside(ctx); err != nil {
			return nil, err
		}
	}
	chosen, err := comments.Following(ctx, ids...)
	if err != nil {
		return nil, err
	}
	named := func(user *models.User) *content.Person {
		if user == nil || view.External && !slices.Contains(ofCustomer, user.ID) {
			return nil
		}

		return person(user)
	}
	one := func(c *models.Comment) comment {
		mine := isMine(ctx, c)
		shown := comment{
			ULID: c.ULID, Text: c.Text, Author: named(c.Author), Mentions: []content.Person{},
			Team:     c.AuthorID != nil && !slices.Contains(ofCustomer, *c.AuthorID),
			EditedAt: api.Time(c.EditedAt), CreatedAt: api.Time(&c.CreatedAt), Mine: mine, Deletable: mine || view.Edits,
		}
		for _, ulid := range c.Mentions.V {
			if name, ok := names[ulid]; ok {
				shown.Mentions = append(shown.Mentions, content.Person{ULID: ulid, Name: name})
			}
		}

		return shown
	}
	answers := map[int64][]comment{}
	for i := range replies {
		answers[*replies[i].ParentID] = append(answers[*replies[i].ParentID], one(&replies[i]))
	}
	shown := make([]thread, len(threads))
	for i := range threads {
		c := &threads[i]
		shown[i] = thread{
			comment: one(c), About: c.About, Card: view.NameOf(c.About), Gone: view.IsGone(c.About), Shared: view.IsShared(c),
			ResolvedAt: api.Time(c.ResolvedAt), ResolvedBy: named(c.Resolver),
			Resolvable: view.Edits || isMine(ctx, c), Replies: answers[c.ID],
		}
		if shown[i].Replies == nil {
			shown[i].Replies = []comment{}
		}
		isChosen := false
		if shown[i].Following, isChosen = chosen[c.ID]; !isChosen {
			shown[i].Following = shown[i].Mine || slices.ContainsFunc(shown[i].Replies, func(reply comment) bool { return reply.Mine })
		}
	}

	return shown, nil
}

// namesIn are the names of who was mentioned. A customer is not told them.
func namesIn(ctx context.Context, view *comments.View, all []models.Comment) (map[string]string, error) {
	var ulids []string
	for i := range all {
		ulids = append(ulids, all[i].Mentions.V...)
	}
	if view.External || len(ulids) == 0 {
		return nil, nil
	}
	members, err := tenant.People(ctx).WhereIn("user_id", db.Table("users").WhereIn("ulid", ulids).Select("id")).With("user").Get(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for i := range members {
		if user := members[i].User; user != nil {
			names[user.ULID] = user.Name
		}
	}

	return names, nil
}
