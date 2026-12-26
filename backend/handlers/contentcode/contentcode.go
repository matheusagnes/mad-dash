// Package contentcode takes the content of an organization out as files, and applies files to it.
package contentcode

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/contentcode"
	"app/engine/modelcode"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/permissions"
	"app/repository"
	"app/rowaccess"
	"app/services"
	"app/tenant"
)

// Archive has the same bytes for the same content.
func Archive(r *web.Request) *web.Response {
	files, unreadable, err := written(r, nil)
	if err != nil {
		return web.Fail(err)
	}
	// The import leaves these alone, and whoever keeps the files sees that something is missing.
	for _, name := range unreadable {
		files[strings.TrimSuffix(name, ".yaml")+".unreadable.txt"] = "What is stored of this cannot be read, so it is not in this archive.\n"
	}
	packed, err := files.Pack()
	if err != nil {
		return web.Fail(err)
	}

	return web.Attachment("mad-dash-"+tenant.Organization(r).Slug+".zip", bytes.NewReader(packed)).
		WithHeader("Cache-Control", "no-store, private")
}

// Files is Archive for a program: the text of each file, by its path.
func Files(r *web.Request) *web.Response {
	files, unreadable, err := written(r, nil)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		Files      modelcode.Files `json:"files"`
		Unreadable []string        `json:"unreadable"`
	}{files, append([]string{}, unreadable...)})
}

func written(ctx context.Context, existing modelcode.Files) (modelcode.Files, []string, error) {
	if err := rowaccess.MustNotBeLimited(ctx); err != nil {
		return nil, nil, err
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, nil, err
	}
	content, err := contentcode.Read(ctx, may)
	if err != nil {
		return nil, nil, err
	}

	return content.Files(ctx, existing)
}

// Plan writes nothing, not even the files: they are sent again to be applied.
func Plan(r *web.Request) *web.Response {
	files, data, err := sent(r)
	if err != nil {
		return web.Fail(err)
	}

	return plan(r, files, data.Bool("prune"))
}

func plan(ctx context.Context, files modelcode.Files, prune bool) *web.Response {
	found, err := planOf(ctx, files, prune)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(found)
}

func planOf(ctx context.Context, files modelcode.Files, prune bool) (*contentcode.Plan, error) {
	if err := rowaccess.MustNotBeLimited(ctx); err != nil {
		return nil, err
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}

	return contentcode.NewPlan(ctx, may, files, prune)
}

// Import makes the plan again, for the content may have changed since somebody read it. With the
// review of the one that was read, it stops when it is not the same.
func Import(r *web.Request) *web.Response {
	files, data, err := sent(r)
	if err != nil {
		return web.Fail(err)
	}
	applied, err := apply(r, files, data)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(applied)
}

func apply(ctx context.Context, files modelcode.Files, data input.Data) (*contentcode.Plan, error) {
	if err := rowaccess.MustNotBeLimited(ctx); err != nil {
		return nil, err
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}

	return contentcode.Apply(ctx, may, files, contentcode.Options{Prune: data.Bool("prune"), Publish: data.Bool("publish"), Review: data.String("review")})
}

func choices() []input.Field {
	return []input.Field{
		input.F("prune", "sometimes|boolean"),
		input.F("publish", "sometimes|boolean"),
		input.F("review", "sometimes|nullable|string|size:64"),
	}
}

// sent reads a .zip, or the texts by their paths.
func sent(r *web.Request) (modelcode.Files, input.Data, error) {
	data, err := input.ReadExact(r)
	if err != nil {
		return nil, data, err
	}
	data, err = data.Validate(r, append(choices(),
		input.F("file", fmt.Sprintf("required_without:files|file|max:%d", services.From(r).Settings.UploadKB)),
		input.F("files", "required_without:file|array"),
	)...)
	if err != nil {
		return nil, data, err
	}
	if upload := data.File("file"); upload != nil {
		file, err := upload.Open()
		if err != nil {
			return nil, data, err
		}
		defer file.Close()
		archive, err := io.ReadAll(file)
		if err != nil {
			return nil, data, err
		}
		files, err := contentcode.Set.Unpack(archive)

		return files, data, err
	}
	texts := map[string]string{}
	listed, _ := data.Get("files")
	for name, text := range ordered.Entries(listed) {
		text, ok := text.(string)
		if !ok {
			return nil, data, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "Each file must be a text.", map[string][]string{"files": {"string"}})
		}
		texts[name] = text
	}
	files, err := contentcode.Set.Take(texts)

	return files, data, err
}

// The repository of the organization.

func ShowRepository(r *web.Request) *web.Response {
	found, err := stored(r)
	if db.IsNotFound(err) {
		return api.OK((*models.ContentRepositorySummary)(nil))
	}
	if err != nil {
		return web.Fail(err)
	}
	shown := found.Summary()

	return api.OK(&shown)
}

func stored(ctx context.Context) (models.ContentRepository, error) {
	return tenant.Query[models.ContentRepository](ctx).First(ctx)
}

// SaveRepository reads the repository before it keeps the address, so that a wrong token is known
// now. Without a token in the request, the one of before stays, but only for the same server.
func SaveRepository(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("url", "required|string|max:2048"),
		input.F("branch", "required|string", input.Matching(repository.IsBranch)),
		input.F("folder", "sometimes|nullable|string", input.Matching(repository.IsFolder)),
		input.F("username", "sometimes|nullable|string|max:255"),
		input.F("token", "sometimes|nullable|string|max:2000"),
	)
	if err != nil {
		return web.Fail(err)
	}
	guard := services.From(r).Guard
	if err := repository.Check(r, guard, data.String("url")); err != nil {
		return web.Fail(err)
	}
	found, err := stored(r)
	isNew := db.IsNotFound(err)
	if err != nil && !isNew {
		return web.Fail(err)
	}
	next := found
	next.URL, next.Branch, next.Folder, next.Username = data.String("url"), data.String("branch"), data.String("folder"), data.String("username")
	if next.URL != found.URL || next.Branch != found.Branch || next.Folder != found.Folder {
		next.AppliedCommit, next.AppliedAt = nil, nil
	}
	switch token := data.String("token"); {
	case token != "":
		sealed, err := crypt.EncryptString(r, token)
		if err != nil {
			return web.Fail(err)
		}
		next.Token = &sealed
	case data.Has("token") || !sameServer(found.URL, next.URL):
		next.Token = nil // it would be shown to another server
	}
	checkout, err := open(r, &next)
	if err != nil {
		return web.Fail(err)
	}
	checkout.Close()

	err = db.Transaction(r, func(ctx context.Context) error {
		if isNew {
			err = tenant.Create(ctx, &next)
		} else {
			err = model.Save(ctx, &next)
		}
		if err != nil {
			return err
		}

		return audit.Record(ctx, models.RepositoryChanged, audit.OfOrganization(ctx), audit.Details{"host": host(next.URL)})
	})
	if err != nil {
		return web.Fail(err)
	}
	shown := next.Summary()

	return api.OK(&shown)
}

func host(address string) string {
	parsed, err := url.Parse(address)
	if err != nil {
		return ""
	}

	return parsed.Host
}

func sameServer(before, after string) bool {
	a, errA := url.Parse(before)
	b, errB := url.Parse(after)

	return errA == nil && errB == nil && a.Scheme == b.Scheme && strings.EqualFold(a.Host, b.Host)
}

func DestroyRepository(r *web.Request) *web.Response {
	found, err := stored(r)
	if err != nil {
		return web.Fail(err)
	}
	err = audit.Change(r, models.RepositoryChanged, audit.OfOrganization(r), nil, func(ctx context.Context) error { return model.Delete(ctx, &found) })
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func open(ctx context.Context, at *models.ContentRepository) (*repository.Checkout, error) {
	address := repository.Address{URL: at.URL, Branch: at.Branch, Folder: at.Folder, Username: at.Username}
	if at.Token != nil {
		token, err := crypt.DecryptString(ctx, *at.Token)
		if err != nil {
			return nil, api.Fail(http.StatusUnprocessableEntity, api.RepositoryInvalid, "The token cannot be read any more. Type it again.", map[string]string{"field": "token"})
		}
		address.Token = token
	}

	return repository.Open(ctx, services.From(ctx).Guard, address, contentcode.Set)
}

type pulled struct {
	Commit string `json:"commit"`
	*contentcode.Plan
}

// PlanRepository tells what the last commit of the branch would change here.
func PlanRepository(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err == nil {
		data, err = data.Validate(r, input.F("prune", "sometimes|boolean"))
	}
	if err != nil {
		return web.Fail(err)
	}
	_, commit, files, err := last(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := planOf(r, files, data.Bool("prune"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(pulled{commit, found})
}

func last(ctx context.Context) (found models.ContentRepository, commit string, files modelcode.Files, err error) {
	if found, err = stored(ctx); err != nil {
		return found, "", nil, err
	}
	checkout, err := open(ctx, &found)
	if err != nil {
		return found, "", nil, err
	}
	defer checkout.Close()
	files, err = checkout.Files()

	return found, checkout.Commit, files, err
}

// ImportRepository applies the commit that somebody reviewed, and no other.
func ImportRepository(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err == nil {
		data, err = data.Validate(r, append(choices(), input.F("commit", "required|string|size:40"))...)
	}
	if err != nil {
		return web.Fail(err)
	}
	found, commit, files, err := last(r)
	if err != nil {
		return web.Fail(err)
	}
	if commit != data.String("commit") {
		return web.Fail(api.Fail(http.StatusConflict, api.VersionConflict, "The branch has another commit now. Read the plan again.", map[string]string{"reason": "review_stale"}))
	}
	var applied *contentcode.Plan
	err = db.Transaction(r, func(ctx context.Context) error {
		if applied, err = apply(ctx, files, data); err != nil {
			return err
		}

		return model.Update(ctx, &found, db.Values{"applied_commit": commit, "applied_at": date.Now(ctx)})
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(pulled{commit, applied})
}

type proposed struct {
	Branch string `json:"branch"`
	Commit string `json:"commit"`
	Files  int    `json:"files"`
}

// Propose writes what there is here to a new branch of the repository. The branch that is read
// only changes there, by who reviews and merges.
func Propose(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err == nil {
		data, err = data.Validate(r,
			input.F("message", "required|string|max:500"),
			input.F("branch", "sometimes|nullable|string", input.Matching(repository.IsBranch)),
		)
	}
	if err != nil {
		return web.Fail(err)
	}
	found, err := stored(r)
	if err != nil {
		return web.Fail(err)
	}
	checkout, err := open(r, &found)
	if err != nil {
		return web.Fail(err)
	}
	defer checkout.Close()
	before, err := checkout.Files()
	if err != nil {
		return web.Fail(err)
	}
	files, unreadable, err := written(r, before)
	if err != nil {
		return web.Fail(err)
	}
	// What cannot be written here did not go away.
	for _, name := range unreadable {
		if text, ok := before[name]; ok {
			files[name] = text
		}
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	same, err := contentcode.Same(r, may, before)
	if err != nil {
		return web.Fail(err)
	}
	// Nor is what a person wrote in another way a change to review.
	for name := range files {
		if same[name] {
			files[name] = before[name]
		}
	}
	now := date.Now(r).UTC()
	branch := data.String("branch")
	if branch == "" {
		branch = "mad-dash/" + now.Format("2006-01-02-150405")
	}
	commit, changed, err := checkout.Propose(r, repository.Proposal{
		Branch: branch, Message: data.String("message"), At: now,
		// The address of a person is not for a repository that others read.
		Author: author(r), Email: "mad-dash@" + ownHost(r),
	}, before, files)
	if err != nil {
		return web.Fail(err)
	}
	err = audit.Record(r, models.ContentProposed, audit.OfOrganization(r), audit.Details{"branch": branch, "files": changed})
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(proposed{branch, commit, changed})
}

func author(r *web.Request) string {
	if user := r.User[models.User](); user != nil && user.Name != "" {
		return strings.Map(func(c rune) rune {
			if strings.ContainsRune("<>\r\n", c) {
				return -1
			}

			return c
		}, user.Name)
	}

	return "mad-dash"
}

func ownHost(ctx context.Context) string {
	parsed, err := url.Parse(services.From(ctx).Settings.StudioURL)
	if err != nil || parsed.Hostname() == "" {
		return "localhost"
	}

	return parsed.Hostname()
}
