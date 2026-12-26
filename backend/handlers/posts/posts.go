// Package posts shows and changes what the organization writes for the social networks.
package posts

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/connectors"
	"app/customers"
	"app/drafts"
	"app/engine/connector"
	"app/engine/social"
	"app/input"
	"app/models"
	"app/posting"
	"app/tenant"
)

type summary struct {
	ULID      string             `json:"ulid"`
	Title     string             `json:"title"`
	Customer  *customers.Name    `json:"customer"`
	Status    models.PostStatus  `json:"status"`
	Review    string             `json:"review"`
	PublishAt *string            `json:"publishAt"`
	Text      string             `json:"text"`
	Files     []models.PostMedia `json:"files"`
	Places    []place            `json:"places"`
	UpdatedAt *string            `json:"updatedAt"`
}

type place struct {
	ULID        string            `json:"ulid"`
	Network     string            `json:"network"`
	Profile     *string           `json:"profileUlid"` // null when it was taken away
	ProfileName string            `json:"profileName"`
	Kind        string            `json:"kind"`
	Status      models.PostStatus `json:"status"`
	Error       *string           `json:"error"`
	ErrorReason *string           `json:"errorReason"`
	URL         *string           `json:"url"`
	PublishedAt *string           `json:"publishedAt"`
	// Held is whether it was confirmed and waits for a person again, because somebody asked for a change.
	Held bool `json:"held"`
}

type whole struct {
	summary
	Places []wholePlace `json:"places"`
	Media  []file       `json:"media"`
	Notes  []note       `json:"notes"`
	// Digest is of what an approval is about.
	Digest string `json:"digest"`
	// CanConfirm is whether who asks may publish: a person in the studio.
	CanConfirm bool `json:"canConfirm"`
}

type wholePlace struct {
	place
	Text        *string           `json:"text"`
	Options     map[string]string `json:"options"`
	FinalText   string            `json:"finalText"`
	SentText    *string           `json:"sentText"`
	Problems    []social.Problem  `json:"problems"`
	Digest      string            `json:"digest"`
	ConfirmedBy *string           `json:"confirmedBy"`
	ConfirmedAt *string           `json:"confirmedAt"`
	// Asking is whether the network is still being asked what became of it.
	Asking bool `json:"asking"`
}

type note struct {
	ULID    string `json:"ulid"`
	Author  string `json:"author"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Current bool   `json:"current"` // about the post as it is now
	// ViaLink is of somebody without an account, who typed the name themselves.
	ViaLink bool `json:"viaLink"`
	// Shared is what who has a link reads too.
	Shared    bool    `json:"shared"`
	CreatedAt *string `json:"createdAt"`
}

func placeOf(t *models.PostTarget, profile *models.PostProfile) place {
	shown := place{
		ULID: t.ULID, Network: t.Network, ProfileName: t.ProfileName, Kind: t.Kind, Status: t.Status, Error: t.Error, ErrorReason: t.ErrorReason,
		URL: t.URL, PublishedAt: api.Time(t.PublishedAt), Held: t.Held && t.Status == models.PostScheduled,
	}
	if profile != nil {
		shown.Profile = &profile.ULID
	}

	return shown
}

func summarize(post *models.Post, names map[int64]*customers.Name) summary {
	shown := summary{
		ULID: post.ULID, Title: post.Title, Status: post.Status, Review: post.Review, PublishAt: api.Time(post.PublishAt), Text: post.Text, Files: post.Files.V, Places: []place{},
		UpdatedAt: api.Time(&post.UpdatedAt),
	}
	if shown.Files == nil {
		shown.Files = []models.PostMedia{}
	}
	if post.CustomerID != nil {
		shown.Customer = names[*post.CustomerID]
	}

	return shown
}

// moment reads a date and a time with its zone.
func moment(data input.Data, field string) (*time.Time, error) {
	text := data.String(field)
	if text == "" {
		return nil, nil
	}
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This is not a moment with its zone, as 2027-01-31T09:00:00-03:00.", map[string][]string{field: {"date"}})
	}
	at = at.UTC().Truncate(time.Second)

	return &at, nil
}

// Index lists the posts of a period, or all of them from the newest.
func Index(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("from", "sometimes|nullable|string|max:40"), input.F("to", "sometimes|nullable|string|max:40"),
		input.F("undated", "sometimes|nullable|boolean"), input.F(customers.Field, "sometimes|nullable|string|max:26"),
		input.F("status", "sometimes|nullable|string", input.In(statuses()...)), input.F("network", "sometimes|nullable|string|max:40"),
		input.F("search", "sometimes|nullable|string|max:120"),
	)
	if err != nil {
		return web.Fail(err)
	}
	from, err := moment(data, "from")
	if err != nil {
		return web.Fail(err)
	}
	to, err := moment(data, "to")
	if err != nil {
		return web.Fail(err)
	}
	query := posting.Posts(r)
	if from != nil {
		query = query.Where("publish_at", ">=", *from)
	}
	if to != nil {
		query = query.Where("publish_at", "<", *to)
	}
	if data.Bool("undated") {
		query = query.WhereNull("publish_at")
	}
	if status := data.String("status"); status != "" {
		query = query.WhereEq("status", status)
	}
	if words := data.String("search"); words != "" {
		query = query.WhereContains("title", words)
	}
	if ulid := data.String(customers.Field); ulid != "" {
		query = query.WhereIn("customer_id", customers.Visible(r).WhereEq("ulid", ulid).Select("id"))
	}
	if network := data.String("network"); network != "" {
		query = query.WhereIn("id", tenant.Query[models.PostTarget](r).WhereEq("network", network).Select("post_id"))
	}
	if from != nil || to != nil {
		query = query.OrderBy("publish_at").OrderBy("id")
	} else {
		query = query.OrderByDesc("id")
	}
	page, err := query.Paginate(r, r.Page(100))
	if err != nil {
		return web.Fail(err)
	}
	shown, err := list(r, page.Items())
	if err != nil {
		return web.Fail(err)
	}

	return api.Page(page, shown)
}

func statuses() []string {
	names := make([]string, len(models.PostStatuses))
	for i, status := range models.PostStatuses {
		names[i] = string(status)
	}

	return names
}

func list(ctx context.Context, posts []models.Post) ([]summary, error) {
	ids, owners := make([]int64, len(posts)), make([]*int64, len(posts))
	for i, post := range posts {
		ids[i], owners[i] = post.ID, post.CustomerID
	}
	names, err := customers.Names(ctx, owners)
	if err != nil {
		return nil, err
	}
	places := map[int64][]place{}
	if len(ids) > 0 {
		targets, err := tenant.Query[models.PostTarget](ctx).WhereIn("post_id", ids).OrderBy("id").Get(ctx)
		if err != nil {
			return nil, err
		}
		for i := range targets {
			places[targets[i].PostID] = append(places[targets[i].PostID], placeOf(&targets[i], nil))
		}
	}
	shown := make([]summary, len(posts))
	for i := range posts {
		shown[i] = summarize(&posts[i], names)
		if found := places[posts[i].ID]; found != nil {
			shown[i].Places = found
		}
	}

	return shown, nil
}

func show(r *web.Request, w *posting.Whole, answer func(any) *web.Response) *web.Response {
	names, err := customers.Names(r, []*int64{w.CustomerID})
	if err != nil {
		return web.Fail(err)
	}
	shown := whole{summary: summarize(w.Post, names), Places: []wholePlace{}, Media: []file{}, Notes: []note{}, Digest: w.Digest, CanConfirm: audit.ByPersonInStudio(r) && !r.User[models.User]().Service}
	people, err := namesOf(r, w)
	if err != nil {
		return web.Fail(err)
	}
	for _, t := range w.Targets {
		one := wholePlace{
			place: placeOf(t.PostTarget, t.Profile), Text: t.Text, Options: t.Options.V, FinalText: t.Post.Text, SentText: t.SentText, Problems: t.Problems, Digest: t.Digest,
			ConfirmedAt: api.Time(t.ConfirmedAt), Asking: t.Status == models.PostUnknown && t.NextAt != nil,
		}
		if one.Problems == nil {
			one.Problems = []social.Problem{}
		}
		if t.ConfirmedBy != nil {
			one.ConfirmedBy = people[*t.ConfirmedBy]
		}
		shown.Places = append(shown.Places, one)
	}
	for _, one := range w.Files.V {
		if found := w.File(one.File); found != nil {
			shown.Media = append(shown.Media, fileOf(found))
		}
	}
	notes, err := posting.Notes(r, w.Post)
	if err != nil {
		return web.Fail(err)
	}
	for _, one := range notes {
		shown.Notes = append(shown.Notes, note{
			ULID: one.ULID, Author: one.Author, Kind: one.Kind, Text: one.Text, Current: one.Digest == w.Digest, ViaLink: one.PostLinkID != nil, Shared: one.Shared,
			CreatedAt: api.Time(&one.CreatedAt),
		})
	}

	return answer(shown)
}

func namesOf(ctx context.Context, w *posting.Whole) (map[int64]*string, error) {
	var ids []int64
	for _, t := range w.Targets {
		if t.ConfirmedBy != nil {
			ids = append(ids, *t.ConfirmedBy)
		}
	}
	names := map[int64]*string{}
	if len(ids) == 0 {
		return names, nil
	}
	users, err := model.Query[models.User]().WhereIn("id", ids).Get(ctx)
	for i := range users {
		names[users[i].ID] = &users[i].Name
	}

	return names, err
}

func find(r *web.Request) (*models.Post, error) { return posting.Find(r, r.PathValue("post")) }

func Show(r *web.Request) *web.Response {
	post, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	opened, err := posting.Open(r, post)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, opened, api.OK)
}

// written puts what was sent over a draft. What is left out stays as it is.
func written(r *web.Request, draft *posting.Draft, isNew bool) error {
	data, err := input.Read(r)
	if err != nil {
		return err
	}
	data, err = data.Validate(r,
		input.F(customers.Field, "sometimes|nullable|string|max:26"),
		input.F("title", "sometimes|nullable|string|max:200"),
		input.F("text", "sometimes|nullable|string|max:65000"),
		input.F("publishAt", "sometimes|nullable|string|max:40"),
		input.F("files", "sometimes|array|list|max:35"),
		input.F("files.*", "required|array:file,alt"),
		input.F("files.*.file", "required|string|max:26"),
		input.F("files.*.alt", "sometimes|nullable|string|max:2000"),
		input.F("places", "sometimes|array|list|max:30"),
		input.F("places.*", "required|array:profileUlid,kind,text,options"),
		input.F("places.*.profileUlid", "required|string|max:26"),
		input.F("places.*.kind", "required|string|max:16"),
		input.F("places.*.text", "sometimes|nullable|string|max:65000"),
		input.F("places.*.options", "sometimes|nullable|array"),
		input.F("places.*.options.*", "nullable|string|max:2048"),
	)
	if err != nil {
		return err
	}
	if data.Has(customers.Field) {
		if err := whose(r, data, draft, isNew); err != nil {
			return err
		}
	}
	if data.Has("title") {
		draft.Title = data.String("title")
	}
	if data.Has("text") {
		draft.Text = data.String("text")
	}
	if data.Has("publishAt") {
		if draft.PublishAt, err = moment(data, "publishAt"); err != nil {
			return err
		}
	}
	if list, sent := data.Get("files"); sent {
		items, _ := list.([]any)
		draft.Files = make([]models.PostMedia, len(items))
		for i, item := range items {
			one := input.NewData(item)
			draft.Files[i] = models.PostMedia{File: one.String("file"), Alt: one.String("alt")}
		}
	}
	if list, sent := data.Get("places"); sent {
		items, _ := list.([]any)
		draft.Places = make([]posting.Place, len(items))
		for i, item := range items {
			one := input.NewData(item)
			options := map[string]string{}
			for name := range one.Map("options") {
				if value := one.String("options." + name); value != "" {
					options[name] = value
				}
			}
			draft.Places[i] = posting.Place{Profile: one.String("profileUlid"), Kind: one.String("kind"), Text: one.StringOrNil("text"), Options: options}
		}
	}

	return nil
}

// whose is asked again only when it is another one: the editor sends the whole post.
func whose(ctx context.Context, data input.Data, draft *posting.Draft, isNew bool) error {
	names, err := customers.Names(ctx, []*int64{draft.Customer})
	if err != nil {
		return err
	}
	now := ""
	if draft.Customer != nil && names[*draft.Customer] != nil {
		now = names[*draft.Customer].ULID
	}
	if !isNew && now == data.String(customers.Field) {
		return nil
	}
	draft.Customer, err = customers.Chosen(ctx, data, draft.Customer, isNew)

	return err
}

func Store(r *web.Request) *web.Response {
	draft := &posting.Draft{}
	if err := written(r, draft, true); err != nil {
		return web.Fail(err)
	}
	saved, err := posting.Save(r, &models.Post{}, draft)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, saved, api.Created)
}

func Update(r *web.Request) *web.Response {
	post, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	opened, err := posting.Open(r, post)
	if err != nil {
		return web.Fail(err)
	}
	draft := posting.DraftOf(opened)
	if err := written(r, draft, false); err != nil {
		return web.Fail(err)
	}
	saved, err := posting.Save(r, post, draft)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, saved, api.OK)
}

func Destroy(r *web.Request) *web.Response {
	post, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := posting.Delete(r, post); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Confirm publishes, now or at its time. The body has the digest of what the person saw of each place.
func Confirm(r *web.Request) *web.Response {
	post, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("places", "required|array|list|min:1|max:30"),
		input.F("places.*", "required|array:ulid,digest"),
		input.F("places.*.ulid", "required|string|max:26"),
		input.F("places.*.digest", "required|string|size:64"),
	)
	if err != nil {
		return web.Fail(err)
	}
	seen := map[string]string{}
	list, _ := data.Get("places")
	items, _ := list.([]any)
	for _, item := range items {
		one := input.NewData(item)
		seen[one.String("ulid")] = one.String("digest")
	}
	if _, err := posting.Confirm(r, post, seen); err != nil {
		return web.Fail(err)
	}

	return Show(r)
}

func Cancel(r *web.Request) *web.Response {
	post, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := posting.Cancel(r, post); err != nil {
		return web.Fail(err)
	}

	return Show(r)
}

func StoreNote(r *web.Request) *web.Response {
	post, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("kind", "required|string", input.In(models.ReviewAsked, models.ReviewApproved, models.ReviewChanges, models.ReviewComment)),
		input.F("text", "sometimes|nullable|string|max:5000"),
		input.F("digest", "sometimes|nullable|string|max:64"),
		input.F("shared", "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	said := posting.Said{Kind: data.String("kind"), Text: data.String("text"), Author: r.User[models.User]().Name, Seen: data.String("digest"), Shared: data.Bool("shared")}
	if _, err := posting.Say(r, post, said); err != nil {
		return web.Fail(err)
	}

	return Show(r)
}

func Look(r *web.Request) *web.Response {
	post, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := posting.LookAgain(r, post, r.PathValue("place")); err != nil {
		return web.Fail(err)
	}

	return Show(r)
}

// Resolve is the word of a person about a post that the network says nothing of.
func Resolve(r *web.Request) *web.Response {
	post, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("isOut", "required|boolean")); err != nil {
		return web.Fail(err)
	}
	if _, err := posting.Resolve(r, post, r.PathValue("place"), data.Bool("isOut")); err != nil {
		return web.Fail(err)
	}

	return Show(r)
}

type offered struct {
	Name     string         `json:"name"`
	Title    string         `json:"title"`
	Docs     string         `json:"docs"`
	Kinds    []social.Rules `json:"kinds"`
	Fields   []social.Field `json:"fields"`
	PerDay   int            `json:"perDay"` // zero when the network does not say
	Approval bool           `json:"approval"`
	App      string         `json:"app"`
	Ready    bool           `json:"ready"` // whether somebody registered an app
	Library  bool           `json:"library"`
}

// Networks are the places to publish, with what each one takes, and the libraries of files.
func Networks(r *web.Request) *web.Response {
	shown := []offered{}
	ready := func(login *connector.OAuth) (bool, error) {
		_, _, err := connectors.AppOf(r, login.App)
		var refused *api.Error
		if errors.As(err, &refused) {
			return false, nil
		}

		return err == nil, err
	}
	for _, network := range social.All {
		is, err := ready(network.Login)
		if err != nil {
			return web.Fail(err)
		}
		fields := make([]social.Field, len(network.Fields))
		for i, field := range network.Fields {
			if fields[i] = field; field.Choices == nil {
				fields[i].Choices = []string{}
			}
		}
		shown = append(shown, offered{network.Name, network.Title, network.Docs, network.Rules, fields, network.PerDay, network.Approval, network.Login.App, is, false})
	}
	for _, library := range social.Libraries {
		is, err := ready(library.Login)
		if err != nil {
			return web.Fail(err)
		}
		shown = append(shown, offered{library.Name, library.Title, library.Docs, []social.Rules{}, []social.Field{}, 0, false, library.Login.App, is, true})
	}

	return api.OK(shown)
}

//go:embed instructions.md
var instructions string

// Caption writes what a post could say, for a person to choose. It goes nowhere by itself.
func Caption(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("ask", "required|string|max:2000"),
		input.F("text", "sometimes|nullable|string|max:10000"),
		input.F("networks", "sometimes|array|list|max:8"),
		input.F("networks.*", "required|string|max:40"),
	)
	if err != nil {
		return web.Fail(err)
	}
	limits := map[string]int{}
	for _, name := range data.Strings("networks") {
		if network := social.Find(name); network != nil && network.Rules[0].Text > 0 {
			limits[network.Title] = network.Rules[0].Text
		}
	}
	var captions []string
	text, err := drafts.Write(r, drafts.Draft{
		Instructions: instructions, MaxTokens: 3000,
		Request: map[string]any{"ask": data.String("ask"), "current": data.String("text"), "mostLetters": limits, "today": date.Now(r).Format(time.DateOnly)},
		Check: func(text string) (string, error) {
			var found []string
			if err := json.Unmarshal([]byte(text), &found); err != nil {
				return "", errors.New("it has to be a JSON list of texts")
			}
			captions = nil
			for _, one := range found {
				if one = strings.TrimSpace(one); one != "" && len(captions) < 3 {
					captions = append(captions, one)
				}
			}
			if captions == nil {
				return "", errors.New("the list is empty")
			}

			return text, nil
		},
	})
	if err != nil {
		return web.Fail(err)
	}
	if text == "" {
		captions = []string{}
	}

	return api.OK(struct {
		Captions []string `json:"captions"`
	}{captions})
}
