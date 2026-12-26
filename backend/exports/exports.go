// Package exports makes the files with all the rows of a table, or with a whole dashboard, away
// from the request. Each file is of who asked, is made with what they may read, and is there for
// a while.
package exports

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/api"
	"app/audit"
	"app/boards"
	"app/customers"
	"app/engine/dashboard"
	"app/engine/ordered"
	"app/engine/sheet"
	"app/input"
	"app/models"
	"app/outside"
	"app/permissions"
	"app/prints"
	"app/rowaccess"
	"app/services"
	"app/tenant"
)

// Formats are the kinds of file.
var Formats = []string{string(sheet.CSV), string(sheet.XLSX), string(sheet.JSON), string(sheet.PDF), string(sheet.HTML),
	string(sheet.ODS), string(sheet.RTF), string(sheet.XLS), string(sheet.DOCX)}

// IsForPeople says that no machine reads that kind of file.
func IsForPeople(format string) bool {
	return slices.Contains([]string{string(sheet.PDF), string(sheet.HTML), string(sheet.RTF), string(sheet.DOCX)}, format)
}

// columns are the most that some kinds of file may have.
var columns = map[sheet.Format]int{sheet.XLS: sheet.OldColumns, sheet.RTF: sheet.RichColumns}

const (
	// These are how many an owner may have at the same time: the queue is for everybody. A link
	// or a token is of many people, who are slowed down one by one in the routes.
	unfinishedOfMember, unfinishedOfVisitors = 3, 10
	// visitorAge is for how long the file of a visitor is there. Nobody comes back for it.
	visitorAge = time.Hour
)

// fields say what is in the file. They are the ones of the request that draws it.
var fields = []string{"dash", "mode", "params", "filters", "reading", "sorts", "document"}

// Owner is who asked for a file and may see it: a member, or everybody who has a public link
// or the token of an embed.
type Owner struct{ user, link, token *int64 }

// Member is the one of the request.
func Member(ctx context.Context) Owner { return Owner{user: new(tenant.UserID(ctx))} }

// Visitor is who came without an account.
func Visitor(visit *outside.Visit) Owner {
	if visit.Channel == models.EmbedChannel {
		return Owner{token: new(visit.TokenID)}
	}

	return Owner{link: new(visit.LinkID)}
}

func (o Owner) isVisitor() bool { return o.user == nil }

// Files are the ones of the owner that are still there.
func (o Owner) Files(ctx context.Context) *model.Builder[models.Export] {
	files := tenant.Query[models.Export](ctx).Where("expires_at", ">", date.Now(ctx))
	switch {
	case o.link != nil:
		return files.WhereEq("public_link_id", *o.link)
	case o.token != nil:
		return files.WhereEq("embed_token_id", *o.token)
	}

	return files.WhereEq("user_id", *o.user)
}

// Find gives a file to its owner, and to nobody else.
func (o Owner) Find(ctx context.Context, ulid string) (*models.Export, error) {
	export, err := o.Files(ctx).WhereEq("ulid", ulid).First(ctx)
	if db.IsNotFound(err) {
		return nil, api.Fail(http.StatusNotFound, api.ResourceNotFound, "The export was not found.")
	}

	return &export, err
}

// Ask leaves a file with all the rows of a table for the queue. The locale is for numbers
// written for a reader, and nil for numbers written for a machine. Asking again for one that
// is not ready yet gives the same one.
func Ask(ctx context.Context, may *permissions.Permissions, widget string, data input.Data, format string, locale *string) (*models.Export, error) {
	card, _, err := find(ctx, may, widget, data)
	if err != nil {
		return nil, err
	}
	owner := Member(ctx)
	if err := owner.mustDownload(ctx); err != nil {
		return nil, err
	}
	title := card.Name
	if template, err := templateOf(ctx, card, data, format); err != nil {
		return nil, err
	} else if template != nil {
		title = template.Name
	} else if format == string(sheet.PDF) && services.From(ctx).Paper == nil {
		return nil, noPDF()
	}

	return owner.keep(ctx, &models.Export{WidgetULID: &widget, Title: title, Format: format, Locale: locale}, data)
}

// BoardFormats are the files that a whole dashboard may be.
var BoardFormats = []string{string(sheet.PDF), string(sheet.XLSX)}

// AskBoard leaves a dashboard in a file for the queue, with the values that the reader gave to
// its filters.
func AskBoard(ctx context.Context, owner Owner, ulid string, data input.Data, format, locale string) (*models.Export, error) {
	board, err := owner.open(ctx, ulid, data, sheet.Format(format))
	if err != nil {
		return nil, err
	}
	if err := owner.mustDownload(ctx); err != nil {
		return nil, err
	}
	if format == string(sheet.PDF) && prints.Missing(ctx) {
		return nil, prints.NoPDF()
	}

	return owner.keep(ctx, &models.Export{DashboardULID: &ulid, Title: board.Name, Format: format, Locale: &locale}, data)
}

func (o Owner) keep(ctx context.Context, export *models.Export, data input.Data) (*models.Export, error) {
	asked := &ordered.Map{}
	for _, field := range fields {
		if value, sent := data.Get(field); sent {
			asked.Set(field, value)
		}
	}
	written, err := ordered.Canonical(asked)
	if err != nil {
		return nil, err
	}
	whole, err := json.Marshal([]any{export.WidgetULID, export.DashboardULID, export.Format, export.Locale, string(written), tenant.DatabaseOf(ctx)})
	if err != nil {
		return nil, err
	}
	age, most := services.From(ctx).Settings.Exports.Age, unfinishedOfMember
	if o.isVisitor() {
		age, most = min(age, visitorAge), unfinishedOfVisitors
	}
	name := []rune(export.Title)
	export.UserID, export.PublicLinkID, export.EmbedTokenID = o.user, o.link, o.token
	if customer := tenant.DatabaseOf(ctx); customer != 0 {
		export.CustomerID = &customer
	}
	export.Title = string(name[:min(len(name), 200)])
	hash := sha256.Sum256(whole)
	export.Asked, export.AskedHash = string(written), hex.EncodeToString(hash[:])
	export.Status, export.ExpiresAt = models.ExportWaiting, date.Now(ctx).Add(age)

	isNew := false
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		waiting, err := o.Files(ctx).WhereIn("status", []string{models.ExportWaiting, models.ExportRunning}).Get(ctx)
		if err != nil {
			return err
		}
		if same := slices.IndexFunc(waiting, func(e models.Export) bool { return e.AskedHash == export.AskedHash }); same >= 0 {
			export = &waiting[same]

			return nil
		}
		isNew = true
		if len(waiting) >= most {
			return api.Fail(http.StatusTooManyRequests, api.ExportTooMany, "Wait for the exports that are being made.")
		}

		return tenant.Create(ctx, export)
	})
	if err != nil {
		return nil, err
	}
	if !isNew {
		return export, nil
	}
	if _, err := queue.Dispatch(ctx, Write{export.ID}); err != nil {
		return nil, err
	}

	return o.Find(ctx, export.ULID)
}

func noPDF() error {
	return api.Fail(http.StatusUnprocessableEntity, api.ExportNoPDF, "This installation cannot make PDF files: the program for it, Typst, is not installed.")
}

// find gives the table where the person sees it.
func find(ctx context.Context, may *permissions.Permissions, widget string, data input.Data) (*boards.Card, *boards.Request, error) {
	request := &boards.Request{Origin: "export", Access: dashboard.Access{Studio: true}, Table: boards.FirstPage()}
	card, err := boards.Find(ctx, may, request, widget, data.String("dash"), data.String("mode") == "draft")
	if err != nil {
		return nil, nil, err
	}
	if err := request.Read(data); err != nil {
		return nil, nil, err
	}

	if request.Table.Path != nil {
		return card, request, nil // it may end in a table, and reading it says so
	}

	return card, request, card.MustBeTable()
}

// File is where the file of a ready export is.
func (o Owner) File(ctx context.Context, ulid string) (path, name string, err error) {
	export, err := o.take(ctx, ulid)
	if err != nil {
		return "", "", err
	}
	if err := audit.Record(ctx, models.DownloadedAction, export.subject, audit.Details{"format": export.Format, "rows": export.RowCount}); err != nil {
		return "", "", err
	}

	return where(ctx, export.ULID), sheet.FileName(export.Title, sheet.Format(export.Format)), nil
}

// taken is an export that its owner may take, and the cards that it is of.
type taken struct {
	*models.Export
	subject audit.Subject
	board   *models.Dashboard // nil for a table by itself
	cards   []*boards.Card
}

// take gives a ready export. Who lost the access to what is in it since it was made does not
// get it.
func (o Owner) take(ctx context.Context, ulid string) (*taken, error) {
	export, err := o.Find(ctx, ulid)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(where(ctx, export.ULID)); export.Status != models.ExportReady || err != nil {
		return nil, api.Fail(http.StatusNotFound, api.ResourceNotFound, "The file is not ready, or is not there any more.")
	}
	data, err := asked(export)
	if err != nil {
		return nil, err
	}
	if ctx, err = as(ctx, export); err != nil {
		return nil, err
	}
	subject, board, cards, err := o.contents(ctx, export, data)
	if err != nil {
		return nil, err
	}
	if err := o.mustDownload(ctx); err != nil {
		return nil, err
	}
	scope, err := scopeOf(ctx, board, cards)
	if err != nil {
		return nil, err
	}
	if export.Scope == nil || *export.Scope != scope {
		return nil, api.Fail(http.StatusForbidden, api.ExportOutdated, "What you may read changed after the file was made. Export the table again.")
	}

	return &taken{export, subject, board, cards}, nil
}

// mustDownload is about who takes the file: a member, by their groups, or a visitor, by what
// the author of the link or of the token chose.
func (o Owner) mustDownload(ctx context.Context) error {
	if !o.isVisitor() {
		return permissions.MustDownload(ctx)
	}
	if !outside.Of(ctx).Downloads {
		return permissions.NoDownloads()
	}

	return nil
}

// as is the context of the customer whose databases were open when the file was asked for.
func as(ctx context.Context, export *models.Export) (context.Context, error) {
	if export.CustomerID == nil || export.UserID == nil { // a visitor came with it
		return ctx, nil
	}
	theirs, err := customers.Visible(ctx).WhereEq("id", *export.CustomerID).WhereNull("archived_at").Exists(ctx)
	if err == nil && !theirs {
		err = api.NotFound()
	}

	return tenant.WithDatabaseOf(ctx, *export.CustomerID), err
}

// contents are the cards that a file is of, when its owner still sees them.
func (o Owner) contents(ctx context.Context, export *models.Export, data input.Data) (audit.Subject, *models.Dashboard, []*boards.Card, error) {
	if export.DashboardULID != nil {
		board, err := o.open(ctx, *export.DashboardULID, data, sheet.Format(export.Format))
		if err != nil {
			return audit.Subject{}, nil, nil, err
		}
		cards, err := board.cards(ctx)

		return audit.OfDashboard(board.Document.Dashboard), board.Document.Dashboard, cards, err
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return audit.Subject{}, nil, nil, err
	}
	card, request, err := find(ctx, may, *export.WidgetULID, data)
	if err != nil {
		return audit.Subject{}, nil, nil, err
	}
	cards, err := withLenders(ctx, card, request)

	return audit.Subject{Kind: audit.Widget, Ref: *export.WidgetULID, Name: export.Title}, request.Dashboard, cards, err
}

// withLenders adds the cards whose numbers are the goals of this one, and so are in its file.
func withLenders(ctx context.Context, card *boards.Card, request *boards.Request) ([]*boards.Card, error) {
	lenders, err := card.Lenders(ctx, request)

	return append([]*boards.Card{card}, lenders...), err
}

// scopeOf tells apart what a person may read of some cards at one time and at another.
func scopeOf(ctx context.Context, board *models.Dashboard, cards []*boards.Card) (string, error) {
	rows, keys := map[int64]string{}, map[string]string{}
	for _, card := range cards {
		if card.Source == nil {
			continue
		}
		key, known := rows[card.Source.ID]
		if !known {
			var err error
			if key, _, err = keyOf(ctx, card.Source, func() (*models.DataSource, error) { return card.Reads(ctx, board) }); err != nil {
				return "", err
			}
			rows[card.Source.ID] = key
		}
		keys[card.Widget.ULID] = within(card.Source, key)
	}

	return hashed(keys)
}

const (
	everyRow = "every" // as sqlgen says it
	noRow    = "none"
)

// keyOf tells what somebody may read of a source, and which one answers: each customer may have
// its own database.
func keyOf(ctx context.Context, source *models.DataSource, answering func() (*models.DataSource, error)) (key string, every bool, err error) {
	scope, err := rowaccess.Scope(ctx, source)
	var from *models.DataSource
	if err == nil {
		from, err = answering()
	}
	if _, refused := errors.AsType[*api.Error](err); refused {
		return noRow, false, nil
	}
	if err != nil {
		return "", false, err
	}
	if key, err = scope.Key(); err != nil {
		return "", false, err
	}
	every = key == everyRow
	if from.ID != source.ID {
		key += " " + from.ULID
	}

	return key, every, nil
}

// within has the source, because a widget may be moved to another one, with other rules.
func within(source *models.DataSource, key string) string { return source.ULID + " " + key }

func hashed(keys map[string]string) (string, error) {
	written, err := json.Marshal(keys, json.Deterministic(true))
	sum := sha256.Sum256(written)

	return hex.EncodeToString(sum[:]), err
}

func asked(export *models.Export) (input.Data, error) {
	written, err := ordered.Decode([]byte(export.Asked))

	return input.NewData(written), err
}

// Delete forgets an export. One that is being made stops.
func Delete(ctx context.Context, export *models.Export) error {
	if _, err := tenant.Query[models.Export](ctx).WhereEq("id", export.ID).Delete(ctx); err != nil {
		return err
	}

	return discard(where(ctx, export.ULID))
}

// Prune deletes the exports whose time is over, of every organization, and the files that
// no export has.
func Prune(ctx context.Context) (int, error) {
	old, err := tenant.Unscoped[models.Export]("the files of every organization are in one place").
		Where("expires_at", "<=", date.Now(ctx)).Delete(ctx)
	if err != nil {
		return 0, err
	}
	directory := services.From(ctx).Settings.Exports.Directory
	// The files are listed before the rows: one that appears between the two has its row.
	files, err := os.ReadDir(directory)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return int(old), err
	}
	left, err := tenant.Unscoped[models.Export]("the files of every organization are in one place").Pluck[string](ctx, "ulid")
	if err != nil {
		return int(old), err
	}
	// After the exports: one that is closed between the two is in this list.
	closed, err := tenant.Unscoped[models.ClosedReport]("the files of every organization are in one place").Pluck[string](ctx, "ulid")
	if err != nil {
		return int(old), err
	}
	known := map[string]bool{}
	for _, ulid := range append(left, closed...) {
		known[ulid] = true
	}
	for _, file := range files {
		if !known[file.Name()] {
			err = errors.Join(err, discard(filepath.Join(directory, file.Name())))
		}
	}

	return int(old), err
}

func where(ctx context.Context, ulid string) string {
	return filepath.Join(services.From(ctx).Settings.Exports.Directory, ulid)
}

func discard(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	return nil
}
