// Package seeders fills an installation with an organization to develop, test and show the
// product with. Never run them where strangers can sign in: the password is public.
package seeders

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"io/fs"
	"os"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/boards"
	"app/handlers/accounts"
	"app/models"
	"app/permissions"
	"app/samples"
	"app/services"
	"app/solutions"
	"app/sources"
	"app/tenant"
)

var All = []laravel.Seeder{
	{Name: "demo", Run: demo},
	{Name: "showcase", Run: showcase},
	{Name: "enterprise", Run: enterprise},
	{Name: "monitoring", Run: monitoring},
}

const (
	email    = "demo@mad-dash.dev"
	password = "mad-dash-demo"
)

// database is one that a package reads. Its file is made when there is none.
type database struct {
	file string
	fill func(context.Context, *sql.Tx) error
}

var sales = database{"sales", sell}

//go:embed demo.mad-dash.json
var demoContent []byte

// demo is what the browser tests expect: an account and two dashboards that lead to each
// other.
func demo(ctx context.Context) error {
	ctx, err := enter(ctx)
	if err != nil {
		return err
	}
	_, err = install(ctx, demoContent, sales)

	return err
}

// enter returns the context of the organization of the account, both made the first time.
func enter(ctx context.Context) (context.Context, error) {
	user, err := model.Query[models.User]().WhereEq("email", email).First(ctx)
	if db.IsNotFound(err) {
		now := date.Now(ctx)
		user = models.User{Name: "Demo User", Email: email, EmailVerifiedAt: &now, Locale: "pt-BR"}
		if err := user.SetPassword(ctx, password); err != nil {
			return nil, err
		}
		err = accounts.Open(ctx, &user, "Demo Org", "demo", "")
	}
	if err != nil {
		return nil, err
	}
	member, err := tenant.Unscoped[models.Membership]("the account says which organization to fill").
		WhereEq("user_id", user.ID).WhereEq("role", models.Owner).With("organization").OrderBy("id").First(ctx)
	if err != nil {
		return nil, err
	}

	return tenant.WithMembership(ctx, &member), nil
}

// install puts a solution package over its database and publishes its dashboards.
// Once it is there, it belongs to whoever is using it, and none is returned.
func install(ctx context.Context, content []byte, over database) ([]*models.Dashboard, error) {
	document, err := solutions.Read(ctx, content)
	if err != nil {
		return nil, err
	}
	if there, err := has(ctx, document); err != nil || there {
		return nil, err
	}
	in := services.From(ctx)
	source, err := over.connect(ctx, in.Databases, document.Sources[0].Name)
	if err != nil {
		return nil, err
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}
	installation := solutions.Install{Document: document, Mapping: map[string]any{document.Sources[0].Key: source.ULID}, Key: document.Key}
	plan, err := installation.Plan(ctx, may, []byte(in.Settings.Key))
	if err != nil {
		return nil, err
	}
	result, err := installation.Apply(ctx, may, []byte(in.Settings.Key), plan.ReviewToken)
	if err != nil {
		return nil, err
	}
	published := make([]*models.Dashboard, len(result.Dashboards))
	for i, opened := range result.Dashboards {
		board, err := tenant.Query[models.Dashboard](ctx).WhereEq("ulid", opened.ULID).First(ctx)
		if err != nil {
			return nil, err
		}
		if _, _, err := boards.Publish(ctx, &board, nil); err != nil {
			return nil, err
		}
		published[i] = &board
	}

	return published, nil
}

// has tells whether the organization has the package, or a dashboard with one of its names.
func has(ctx context.Context, document *solutions.Document) (bool, error) {
	installed, err := tenant.Query[models.SolutionInstallation](ctx).WhereEq("key", document.Key).Exists(ctx)
	if err != nil || installed {
		return installed, err
	}
	slugs := make([]string, len(document.Dashboards))
	for i, board := range document.Dashboards {
		slugs[i] = board.Key
	}

	return tenant.WithTrash[models.Dashboard](ctx).WhereIn("slug", slugs).Exists(ctx)
}

func (d database) connect(ctx context.Context, databases *sources.Databases, name string) (*models.DataSource, error) {
	found, err := tenant.Query[models.DataSource](ctx).WhereEq("name", name).First(ctx)
	if !db.IsNotFound(err) {
		return &found, err
	}
	path := databases.DemoFile(d.file)
	source := &models.DataSource{
		Name: name, Engine: "sqlite", Mode: "direct", Database: &path, ReadOnly: true, Status: "ok", CreatedBy: tenant.Author(ctx),
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := samples.Write(ctx, path, d.fill); err != nil {
			return nil, err
		}
	}
	if err := databases.Check(ctx, source); err != nil {
		return nil, err
	}
	if err := tenant.Create(ctx, source); err != nil {
		return nil, err
	}
	_, err = databases.Schema(ctx, source, true)

	return source, err
}
