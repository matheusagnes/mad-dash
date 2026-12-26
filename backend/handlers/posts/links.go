package posts

import (
	"context"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/hash"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/customers"
	"app/engine/look"
	"app/engine/social"
	"app/input"
	"app/models"
	"app/outside"
	"app/posting"
	"app/services"
	"app/tenant"
)

type link struct {
	ULID     string          `json:"ulid"`
	Name     string          `json:"name"`
	URL      string          `json:"url"`
	Customer *customers.Name `json:"customer"`
	Posts    []string        `json:"posts"`
	Password bool            `json:"hasPassword"`
	LastDay  *string         `json:"lastDay"`
	// Ended is after the last day, and Closed when it has something of another customer.
	Ended     bool    `json:"ended"`
	Closed    bool    `json:"closed"`
	CreatedAt *string `json:"createdAt"`
}

func IndexLinks(r *web.Request) *web.Response {
	found, err := posting.Links(r).OrderByDesc("id").Limit(200).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := linksOf(r, found)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func linksOf(ctx context.Context, found []models.PostLink) ([]link, error) {
	owners, ids := make([]*int64, len(found)), []int64{}
	for i := range found {
		owners[i] = found[i].CustomerID
		ids = append(ids, found[i].Posts.V...)
	}
	names, err := customers.Names(ctx, owners)
	if err != nil {
		return nil, err
	}
	ulids := map[int64]string{}
	if len(ids) > 0 {
		posts, err := posting.Posts(ctx).WhereIn("id", ids).Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, post := range posts {
			ulids[post.ID] = post.ULID
		}
	}
	today, err := outside.Day(ctx)
	if err != nil {
		return nil, err
	}
	shown := make([]link, len(found))
	for i := range found {
		one := &found[i]
		shown[i] = link{
			ULID: one.ULID, Name: one.Name, URL: services.From(ctx).Settings.StudioURL + "/p/posts/" + one.Token, Posts: []string{}, Password: one.Password != nil,
			LastDay: one.LastDay, Ended: one.LastDay != nil && *one.LastDay < today, CreatedAt: api.Time(&one.CreatedAt),
		}
		if one.CustomerID != nil {
			shown[i].Customer = names[*one.CustomerID]
		}
		for _, id := range one.Posts.V {
			if ulids[id] != "" {
				shown[i].Posts = append(shown[i].Posts, ulids[id])
			}
		}
		if shown[i].Closed, err = posting.Closed(ctx, one); err != nil {
			return nil, err
		}
	}

	return shown, nil
}

func saveLink(r *web.Request, found *models.PostLink, posts string, answer func(any) *web.Response) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "sometimes|nullable|string|max:120"),
		input.F("posts", posts+"|array|list|min:1|max:60"),
		input.F("posts.*", "required|string|distinct|max:26"),
		input.F("password", "sometimes|nullable|string|min:6", input.Matching(func(text string) bool { return len(text) <= hash.MaxBytes })),
		input.F("lastDay", "sometimes|nullable|string", input.Matching(func(text string) bool {
			_, err := time.Parse(time.DateOnly, text)

			return err == nil
		})),
	)
	if err != nil {
		return web.Fail(err)
	}
	terms := posting.LinkTerms{}
	if data.Has("posts") {
		terms.Posts = data.Strings("posts")
	}
	if data.Has("name") {
		terms.Name = new(data.String("name"))
	}
	if data.Has("password") {
		terms.Password = new(data.String("password"))
	}
	if data.Has("lastDay") {
		today, err := outside.Day(r)
		if err != nil {
			return web.Fail(err)
		}
		day := data.String("lastDay")
		if day != "" && day < today {
			return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The last day has already passed.", map[string][]string{"lastDay": {"after_or_equal"}}))
		}
		terms.LastDay = &day
	}
	if err := posting.SaveLink(r, found, terms, r.User[models.User]().Name); err != nil {
		return web.Fail(err)
	}
	shown, err := linksOf(r, []models.PostLink{*found})
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown[0])
}

func StoreLink(r *web.Request) *web.Response {
	return saveLink(r, &models.PostLink{}, "required", api.Created)
}

func UpdateLink(r *web.Request) *web.Response {
	found, err := posting.Links(r).WhereEq("ulid", r.PathValue("link")).First(r)
	if err != nil {
		return web.Fail(err)
	}

	return saveLink(r, &found, "sometimes", api.OK)
}

func DestroyLink(r *web.Request) *web.Response {
	found, err := posting.Links(r).WhereEq("ulid", r.PathValue("link")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := posting.EndLink(r, &found); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// UnlockLink gives the key of a link for its password. The page sends it in access.LinkKey.
func UnlockLink(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	key, err := posting.Unlock(r, r.PathValue("token"), data.String("password"), r.IPNetwork())
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(map[string]string{"key": key})
}

// reviewed is a post for people without an account. What only the team knows is not in it: the name
// in the calendar, what is wrong with it, who confirmed it, and what they say to each other.
type reviewed struct {
	ULID      string         `json:"ulid"`
	PublishAt *string        `json:"publishAt"`
	Text      string         `json:"text"`  // of one that goes nowhere yet. Each place has its own
	State     string         `json:"state"` // waiting, approved, changes or published
	Places    []reviewPlace  `json:"places"`
	Media     []reviewFile   `json:"media"`
	Notes     []reviewedNote `json:"notes"`
	Digest    string         `json:"digest"`
}

type reviewPlace struct {
	Network string  `json:"network"`
	Title   string  `json:"title"` // of the network
	Name    string  `json:"name"`
	Kind    string  `json:"kind"`
	Heading string  `json:"heading"`
	Text    string  `json:"text"`
	Link    string  `json:"link"`
	URL     *string `json:"url"`
}

type reviewFile struct {
	Address string `json:"address"`
	Kind    string `json:"kind"`
	Alt     string `json:"alt"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
}

type reviewedNote struct {
	ULID      string  `json:"ulid"`
	Author    string  `json:"author"`
	Kind      string  `json:"kind"`
	Text      string  `json:"text"`
	Mine      bool    `json:"mine"` // it came through this link
	Current   bool    `json:"current"`
	CreatedAt *string `json:"createdAt"`
}

// Review is the page of who has a link.
func Review(r *web.Request) *web.Response {
	of := posting.LinkOf(r)
	opened, err := posting.Reviewed(r, of)
	if err != nil {
		return web.Fail(err)
	}
	notes, err := posting.Heard(r, of)
	if err != nil {
		return web.Fail(err)
	}
	customer, err := customers.ByID(r, of.CustomerID)
	if err != nil {
		return web.Fail(err)
	}
	home := tenant.Organization(r)
	answer := struct {
		Name     string               `json:"name"`
		Locale   *string              `json:"locale"`
		Timezone *string              `json:"timezone"`
		Look     *look.Look           `json:"look,omitzero"`
		Brand    *models.BrandSummary `json:"brand,omitzero"`
		Posts    []reviewed           `json:"posts"`
	}{Name: of.Name, Locale: home.Locale(), Timezone: home.Timezone, Brand: appearance.Brand(r, customer).Summary(), Posts: make([]reviewed, len(opened))}
	if answer.Look, err = appearance.Look(r, customer); err != nil {
		return web.Fail(err)
	}
	for i, w := range opened {
		answer.Posts[i] = reviewOf(r, of, w, notes[w.ID])
	}

	return api.OK(answer).WithHeader("X-Robots-Tag", "noindex")
}

func reviewOf(ctx context.Context, of *models.PostLink, w *posting.Whole, notes []models.PostNote) reviewed {
	shown := reviewed{
		ULID: w.ULID, PublishAt: api.Time(w.PublishAt), State: "waiting", Places: []reviewPlace{}, Media: []reviewFile{}, Notes: []reviewedNote{}, Digest: w.Digest,
	}
	if len(w.Targets) == 0 {
		shown.Text = strings.TrimSpace(w.Text)
	}
	switch {
	case w.Status == models.PostPublished || w.Status == models.PostPublishing || w.Status == models.PostUnknown:
		shown.State = "published"
	case w.Review == models.ReviewApproved || w.Review == models.ReviewChanges:
		shown.State = w.Review
	}
	for _, t := range w.Targets {
		title := t.PostTarget.Network
		if network := social.Find(title); network != nil {
			title = network.Title
		}
		shown.Places = append(shown.Places, reviewPlace{
			Network: t.PostTarget.Network, Title: title, Name: t.ProfileName, Kind: t.Kind, Heading: t.Post.Options["title"], Text: t.Post.Text, Link: t.Post.Options["link"], URL: t.URL,
		})
	}
	for _, one := range w.Files.V {
		if file := w.File(one.File); file != nil {
			shown.Media = append(shown.Media, reviewFile{posting.Address(ctx, file, posting.Watching), file.Kind, one.Alt, file.Width, file.Height})
		}
	}
	for _, one := range notes {
		mine := one.PostLinkID != nil && *one.PostLinkID == of.ID
		shown.Notes = append(shown.Notes, reviewedNote{one.ULID, one.Author, one.Kind, one.Text, mine, one.Digest == w.Digest, api.Time(&one.CreatedAt)})
	}

	return shown
}

// Answer is what somebody without an account says of a post. It goes to the team, and nowhere else.
func Answer(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("kind", "required|string", input.In(models.ReviewApproved, models.ReviewChanges, models.ReviewComment)),
		input.F("name", "required|string|max:120"),
		input.F("text", "sometimes|nullable|string|max:5000"),
		input.F("digest", "sometimes|nullable|string|max:64"),
	)
	if err != nil {
		return web.Fail(err)
	}
	said := posting.Said{Kind: data.String("kind"), Text: data.String("text"), Author: data.String("name"), Seen: data.String("digest")}
	if err := posting.Answer(r, r.PathValue("post"), said); err != nil {
		return web.Fail(err)
	}

	return Review(r)
}
