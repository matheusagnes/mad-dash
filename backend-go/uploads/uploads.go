package uploads

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/str"

	"app/api"
	"app/engine/intake"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/sources"
	"app/tenant"
)

type Mode string

const (
	Create  Mode = "create"
	Replace Mode = "replace"
)

// Store is where the tables of an organization go.
type Store struct {
	Databases *sources.Databases
	Key       []byte // to sign what somebody reviewed
}

// Source is the connection to the tables, for who may know of it. It is nil until there is
// one. A file has whole tables, and its history says how many rows they have, so nobody
// whose rows are restricted gets here.
func (s *Store) Source(ctx context.Context, may *permissions.Permissions) (*models.DataSource, error) {
	if err := rowaccess.MustManageSources(ctx); err != nil {
		return nil, err
	}
	path := s.Databases.OwnFile(ctx)
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("engine", "sqlite").WhereEq("database", path).OrderBy("id").First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !may.See(models.DataSourceSubject, source.ID) {
		return nil, api.NotFound()
	}

	return &source, nil
}

// MustImport is Source for who is going to change the tables.
func (s *Store) MustImport(ctx context.Context, may *permissions.Permissions) (*models.DataSource, error) {
	if !s.Databases.AllowsFiles() {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.UploadsDisabled,
			"CSV upload is disabled because SQLite data sources are turned off on this server.")
	}
	source, err := s.Source(ctx, may)
	if err != nil {
		return nil, err
	}
	if source != nil {
		return source, may.MustEdit(models.DataSourceSubject, source.ID)
	}
	// The tables are still there when their connection is in the trash. A new one would show
	// them to everybody.
	restricted, err := s.discardedRestricted(ctx)
	if err == nil && restricted && !tenant.Role(ctx).Includes(models.Admin) {
		err = api.Fail(http.StatusForbidden, api.AuthForbidden, "The connection to the uploads was restricted before it was deleted.",
			map[string]string{"reason": "restricted_uploads_deleted"})
	}

	return nil, err
}

func (s *Store) discardedRestricted(ctx context.Context) (bool, error) {
	return tenant.WithTrash[models.DataSource](ctx).WhereEq("engine", "sqlite").WhereEq("database", s.Databases.OwnFile(ctx)).
		WhereNotNull("deleted_at").WhereEq("restricted", true).Exists(ctx)
}

// Import is a file that somebody wants as a table.
type Import struct {
	Table    string
	Mode     Mode
	FileName string
	Hash     string // of the file, SHA-256 in hexadecimal
	Review   *intake.Review
}

// Columns of the table, with names that SQL takes and that are not repeated.
func (i *Import) Columns() []Column {
	columns := make([]Column, len(i.Review.Headers))
	used := map[string]bool{}
	for n, label := range i.Review.Headers {
		base := columnName(label)
		if base == "" {
			base = fmt.Sprintf("column_%d", n+1)
		}
		name := base
		for again := 2; used[name]; again++ {
			name = fmt.Sprintf("%s_%d", base, again)
		}
		used[name] = true
		columns[n] = Column{name, label, i.Review.Types[n]}
	}

	return columns
}

var notInName = regexp.MustCompile(`[^a-z0-9]+`)

func columnName(label string) string {
	const longest = 60

	name := strings.Trim(notInName.ReplaceAllString(strings.ToLower(str.ASCII(label)), "_"), "_")
	if name != "" && name[0] >= '0' && name[0] <= '9' {
		name = "c_" + name
	}

	return name[:min(len(name), longest)]
}

// Sheet is nil for a file that has none.
func (i *Import) Sheet() *string {
	if i.Review.Sheet == "" {
		return nil
	}

	return &i.Review.Sheet
}

// Plan is what an import would do now.
type Plan struct {
	Existing  *Existing
	CanImport bool
	Token     string // proves that somebody saw exactly this
}

func (s *Store) Plan(ctx context.Context, i *Import) (*Plan, error) {
	existing, err := s.file(ctx).existing(ctx, i.Table)
	if err != nil {
		return nil, err
	}
	revisions, err := tenant.Query[models.UploadImport](ctx).WhereEq("table_name", i.Table).OrderByDesc("id").Limit(1).Pluck[int64](ctx, "id")
	if err != nil {
		return nil, err
	}
	seen, err := json.Marshal([]any{
		"upload", tenant.Organization(ctx).ID, i.Hash, i.Table, i.Mode, i.Sheet(), i.Columns(), existing, revisions,
	})
	if err != nil {
		return nil, err
	}
	signature := hmac.New(sha256.New, s.Key)
	signature.Write(seen)

	return &Plan{existing, (existing == nil) == (i.Mode == Create), hex.EncodeToString(signature.Sum(nil))}, nil
}

func (s *Store) file(ctx context.Context) file { return file{s.Databases.OwnFile(ctx)} }

// Apply makes the table. The check looks at the plan as it is when nobody else can change
// the tables any more.
func (s *Store) Apply(ctx context.Context, may *permissions.Permissions, i *Import, check func(*Plan) error) (*models.DataSource, *models.UploadImport, error) {
	columns := i.Columns()
	rows, err := s.file(ctx).stage(ctx, columns, i.Review.Cells(ctx))
	if err != nil {
		return nil, nil, err
	}
	defer rows.done()
	described, err := json.Marshal(columns)
	if err != nil {
		return nil, nil, err
	}

	var source *models.DataSource
	record := &models.UploadImport{
		CreatedBy: tenant.Author(ctx), Imported: i.Table, FileName: printable(i.FileName), FileHash: i.Hash,
		SheetName: i.Sheet(), Mode: string(i.Mode), RowCount: i.Review.Rows, Columns: string(described),
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		plan, err := s.Plan(ctx, i)
		if err != nil {
			return err
		}
		if err := check(plan); err != nil {
			return err
		}
		if source, err = s.connect(ctx, may); err != nil {
			return err
		}
		if err := rows.swap(ctx, i.Table); err != nil {
			return err
		}
		storage, err := rowaccess.Storage(s.Databases.OwnFile(ctx))
		if err != nil {
			return err
		}
		record.DataSourceID, record.StorageFingerprint = &source.ID, &storage
		if err := tenant.Create(ctx, record); err != nil {
			return err
		}

		// Last of all, so that what goes wrong before leaves the table as it was. Others see
		// the import only after this: the answers that are kept are named by the last one,
		// and an answer of the table of before must not be taken for one of this.
		return rows.commit(ctx)
	})
	if err != nil {
		return nil, nil, err
	}
	if _, err := s.Databases.Schema(ctx, source, true); err != nil {
		// The table is there all the same, and is found the next time somebody looks.
		slog.WarnContext(ctx, "The tables that were uploaded cannot be listed.", "error", err)
	}

	return source, record, nil
}

// connect gives the connection to the file, that is made with the first table. The file is
// ours, so it needs no test.
func (s *Store) connect(ctx context.Context, may *permissions.Permissions) (*models.DataSource, error) {
	source, err := s.MustImport(ctx, may)
	if err != nil {
		return nil, err
	}
	now := date.Now(ctx)
	if source == nil {
		restricted, err := s.discardedRestricted(ctx)
		if err != nil {
			return nil, err
		}
		source = &models.DataSource{
			Name: "Uploads", Engine: "sqlite", Mode: "direct", Database: new(s.Databases.OwnFile(ctx)), ReadOnly: true,
			Status: "ok", LastCheckedAt: &now, CreatedBy: tenant.Author(ctx), Restricted: restricted,
		}

		return source, tenant.Create(ctx, source)
	}
	if _, err := model.Query[models.DataSourceSchema]().WhereEq("data_source_id", source.ID).Delete(ctx); err != nil {
		return nil, err
	}

	return source, model.Update(ctx, source, db.Values{"status": "ok", "last_checked_at": now})
}

func printable(name string) string {
	const longest = 255

	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}

		return r
	}, name)
	if runes := []rune(name); len(runes) > longest {
		return string(runes[:longest])
	}

	return name
}
