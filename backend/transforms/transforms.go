// Package transforms keeps tables that are made of a query: what each one is made of, and each time
// that it was. ../lakes puts them in the lake.
package transforms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/boards"
	"app/engine/lake"
	"app/engine/params"
	"app/engine/result"
	"app/engine/sqlgen"
	"app/engine/sqltext"
	"app/engine/transform"
	"app/engine/widget"
	"app/lakes"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/services"
	"app/sources"
	"app/tenant"
	"app/versions"
)

func refused(field, reason, message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.TransformInvalid, message, map[string]string{"field": field, "reason": reason})
}

// Source gives a data source where the member may make tables. A table has every row of what it is
// made of, so it takes somebody who reads all of them.
func Source(ctx context.Context, may *permissions.Permissions, ulid string) (*models.DataSource, error) {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, err
	}

	return &source, mayMake(ctx, may, &source)
}

// SourceOf is Source for the one that a model reads.
func SourceOf(ctx context.Context, may *permissions.Permissions, dataset *models.Dataset) (*models.DataSource, error) {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", dataset.DataSourceID).First(ctx)
	if err != nil {
		return nil, err
	}

	return &source, mayMake(ctx, may, &source)
}

func mayMake(ctx context.Context, may *permissions.Permissions, source *models.DataSource) error {
	if err := may.MustEdit(models.DataSourceSubject, source.ID); err != nil {
		return err
	}
	if source.RowSecurityEnabled {
		return rowaccess.Refused("row_scope_not_copied")
	}
	if err := rowaccess.MustReadAll(ctx, source); err != nil {
		return err
	}
	if source.PerCustomer {
		return refused("dataSourceUlid", "per_customer", "Each customer has a database of their own here, and a table is not made in all of them yet.")
	}
	if source.Engine != models.LakeEngine {
		return refused("dataSourceUlid", "engine", "Tables are only made in the lake.")
	}

	return nil
}

// All are the ones that the member may know of, with their sources. The query of one tells what is in
// the tables, so it is for who could have written it.
func All(ctx context.Context, may *permissions.Permissions) ([]models.Transform, map[int64]*models.DataSource, error) {
	all, err := tenant.Query[models.Transform](ctx).OrderBy("label").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	found, err := tenant.Query[models.DataSource](ctx).Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	places := map[int64]*models.DataSource{}
	for i := range found {
		if !slices.ContainsFunc(all, func(one models.Transform) bool { return one.DataSourceID == found[i].ID }) {
			continue
		}
		err := mayMake(ctx, may, &found[i])
		if _, no := errors.AsType[*api.Error](err); no {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		places[found[i].ID] = &found[i]
	}

	return slices.DeleteFunc(all, func(one models.Transform) bool { return places[one.DataSourceID] == nil }), places, nil
}

// Find gives one to who may see and change it, with its source.
func Find(ctx context.Context, may *permissions.Permissions, ulid string) (*models.Transform, *models.DataSource, error) {
	found, err := tenant.Query[models.Transform](ctx).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, nil, err
	}
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", found.DataSourceID).First(ctx)
	if err != nil {
		return nil, nil, err
	}

	return &found, &source, mayMake(ctx, may, &source)
}

// Wish is how somebody wants a table to be made: of SQL, of a question over a model, or by code.
type Wish struct {
	Name          string // only when it is new
	Label         string
	Description   *string
	SQL           *string
	Code          *string // Python, that reads Reads
	Reads         []string
	ByService     bool // an API key asks
	Dataset       *models.Dataset
	Question      any
	Mode          string
	ChangedColumn *string
	Overlap       int64
	Key           []string
	Tags          []string
	Checks        []lake.Check
	// Converts is the model that the SQL was written from.
	Converts *models.Dataset

	columns []string // of the answer, for who asks
}

// settling is what else has to be true, or happen, for a change to be kept. It runs in the transaction of
// the change, with the organization held.
type settling func(ctx context.Context, made *models.Transform) error

var tableName = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

func badName() error {
	return refused("name", "name", "The name of a table has small letters, digits and _, and begins with a letter.")
}

// Create makes a transform, and leaves its first run in the queue.
func Create(ctx context.Context, source *models.DataSource, wish *Wish) (*models.Transform, error) {
	return create(ctx, source, wish, nil)
}

func create(ctx context.Context, source *models.DataSource, wish *Wish, settle settling) (*models.Transform, error) {
	if !tableName.MatchString(wish.Name) {
		return nil, badName()
	}
	made := &models.Transform{DataSourceID: source.ID, Name: wish.Name, CreatedBy: tenant.Author(ctx)}
	if err := wish.on(ctx, source, made); err != nil {
		return nil, err
	}
	if wish.Converts != nil {
		made.ConvertsID, made.ConvertsHash = &wish.Converts.ID, &wish.Converts.DefinitionHash
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if err := inOrder(ctx, made); err != nil {
			return err
		}
		table, err := lakes.Generate(ctx, source, made.Name, made.Label)
		if err != nil {
			return err
		}
		made.LakeTableID = &table.ID
		if err := tenant.Create(ctx, made); err != nil {
			return err
		}
		if settle != nil {
			if err := settle(ctx, made); err != nil {
				return err
			}
		}
		if err := remember(ctx, made, nil, nil); err != nil {
			return err
		}
		if err := audit.Record(ctx, models.TransformAdded, audit.OfTransform(made), audit.Details{"table": made.Name, "python": made.Code != nil}); err != nil {
			return err
		}

		return lakes.Queue(ctx, made, tenant.Author(ctx), models.TransformWhole, nil)
	})
	if err != nil {
		return nil, err
	}

	return made, StartNext(ctx)
}

// Edit changes one. What changes the rows makes all of them again.
func Edit(ctx context.Context, source *models.DataSource, made *models.Transform, wish *Wish) error {
	return edit(ctx, source, made, wish, nil, nil)
}

func edit(ctx context.Context, source *models.DataSource, made *models.Transform, wish *Wish, restored *int64, settle settling) error {
	before, edited := *made, *made
	if err := wish.on(ctx, source, &edited); err != nil {
		return err
	}
	same := made.Mode == edited.Mode && equal(made.SQL, edited.SQL) && equal(made.Code, edited.Code) && slices.Equal(made.Reads.V, edited.Reads.V) && equal(made.Question, edited.Question) && equal(made.DatasetID, edited.DatasetID) &&
		equal(made.ChangedColumn, edited.ChangedColumn) && slices.Equal(made.Key.V, edited.Key.V)
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if settle != nil {
			if err := settle(ctx, made); err != nil {
				return err
			}
		}
		if err := inOrder(ctx, &edited); err != nil {
			return err
		}
		if !same {
			// It would publish the rows of before.
			open, err := tenant.Query[models.TransformRun](ctx).WhereEq("open_transform_id", made.ID).Exists(ctx)
			if err != nil {
				return err
			}
			if open {
				return api.Fail(http.StatusConflict, api.TransformRunning, "This table is being made. Wait for it to end, or cancel it.")
			}
		}
		values := db.Values{
			"label": edited.Label, "description": edited.Description, "sql": edited.SQL, "code": edited.Code, "dataset_id": edited.DatasetID, "question": edited.Question,
			"mode": edited.Mode, "changed_column": edited.ChangedColumn, "overlap": edited.Overlap, "key": edited.Key, "reads": edited.Reads, "tags": edited.Tags, "checks": edited.Checks,
		}
		if err := model.Update(ctx, made, values); err != nil {
			return err
		}
		if _, err := tenant.Query[models.LakeTable](ctx).WhereEq("id", made.LakeTableID).Update(ctx, db.Values{"label": made.Label}); err != nil {
			return err
		}
		if err := remember(ctx, made, &before, restored); err != nil {
			return err
		}
		if err := audit.Record(ctx, models.TransformEdited, audit.OfTransform(made), audit.Details{"table": made.Name, "python": made.Code != nil}); err != nil || same {
			return err
		}

		return lakes.Queue(ctx, made, tenant.Author(ctx), models.TransformWhole, nil)
	})
	if err != nil || same {
		return err
	}

	return StartNext(ctx)
}

func equal[T comparable](a, b *T) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// Delete takes the table away with it.
func Delete(ctx context.Context, made *models.Transform) error {
	var table *models.LakeTable
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		others, err := tenant.Query[models.Transform](ctx).WhereEq("data_source_id", made.DataSourceID).Where("id", "<>", made.ID).OrderBy("label").Get(ctx)
		if err != nil {
			return err
		}
		for i := range others {
			if slices.Contains(others[i].Reads.V, made.Name) {
				return api.Fail(http.StatusConflict, api.TransformInUse, fmt.Sprintf("%q is made of this table. Change it first.", others[i].Label),
					map[string]string{"label": others[i].Label, "ulid": others[i].ULID})
			}
		}
		open, err := tenant.Query[models.TransformRun](ctx).WhereEq("open_transform_id", made.ID).Get(ctx)
		if err != nil {
			return err
		}
		for i := range open {
			if err := lakes.StopRun(ctx, &open[i]); err != nil {
				return err
			}
		}
		if made.LakeTableID != nil {
			found, err := tenant.Query[models.LakeTable](ctx).WhereEq("id", *made.LakeTableID).First(ctx)
			if err != nil && !db.IsNotFound(err) {
				return err
			}
			if err == nil {
				table = &found
				if _, err := tenant.Query[models.LakeTable](ctx).WhereEq("id", found.ID).Delete(ctx); err != nil {
					return err
				}
			}
		}
		if _, err := versions.Of(ctx, models.TransformKind, made.ID).Delete(ctx); err != nil {
			return err
		}
		if _, err := tenant.Query[models.Transform](ctx).WhereEq("id", made.ID).Delete(ctx); err != nil {
			return err
		}

		return audit.Record(ctx, models.TransformRemoved, audit.OfTransform(made), audit.Details{"table": made.Name})
	})
	if err != nil {
		return err
	}
	if table != nil {
		lakes.Remove(ctx, table)
	}

	return StartNext(ctx)
}

// on writes the wish in a transform, after asking the database for the columns of the answer.
func (w *Wish) on(ctx context.Context, source *models.DataSource, made *models.Transform) error {
	made.Label, made.Description, made.Mode, made.Overlap = strings.TrimSpace(w.Label), w.Description, w.Mode, 0
	made.SQL, made.Code, made.DatasetID, made.Question, made.ChangedColumn = nil, nil, nil, nil, nil
	made.Key = db.NewJSON(append([]string{}, w.Key...))
	labels, err := tags(w.Tags)
	if err != nil {
		return err
	}
	made.Tags = db.NewJSON(labels)
	if w.Code != nil {
		made.Key = *listed(nil)

		return w.ofCode(ctx, source, made)
	}
	if w.SQL != nil {
		made.SQL = w.SQL
		names, err := params.Placeholders(*w.SQL, source.Engine)
		if err != nil {
			return err
		}
		if len(names) > 0 {
			return refused("sql", "params", fmt.Sprintf("Nobody is there to give :%s a value when the table is made.", names[0]))
		}
	} else {
		if w.Dataset == nil || w.Dataset.DataSourceID != source.ID {
			return refused("datasetUlid", "dataset", "The model has to be of the same data source.")
		}
		text, err := json.Marshal(w.Question)
		if err != nil {
			return err
		}
		made.DatasetID, made.Question = &w.Dataset.ID, new(string(text))
	}
	question, err := compile(ctx, source, made)
	if err != nil {
		return err
	}
	answer, err := columnsOf(ctx, source, question)
	if err != nil {
		return err
	}
	columns := make([]string, len(answer))
	for i, column := range answer {
		columns[i] = column.Name
	}
	w.columns = columns
	if name := repeated(columns); name != "" {
		return refused("sql", "columns", fmt.Sprintf("Each column needs a name of its own, and %q is not one.", name))
	}
	if made.Mode == models.TransformChanged {
		if w.ChangedColumn == nil || !slices.Contains(columns, *w.ChangedColumn) {
			return refused("changedColumn", "missing", "The answer has no column with this name.")
		}
		if kind := answer[slices.Index(columns, *w.ChangedColumn)].Type; !slices.Contains([]result.Type{result.Date, result.Datetime, result.Number}, kind) {
			return refused("changedColumn", "mark", "What tells the new rows is a date, or a whole number.")
		}
		if len(w.Key) == 0 {
			return refused("key", "missing", "To change only some rows, the table needs columns that tell one from another.")
		}
		made.ChangedColumn, made.Overlap = w.ChangedColumn, w.Overlap
	}
	for _, name := range w.Key {
		if !slices.Contains(columns, name) {
			return refused("key", "missing", fmt.Sprintf("The answer has no column %q.", name))
		}
	}
	if made.Checks, err = checksOf(w.Checks, columns); err != nil {
		return err
	}
	known, err := tenant.Query[models.LakeTable](ctx).Pluck[string](ctx, "name")
	made.Reads = db.NewJSON(append([]string{}, transform.Reads(question.SQL, source.Engine, append(known, made.Name))...))

	return err
}

func listed(names []string) *db.JSON[[]string] { return new(db.NewJSON(append([]string{}, names...))) }

// checksOf refuses a check that could never tell anything. Without columns, nobody knows yet what they are.
func checksOf(wished []lake.Check, columns []string) (db.JSON[[]lake.Check], error) {
	checks := make([]lake.Check, len(wished))
	for i, check := range wished {
		check.ID, check.Columns = strconv.Itoa(i+1), append([]string{}, check.Columns...)
		for _, name := range check.Columns {
			if columns != nil && !slices.Contains(columns, name) {
				return db.JSON[[]lake.Check]{}, refused("checks", "checks", fmt.Sprintf("The answer has no column %q, which a check is about.", name))
			}
		}
		about := check.Kind == "unique" || check.Kind == "filled"
		if about == (len(check.Columns) == 0) || check.Limit < 0 || check.Kind == "drop" && check.Limit > 100 {
			return db.JSON[[]lake.Check]{}, refused("checks", "checks", "A check of unique or filled values is about some columns, and the others are about how many rows there are.")
		}
		checks[i] = check
	}

	return db.NewJSON(checks), nil
}

func repeated(columns []string) string {
	seen := map[string]bool{}
	for _, name := range columns {
		lower := strings.ToLower(name)
		if name == "" || seen[lower] {
			return cmpOr(name, "?")
		}
		seen[lower] = true
	}

	return ""
}

func cmpOr(text, otherwise string) string {
	if text == "" {
		return otherwise
	}

	return text
}

// inOrder refuses a table that would be made of itself, by however many steps.
func inOrder(ctx context.Context, made *models.Transform) error {
	others, err := tenant.Query[models.Transform](ctx).WhereEq("data_source_id", made.DataSourceID).Get(ctx)
	if err != nil {
		return err
	}
	reads := map[string][]string{}
	for i := range others {
		reads[others[i].Name] = others[i].Reads.V
	}
	reads[made.Name] = made.Reads.V
	if _, err := transform.Order(reads); err != nil {
		return refused("sql", "cycle", "This table would be made of itself.")
	}

	return nil
}

// compile gives the SQL of a transform, on this day.
func compile(ctx context.Context, source *models.DataSource, made *models.Transform) (sources.Question, error) {
	question := sources.Question{Options: sources.Clock(ctx)}
	if made.SQL != nil {
		question.SQL = *made.SQL

		return question, nil
	}
	if made.DatasetID == nil || made.Question == nil {
		return question, refused("datasetUlid", "dataset", "The model of this table is not there any more.")
	}
	dataset, err := tenant.Query[models.Dataset](ctx).WhereEq("id", *made.DatasetID).First(ctx)
	if db.IsNotFound(err) {
		return question, refused("datasetUlid", "dataset", "The model of this table is not there any more.")
	}
	if err != nil {
		return question, err
	}
	spec, err := decode(*made.Question)
	if err != nil {
		return question, err
	}
	card, err := boards.Try(ctx, string(widget.Model), spec, &dataset, source)
	if err != nil {
		return question, err
	}
	written, err := card.Write(ctx)
	if err != nil {
		return question, err
	}
	if !written.Whole {
		return question, refused("question", "calculated", "Take the calculations over the answer away: they are not in the SQL.")
	}
	if question.SQL, err = transform.Named(written.SQL, source.Engine, namesOf(written.Columns)); err != nil {
		return question, err
	}
	question.Values = map[string]any{}
	for _, param := range written.Params {
		question.Values[param.Name] = param.Default
	}

	return question, nil
}

// namesOf gives the columns of a question the names of the fields and metrics of the model. The same
// date by month and by year has two.
func namesOf(columns []sqlgen.Column) []transform.Column {
	named := make([]transform.Column, len(columns))
	seen := map[string]bool{}
	for i, column := range columns {
		name := strings.ReplaceAll(column.Ref, ".", "_")
		if seen[strings.ToLower(name)] && column.Bucket != "" {
			name += "_" + column.Bucket
		}
		first := name
		for n := 2; seen[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s_%d", first, n)
		}
		seen[strings.ToLower(name)] = true
		named[i] = transform.Column{Name: column.Key, As: name}
	}

	return named
}

// columnsOf asks for the answer without any of its rows.
func columnsOf(ctx context.Context, source *models.DataSource, question sources.Question) ([]sources.Column, error) {
	var err error
	if question.SQL, err = sqltext.Paged(question.SQL, source.Engine, 0, 0); err != nil {
		return nil, err
	}
	question.Limit = 1
	answer, err := services.From(ctx).Databases.Ask(ctx, source, question, sources.Origin{Name: origin}, sources.Keep{})
	if err != nil {
		return nil, err
	}

	return answer.Columns, nil
}

// origin is what the history says of the queries.
const origin = "transform"

// madeOf changes when the rows from before are not worth keeping: what is asked is something else, or
// the codes that it reads were made with another key.
func madeOf(ctx context.Context, made *models.Transform, keys []string) (string, error) {
	about := []any{made.SQL, made.Code, made.Question, made.ChangedColumn, made.Key.V, keys}
	if made.Code != nil {
		about = append(about, made.Reads.V)
	}
	if made.DatasetID != nil {
		dataset, err := tenant.Query[models.Dataset](ctx).WhereEq("id", *made.DatasetID).First(ctx)
		if err != nil {
			return "", err
		}
		about = append(about, dataset.DefinitionHash)
	}
	text, err := json.Marshal(about, json.Deterministic(true))
	sum := sha256.Sum256(text)

	return hex.EncodeToString(sum[:]), err
}
