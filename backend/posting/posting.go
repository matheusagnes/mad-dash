// Package posting writes, schedules and publishes posts at the social networks. engine/social knows
// the networks.
//
// Two rules are kept here, whoever calls: nothing goes out without a person who signed in to the
// studio having confirmed exactly that, there, at that time; and nothing that may be out is sent
// again. What a key, a program or the assistant may do ends in a draft.
package posting

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/customers"
	"app/engine/social"
	"app/models"
	"app/services"
	"app/tenant"
)

// Posts are the ones of the organization and of the customers that the member works for.
func Posts(ctx context.Context) *model.Builder[models.Post] {
	return customers.Known(ctx, tenant.Query[models.Post](ctx))
}

func Profiles(ctx context.Context) *model.Builder[models.PostProfile] {
	return customers.Known(ctx, tenant.Query[models.PostProfile](ctx))
}

func Find(ctx context.Context, ulid string) (*models.Post, error) {
	found, err := Posts(ctx).WhereEq("ulid", ulid).First(ctx)

	return &found, err
}

func same(a, b *int64) bool { return a == b || a != nil && b != nil && *a == *b }

func seal(ctx context.Context, value any) (string, error) {
	written, err := json.Marshal(value)
	if err != nil {
		return "", err
	}

	return crypt.EncryptString(ctx, string(written))
}

func unseal(ctx context.Context, sealed string, into any) error {
	opened, err := crypt.DecryptString(ctx, sealed)
	if err != nil {
		return err
	}

	return json.Unmarshal([]byte(opened), into)
}

// Whole is a post with everything that says what would go out.
type Whole struct {
	*models.Post
	Targets []*Target
	// Digest is of what a review looks at: the content and where it goes, and not when.
	Digest string
	files  map[string]*models.PostFile
}

// Target is one place of a post, with what would go there now.
type Target struct {
	*models.PostTarget
	Profile *models.PostProfile // nil when it was taken away
	Network *social.Network
	Post    *social.Post
	// Digest is of exactly what a person confirms.
	Digest   string
	Problems []social.Problem
}

var variable = regexp.MustCompile(`\{\{\s*([^{}\n]{1,60}?)\s*\}\}`)

// Open brings all of a post.
func Open(ctx context.Context, post *models.Post) (*Whole, error) {
	targets, err := tenant.Query[models.PostTarget](ctx).WhereEq("post_id", post.ID).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}

	return compose(ctx, post, targets)
}

func compose(ctx context.Context, post *models.Post, targets []models.PostTarget) (*Whole, error) {
	whole := &Whole{Post: post, files: map[string]*models.PostFile{}}
	var names []string
	for _, one := range post.Files.V {
		names = append(names, one.File)
	}
	if len(names) > 0 {
		files, err := tenant.Query[models.PostFile](ctx).WhereIn("ulid", names).Get(ctx)
		if err != nil {
			return nil, err
		}
		for i := range files {
			whole.files[files[i].ULID] = &files[i]
		}
	}
	words, err := variables(ctx, post.CustomerID)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, target := range targets {
		if target.PostProfileID != nil {
			ids = append(ids, *target.PostProfileID)
		}
	}
	profiles := map[int64]*models.PostProfile{}
	if len(ids) > 0 {
		found, err := tenant.Query[models.PostProfile](ctx).WhereIn("id", ids).Get(ctx)
		if err != nil {
			return nil, err
		}
		for i := range found {
			profiles[found[i].ID] = &found[i]
		}
	}
	var parts []string
	for i := range targets {
		target := &Target{PostTarget: &targets[i], Network: social.Find(targets[i].Network)}
		if target.PostProfileID != nil {
			target.Profile = profiles[*target.PostProfileID]
		}
		whole.fill(ctx, target, words)
		whole.Targets = append(whole.Targets, target)
		parts = append(parts, target.digest(""))
	}
	slices.Sort(parts)
	if len(targets) == 0 {
		parts = []string{digest([]any{post.Text, post.Files.V})} // it goes nowhere yet, and may be approved
	}
	whole.Digest = digest(parts)

	return whole, nil
}

func digest(value any) string {
	// Only texts, numbers and lists of them come here.
	written, _ := json.Marshal(value, json.Deterministic(true))
	sum := sha256.Sum256(written)

	return hex.EncodeToString(sum[:])
}

// fill puts together what goes to one place, and says what is wrong with it.
func (w *Whole) fill(ctx context.Context, t *Target, words map[string]string) {
	text := w.Text
	if t.Text != nil {
		text = *t.Text
	}
	var unknown []social.Problem
	text = variable.ReplaceAllStringFunc(text, func(found string) string {
		name := variable.FindStringSubmatch(found)[1]
		value, known := words[strings.ToLower(name)]
		if !known {
			unknown = append(unknown, social.Problem{Field: "text", Code: "variable", Limit: name})

			return found
		}

		return value
	})
	t.Post = &social.Post{Kind: social.Kind(t.Kind), Text: strings.TrimSpace(text), Options: map[string]string{}}
	for name, value := range t.Options.V {
		if value = strings.TrimSpace(value); value != "" {
			t.Post.Options[name] = value
		}
	}
	if t.Profile != nil {
		t.Post.Profile = social.Profile{ID: t.Profile.Reference, Name: t.Profile.Name, Details: t.Profile.Details.V}
	}
	missing := false
	for _, one := range w.Files.V {
		file := w.files[one.File]
		if file == nil {
			missing = true

			continue
		}
		t.Post.Files = append(t.Post.Files, social.File{
			Kind: file.Kind, Type: file.Type, Bytes: file.Bytes, Width: file.Width, Height: file.Height, Seconds: file.Seconds, Alt: strings.TrimSpace(one.Alt), Digest: file.Digest,
			Address: address(ctx, file), Open: opens(ctx, file),
		})
	}
	at := "now"
	if w.PublishAt != nil {
		at = w.PublishAt.UTC().Format(time.RFC3339)
	}
	t.Digest = t.digest(at)
	if t.Network == nil {
		t.Problems = []social.Problem{{Field: "profile", Code: "network"}}

		return
	}
	t.Problems = append(unknown, t.Network.Check(t.Post)...)
	if missing {
		t.Problems = append(t.Problems, social.Problem{Field: "files", Code: "missing"})
	}
	if rules := t.Network.Rule(t.Post.Kind); rules != nil && rules.Fetches && len(t.Post.Files) > 0 && !reachable(ctx) {
		t.Problems = append(t.Problems, social.Problem{Field: "files", Code: "not_reachable"})
	}
	switch {
	case t.Profile == nil:
		t.Problems = append(t.Problems, social.Problem{Field: "profile", Code: "gone"})
	case !t.Profile.Enabled:
		t.Problems = append(t.Problems, social.Problem{Field: "profile", Code: "off"})
	case !same(t.Profile.CustomerID, w.CustomerID):
		t.Problems = append(t.Problems, social.Problem{Field: "profile", Code: "customer"})
	}
}

// digest changes with anything that somebody would see in the network.
func (t *Target) digest(at string) string {
	files := []any{}
	for _, file := range t.Post.Files {
		files = append(files, []string{file.Digest, file.Alt})
	}

	return digest([]any{t.PostTarget.Network, t.Post.Profile.ID, t.Kind, t.Post.Text, t.Post.Options, files, at})
}

// variables are the words of the customer, and the ones of the organization that it has no other for.
func variables(ctx context.Context, customer *int64) (map[string]string, error) {
	found, err := snippetsFor(ctx, customer).WhereEq("kind", models.SnippetVariable).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	words := map[string]string{}
	for _, own := range []bool{false, true} {
		for _, one := range found {
			if (one.CustomerID != nil) == own {
				words[strings.ToLower(one.Name)] = one.Text
			}
		}
	}

	return words, nil
}

func snippetsFor(ctx context.Context, customer *int64) *model.Builder[models.PostSnippet] {
	query := tenant.Query[models.PostSnippet](ctx)
	if customer == nil {
		return query.WhereNull("customer_id")
	}

	return query.WhereGroup(func(q *model.Builder[models.PostSnippet]) *model.Builder[models.PostSnippet] {
		return q.WhereNull("customer_id").OrWhereEq("customer_id", *customer)
	})
}

// reachable tells whether a network could bring a file from here.
func reachable(ctx context.Context) bool {
	address, err := url.Parse(services.From(ctx).Settings.URL)

	return err == nil && address.Scheme == "https" && isPublic(address.Hostname())
}

func isPublic(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsGlobalUnicast() && !ip.IsPrivate()
	}
	for _, inside := range []string{"localhost", "local", "internal", "lan", "test", "home.arpa"} {
		if host == inside || strings.HasSuffix(host, "."+inside) {
			return false
		}
	}

	return strings.Contains(host, ".")
}

// statusOf sums up a post by its places. What needs somebody comes first.
func statusOf(targets []*Target, review string) models.PostStatus {
	has := map[models.PostStatus]int{}
	for _, target := range targets {
		has[target.Status]++
	}
	for _, status := range []models.PostStatus{models.PostUnknown, models.PostPublishing, models.PostFailed, models.PostScheduled} {
		if has[status] > 0 {
			return status
		}
	}
	if len(targets) > 0 && has[models.PostPublished] == len(targets) {
		return models.PostPublished
	}
	switch review {
	case models.ReviewAsked:
		return models.PostInReview
	case models.ReviewApproved:
		return models.PostApproved
	}

	return models.PostDraft
}

// IsOut tells whether a post is out, or may be, and nothing of it can be kept in any more.
func (w *Whole) IsOut() bool {
	switch w.Status {
	case models.PostPublishing, models.PostPublished, models.PostUnknown:
		return !slices.ContainsFunc(w.Targets, (*Target).waits)
	}

	return false
}

// waits tells whether it was confirmed and the network was not given it yet.
func (t *Target) waits() bool {
	return t.Status == models.PostScheduled || t.Status == models.PostPublishing && t.Stage == models.StagePreparing
}

// Refresh writes down how a post is, after one of its places changed.
func Refresh(ctx context.Context, post *models.Post) error {
	targets, err := tenant.Query[models.PostTarget](ctx).WhereEq("post_id", post.ID).Get(ctx)
	if err != nil {
		return err
	}
	shown := make([]*Target, len(targets))
	for i := range targets {
		shown[i] = &Target{PostTarget: &targets[i]}
	}
	if status := statusOf(shown, post.Review); status != post.Status {
		return model.Update(ctx, post, db.Values{"status": status})
	}

	return nil
}

func subject(post *models.Post) audit.Subject {
	return audit.Subject{Kind: audit.Post, Ref: post.ULID, Name: post.Title}
}

func refuse(field, reason, message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, message, map[string][]string{field: {reason}})
}

// today is when the day of the organization began, for the limit of each day.
func today(ctx context.Context) (time.Time, error) {
	zone, err := tenant.Organization(ctx).Clock()
	if err != nil {
		return time.Time{}, err
	}
	now := date.Now(ctx).In(zone)

	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone), nil
}

// File is one of the post, or nil when it is not there any more.
func (w *Whole) File(ulid string) *models.PostFile { return w.files[ulid] }
