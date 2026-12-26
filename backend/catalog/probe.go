package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

	"go.laravel.com/cache"

	"app/api"
	refusal "app/engine/failure"
	"app/engine/model"
	"app/engine/sqlgen"
	"app/models"
	"app/rowaccess"
	"app/sources"
)

// Limits is how much looking at a table may cost its database.
type Limits struct {
	Rows           int           // of a preview
	SampleRows     int           // that a profile is made of
	Columns        int           // in a profile
	WidestTable    int           // in columns, to have a profile
	Slow           time.Duration // for a profile
	ProfileAge     time.Duration // for how long a profile is given again
	RetryAfter     time.Duration // of a profile that failed
	ForeignValues  int           // to find labels for, in each table
	ForeignTargets int           // tables to find labels in
}

// Prober looks at the rows of one table of a customer, as the member may read them.
type Prober struct {
	Databases *sources.Databases
	Source    *models.DataSource
	Table     *models.BrowseTable
	Metadata  *Metadata
	Limits    Limits
}

// Column is one of a result. Shown is nil when nobody said anything about the tables.
type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
	*Shown
}

// Shown is what an administrator said of a column.
type Shown struct {
	Label         string               `json:"label"`
	Description   *string              `json:"description"`
	SemanticType  *string              `json:"semanticType,omitzero"`
	FormatOptions *model.FormatOptions `json:"formatOptions,omitzero"`
	FK            *Reference           `json:"fk,omitzero"`
}

type Reference struct {
	Table       string `json:"table"`
	KeyColumn   string `json:"-"`
	LabelColumn string `json:"labelColumn"`
}

func (m *Metadata) Empty() bool { return len(m.Tables) == 0 && len(m.Columns) == 0 }

func (m *Metadata) shown(table, column string) *Shown {
	if m.Empty() {
		return nil
	}
	said := m.Column(table, column)

	return &Shown{said.Label(), said.Description, said.SemanticType, said.Options(), m.reference(said)}
}

// reference is where the label of a value is, or nil when nobody said which column has it.
func (m *Metadata) reference(column *models.ColumnMetadata) *Reference {
	key := column.ForeignKey()
	if key == nil || key.KeyColumn == nil {
		return nil
	}
	label := key.LabelColumn
	if label == nil {
		label = m.Table(key.Table).LabelColumn
	}
	if label == nil {
		return nil
	}

	return &Reference{key.Table, *key.KeyColumn, *label}
}

type Preview struct {
	Columns   []Column
	Rows      [][]any
	Truncated bool
	Capped    bool
	Took      time.Duration
	Hidden    int // columns
	Labeled   int // columns that show labels for keys
}

func (p *Prober) Preview(ctx context.Context) (*Preview, error) {
	known, err := p.Table.Columns()
	if err != nil {
		return nil, err
	}
	columns := make([]string, len(known))
	for i := range known {
		columns[i] = known[i].Name
	}
	answer, err := p.Databases.Read(ctx, p.Source, sources.Origin{Name: "preview"}, sources.Keep{}, p.readable(func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
		return sqlgen.Preview(rows, p.Table.TableTitle, p.Source.Engine, columns, p.Limits.Rows)
	}))
	if err != nil {
		return nil, err
	}

	preview := &Preview{Columns: []Column{}, Rows: make([][]any, len(answer.Rows)), Truncated: answer.Truncated, Capped: answer.Capped, Took: answer.Took}
	var kept []int
	for i, column := range answer.Columns {
		if p.Metadata.Column(p.Table.TableTitle, column.Name).Hidden {
			preview.Hidden++
			continue
		}
		kept = append(kept, i)
		preview.Columns = append(preview.Columns, Column{column.Name, string(column.Type), p.Metadata.shown(p.Table.TableTitle, column.Name)})
	}
	for i, row := range answer.Rows {
		preview.Rows[i] = make([]any, len(kept))
		for j, from := range kept {
			preview.Rows[i][j] = row[from]
		}
	}
	p.label(ctx, preview)

	return preview, nil
}

// readable refuses a table that no query can name, once it is known that the member may
// read the source.
func (p *Prober) readable(write func(*sqlgen.RowScope) (*sqlgen.Query, error)) func(*sqlgen.RowScope) (*sqlgen.Query, error) {
	return func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
		if !IsTableName(p.Table.TableTitle) {
			return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This table name cannot be queried by the data browser.",
				refusal.Details("reason", "table_not_supported", "table", p.Table.TableTitle))
		}

		return write(rows)
	}
}

// label writes the label of the row that a key points to in place of the key, with one
// query for each table. A key without one stays: the row may be gone, or be one that the
// member may not read.
func (p *Prober) label(ctx context.Context, preview *Preview) {
	columns := map[Reference][]int{}
	var targets []Reference
	for i, column := range preview.Columns {
		if column.Shown == nil || column.FK == nil {
			continue
		}
		if columns[*column.FK] == nil {
			targets = append(targets, *column.FK)
		}
		columns[*column.FK] = append(columns[*column.FK], i)
	}
	for _, target := range targets[:min(len(targets), p.Limits.ForeignTargets)] {
		var keys []any
		known := map[string]bool{}
		for _, row := range preview.Rows {
			for _, i := range columns[target] {
				if name, ok := written(row[i]); ok && !known[name] && len(keys) < p.Limits.ForeignValues {
					known[name], keys = true, append(keys, row[i])
				}
			}
		}
		if len(keys) == 0 {
			continue
		}
		labels, err := p.labels(ctx, target, keys)
		if err != nil {
			slog.DebugContext(ctx, "Keys are shown without labels.", "table", target.Table, "error", err)
		}
		if len(labels) == 0 {
			continue
		}
		preview.Labeled += len(columns[target])
		for _, row := range preview.Rows {
			for _, i := range columns[target] {
				if name, ok := written(row[i]); ok && labels[name] != "" {
					row[i] = labels[name]
				}
			}
		}
	}
}

func (p *Prober) labels(ctx context.Context, of Reference, keys []any) (map[string]string, error) {
	answer, err := p.Databases.Read(ctx, p.Source, sources.Origin{Name: "fk_remap"}, sources.Keep{}, func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
		return sqlgen.Labels(rows, of.Table, p.Source.Engine, of.KeyColumn, of.LabelColumn, keys)
	})
	if err != nil {
		return nil, err
	}
	labels := map[string]string{}
	for _, row := range answer.Rows {
		key, isKey := written(row[0])
		if label, ok := written(row[1]); ok && isKey {
			labels[key] = label
		}
	}

	return labels, nil
}

// written is a key or a label as text. There is none for an empty cell or a list.
func written(cell any) (string, bool) {
	switch cell.(type) {
	case string, int64, float64:
		return fmt.Sprint(cell), true
	}

	return "", false
}

const (
	Profiled    = "ok"
	Unavailable = "unavailable"
	TooWide     = "skipped_wide"
)

// Profile is what the columns of a table hold, counted over some of its rows. It is a
// help: when it cannot be made, the table is shown without it.
type Profile struct {
	Status  string
	Reason  string // it is unavailable
	Columns []ProfiledColumn
	Took    time.Duration
	Cached  bool
}

type ProfiledColumn struct {
	Column
	NativeType    string   `json:"nativeType"`
	SampledRows   int64    `json:"sampledRows"`
	NonNull       *int64   `json:"nonNull"`
	NullPercent   *float64 `json:"nullPercent"`
	DistinctCount *int64   `json:"distinctCount"`
	Min           any      `json:"min"`
	Max           any      `json:"max"`
}

// The reasons not to ask the database.
var (
	errFailedBefore = errors.New("catalog: the profile failed not long ago")
	errTooWide      = errors.New("catalog: the table has too many columns for a profile")
	errNoColumns    = errors.New("catalog: the table has no column to profile")
)

// Profile is remembered with the query that made it, which has the rows that the member
// may read: nobody sees the numbers of somebody else. Again makes a new one.
func (p *Prober) Profile(ctx context.Context, again bool) (*Profile, error) {
	columns, err := p.profiled()
	if err != nil {
		return nil, err
	}
	question := make([]sqlgen.ProfileColumn, len(columns))
	for i, column := range columns {
		question[i] = sqlgen.ProfileColumn{Name: column.Name, Type: column.Meaning().Type()}
	}
	failure := "" // where a failure is remembered, once it is known that they may read the table
	answer, err := p.Databases.Read(ctx, p.Source, sources.Origin{Name: "preview"}, sources.Keep{For: p.Limits.ProfileAge, Fresh: again}, p.readable(func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
		query, err := sqlgen.Profile(rows, p.Table.TableTitle, p.Source.Engine, question, p.Limits.SampleRows)
		if err != nil {
			return nil, err
		}
		if failure, err = p.failureKey(query); err != nil {
			return nil, err
		}
		if p.Table.ColumnsCount > p.Limits.WidestTable {
			return nil, errTooWide
		}
		if len(columns) == 0 {
			return nil, errNoColumns
		}
		if failed, err := cache.Has(ctx, failure); err == nil && failed && !again {
			return nil, errFailedBefore
		}

		return query, nil
	}))
	switch {
	case err == nil:
		if again {
			err = cache.Forget(ctx, failure)
		}
		profile := &Profile{Status: Profiled, Columns: p.read(answer.Rows, columns), Took: answer.Took, Cached: answer.Cached}

		return profile, err
	case failure == "" || ctx.Err() != nil:
		return nil, err
	case errors.Is(err, errTooWide):
		return &Profile{Status: TooWide}, nil
	case errors.Is(err, errNoColumns):
		return &Profile{Status: Unavailable, Reason: "no_profilable_columns"}, nil
	case !errors.Is(err, errFailedBefore):
		if err := cache.Put(ctx, failure, true, p.Limits.RetryAfter); err != nil {
			slog.WarnContext(ctx, "A profile that fails will be tried again.", "error", err)
		}
	}

	return &Profile{Status: Unavailable, Reason: "probe_failed"}, nil
}

func (p *Prober) failureKey(query *sqlgen.Query) (string, error) {
	connection, err := rowaccess.Fingerprint(p.Source)
	if err != nil {
		return "", err
	}
	written, err := json.Marshal([]any{p.Source.ID, connection, query.SQL, query.Args})
	sum := sha256.Sum256(written)

	return "profiles:failed:" + hex.EncodeToString(sum[:]), err
}

// profiled chooses the columns that say most: dates, then numbers, then short texts.
func (p *Prober) profiled() ([]models.TableColumn, error) {
	columns, err := p.Table.Columns()
	if err != nil {
		return nil, err
	}
	columns = slices.DeleteFunc(columns, func(c models.TableColumn) bool {
		return !model.IsIdentifier(c.Name) || p.Metadata.Column(p.Table.TableTitle, c.Name).Hidden ||
			c.Meaning().Type() == model.String && c.Meaning().IsProse()
	})
	rank := map[model.FieldType]int{model.Date: 0, model.Datetime: 0, model.Number: 1, model.Boolean: 2, model.String: 3}
	slices.SortStableFunc(columns, func(a, b models.TableColumn) int {
		return rank[a.Meaning().Type()] - rank[b.Meaning().Type()]
	})

	return columns[:min(len(columns), p.Limits.Columns)], nil
}

// read takes the cells in the order that sqlgen.Profile writes them.
func (p *Prober) read(rows [][]any, columns []models.TableColumn) []ProfiledColumn {
	var cells []any
	if len(rows) > 0 {
		cells = rows[0]
	}
	next := func() any {
		if len(cells) == 0 {
			return nil
		}
		cell := cells[0]
		cells = cells[1:]

		return cell
	}

	profiled := make([]ProfiledColumn, len(columns))
	sampled := int64(0)
	if count := whole(next()); count != nil {
		sampled = *count
	}
	for i, column := range columns {
		kind := column.Meaning().Type()
		c := ProfiledColumn{
			Column:     Column{column.Name, string(kind), p.Metadata.shown(p.Table.TableTitle, column.Name)},
			NativeType: column.Type, SampledRows: sampled, NonNull: whole(next()), DistinctCount: whole(next()),
		}
		if kind == model.Number || kind == model.Date || kind == model.Datetime {
			c.Min, c.Max = next(), next()
		}
		if sampled > 0 && c.NonNull != nil {
			c.NullPercent = new(math.Round(float64(sampled-*c.NonNull)/float64(sampled)*1000) / 10)
		}
		profiled[i] = c
	}

	return profiled
}

// whole reads a count, which some databases write as a decimal.
func whole(cell any) *int64 {
	switch n := cell.(type) {
	case int64:
		return &n
	case float64:
		return new(int64(n))
	case string:
		if n, err := strconv.ParseInt(n, 10, 64); err == nil {
			return &n
		}
	}

	return nil
}
