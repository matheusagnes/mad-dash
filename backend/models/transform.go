package models

import (
	"context"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/lake"
	"app/engine/ordered"
)

// How the table of a transform is made.
const (
	TransformWhole   = "whole"   // again each time
	TransformChanged = "changed" // only the rows that changed since the last time
)

// Transform is a table that is made of a query, or by code, over the same data source that it goes to.
type Transform struct {
	model.Model

	ID             int64   `json:"-"`
	ULID           string  `json:"-" db:"ulid"`
	OrganizationID int64   `json:"-"`
	DataSourceID   int64   `json:"-"`
	Name           string  `json:"-"` // of the table
	Label          string  `json:"-"`
	Description    *string `json:"-"`
	// SQL is what somebody wrote, or nil for a question over a model.
	SQL *string `json:"-" db:"sql"`
	// Code is the Python that makes the table of the ones in Reads, or nil. A person wrote it.
	Code      *string `json:"-"`
	DatasetID *int64  `json:"-"`
	Question  *string `json:"-"` // the spec of a table of the studio
	Mode      string  `json:"-"`
	// ChangedColumn tells which rows are new, among the ones that the query answers with.
	ChangedColumn *string `json:"-"`
	// Overlap is how much is read again before the last change: hours, or a number when the
	// column is one.
	Overlap int64             `json:"-"`
	Key     db.JSON[[]string] `json:"-"`
	// Reads are the tables of the same place that the query reads, for the order of the runs.
	Reads       db.JSON[[]string] `json:"-"`
	LakeTableID *int64            `json:"-"`
	// Mark is the last change that is in the table. Without it the next run makes all of it.
	Mark *db.JSON[lake.Mark] `json:"-"`
	// MadeOf changes with what was asked when the rows of the table were made.
	MadeOf string `json:"-"`
	// Within is MadeOf with the columns, and with the Within of every generated table that was read.
	Within string            `json:"-"`
	Tags   db.JSON[[]string] `json:"-"`
	// Checks have to be true of the table with the new rows, or people go on reading the ones from before.
	Checks db.JSON[[]lake.Check] `json:"-"`
	// ConvertsID is the model that this table was written from, until it reads the table, and
	// ConvertsHash its definition then.
	ConvertsID   *int64     `json:"-"`
	ConvertsHash *string    `json:"-"`
	Rows         *int64     `json:"-"`
	PublishedAt  *time.Time `json:"-"`
	LastRunID    *int64     `json:"-"`
	CreatedBy    *int64     `json:"-"`
	CreatedAt    time.Time  `json:"-"`
	UpdatedAt    time.Time  `json:"-"`
}

func (t *Transform) SetOrganization(id int64) { t.OrganizationID = id }

func (t *Transform) Creating(ctx context.Context) error {
	t.ULID = newULID(ctx)

	return nil
}

// The states of a TransformRun. Only TransformPublished changes what people read.
const (
	TransformWaiting    = "waiting"
	TransformReading    = "reading"
	TransformPublishing = "publishing"
	TransformPublished  = "published"
	TransformFailed     = "failed"
	TransformCancelled  = "cancelled"
)

// TransformFound is what the query answered, on its way to the table.
type TransformFound struct {
	Columns []lake.Field `json:"columns"`
	Files   []string     `json:"files"`
	// Until is the mark of the table when this is published, and nil when nothing had one.
	Until *lake.Mark `json:"until"`
	// Origins are the data sources that the rows come from.
	Origins []int64  `json:"origins"`
	Reads   []string `json:"reads"`
	MadeOf  string   `json:"madeOf"`
	Within  string   `json:"within"`
}

type TransformRun struct {
	model.Model

	ID             int64  `json:"-"`
	ULID           string `json:"-" db:"ulid"`
	OrganizationID int64  `json:"-"`
	TransformID    int64  `json:"-"`
	Kind           string `json:"-"`
	RequestedBy    *int64 `json:"-"` // nil when nobody did
	// Round is shared by the runs that were asked for together, by a schedule.
	Round    *string                  `json:"-"`
	Status   string                   `json:"-"`
	Found    *db.JSON[TransformFound] `json:"-"`
	RowsRead int64                    `json:"-"`
	Rows     *int64                   `json:"-"` // that the table had after
	// Anyway publishes the rows whatever the checks find: somebody saw it.
	Anyway     bool                       `json:"-"`
	Checked    *db.JSON[[]TransformCheck] `json:"-"`
	Error      *string                    `json:"-"`
	Said       *string                    `json:"-"` // by the database, for who may read it
	Output     *string                    `json:"-"` // of the code, that may have rows: for who sees the transform, and no log
	StartedAt  *time.Time                 `json:"-"`
	FinishedAt *time.Time                 `json:"-"`
	// The database does not let two rows have the same value in these: there is one run of a
	// transform that is not over, and one of an organization that is being done.
	OpenTransformID     *int64    `json:"-"`
	WorkingOrganization *int64    `json:"-"`
	CreatedAt           time.Time `json:"-"`
	UpdatedAt           time.Time `json:"-"`
}

func (r *TransformRun) SetOrganization(id int64) { r.OrganizationID = id }

func (r *TransformRun) Creating(ctx context.Context) error {
	r.ULID = newULID(ctx)

	return nil
}

// TransformSchedule makes, together and in order, the tables that have one of its labels. Without
// labels it is all of them.
type TransformSchedule struct {
	model.Model

	ID             int64                 `json:"-"`
	ULID           string                `json:"-" db:"ulid"`
	OrganizationID int64                 `json:"-"`
	Name           string                `json:"-"`
	Tags           db.JSON[[]string]     `json:"-"`
	Rhythm         *db.JSON[lake.Rhythm] `json:"-"` // or nil for only when somebody asks
	NextAt         *time.Time            `json:"-"`
	Round          *string               `json:"-"` // the last one
	RoundAt        *time.Time            `json:"-"`
	CreatedBy      *int64                `json:"-"`
	CreatedAt      time.Time             `json:"-"`
	UpdatedAt      time.Time             `json:"-"`
}

func (s *TransformSchedule) SetOrganization(id int64) { s.OrganizationID = id }

func (s *TransformSchedule) Creating(ctx context.Context) error {
	s.ULID = newULID(ctx)

	return nil
}

// Takes tells whether a transform is made by the schedule.
func (s *TransformSchedule) Takes(made *Transform) bool {
	return len(s.Tags.V) == 0 || slices.ContainsFunc(made.Tags.V, func(tag string) bool { return slices.Contains(s.Tags.V, tag) })
}

// TransformRound is how the last time of a schedule went, in tables.
type TransformRound struct {
	At     *string `json:"at"`
	Made   int     `json:"made"`
	Failed int     `json:"failed"`
	Open   int     `json:"open"`
}

type TransformScheduleSummary struct {
	ULID   string          `json:"ulid"`
	Name   string          `json:"name"`
	Tags   []string        `json:"tags"`
	Rhythm *lake.Rhythm    `json:"schedule"`
	NextAt *string         `json:"nextAt"`
	Tables []TransformFrom `json:"tables"`
	Last   *TransformRound `json:"last"`
}

// TransformCheck is a check, and what it found that time.
type TransformCheck struct {
	lake.Check

	OK    bool  `json:"ok"`
	Found int64 `json:"found"`
}

type TransformFrom struct {
	ULID  string `json:"ulid"`
	Label string `json:"label"`
}

type TransformOpening struct {
	By *string `json:"by"`
	At *string `json:"at"`
	// Whole is false when something changed since, and some people are kept out again.
	Whole bool `json:"whole"`
}

type TransformSummary struct {
	ULID          string   `json:"ulid"`
	SourceULID    string   `json:"dataSourceUlid"`
	Name          string   `json:"name"`
	Label         string   `json:"label"`
	Description   *string  `json:"description"`
	SQL           *string  `json:"sql"`
	Code          *string  `json:"code"`
	DatasetULID   *string  `json:"datasetUlid"`
	Question      any      `json:"question"`
	Mode          string   `json:"mode"`
	ChangedColumn *string  `json:"changedColumn"`
	Overlap       int64    `json:"overlap"`
	Key           []string `json:"key"`
	// Reads are the tables that the query reads, and From the transforms that make some of them.
	Reads  []string        `json:"reads"`
	From   []TransformFrom `json:"from"`
	Tags   []string        `json:"tags"`
	Checks []lake.Check    `json:"checks"`
	// Opening is the decision to show the table to more people than the ones who see its origins.
	Opening *TransformOpening `json:"opening"`
	// Ruled is for one with rows of a data source that has rules for them. They are not followed here, so
	// it is only for administrators until one of them opens it.
	Ruled bool `json:"ruled"`
	// Converts is the model that can read this table in place of what it reads now.
	Converts    *TransformFrom       `json:"converts"`
	Rows        *int64               `json:"rows"`
	PublishedAt *string              `json:"publishedAt"`
	LastRun     *TransformRunSummary `json:"lastRun"`
	CreatedAt   *string              `json:"createdAt"`
	UpdatedAt   *string              `json:"updatedAt"`
}

func (t *Transform) Summary(source string, dataset *string, last *TransformRunSummary) (TransformSummary, error) {
	made := TransformSummary{
		ULID: t.ULID, SourceULID: source, Name: t.Name, Label: t.Label, Description: t.Description, SQL: t.SQL, Code: t.Code, DatasetULID: dataset,
		Mode: t.Mode, ChangedColumn: t.ChangedColumn, Overlap: t.Overlap, Key: t.Key.V, Reads: t.Reads.V, Tags: t.Tags.V, Checks: t.Checks.V, Rows: t.Rows,
		PublishedAt: api.Time(t.PublishedAt), LastRun: last, CreatedAt: api.Time(&t.CreatedAt), UpdatedAt: api.Time(&t.UpdatedAt),
	}
	if t.Question == nil {
		return made, nil
	}
	var err error
	made.Question, err = ordered.Decode([]byte(*t.Question))

	return made, err
}

type TransformRunSummary struct {
	ULID       string           `json:"ulid"`
	Kind       string           `json:"kind"`
	Status     string           `json:"status"`
	Scheduled  bool             `json:"scheduled"`
	RowsRead   int64            `json:"rowsRead"`
	Rows       *int64           `json:"rows"`
	Checks     []TransformCheck `json:"checks"`
	Error      *string          `json:"error"`
	Said       *string          `json:"driverMessage"`
	Output     *string          `json:"output"`
	StartedAt  *string          `json:"startedAt"`
	FinishedAt *string          `json:"finishedAt"`
	CreatedAt  *string          `json:"createdAt"`
}

// Summary has the words of the database only for who may read them.
func (r *TransformRun) Summary(all bool) TransformRunSummary {
	made := TransformRunSummary{
		ULID: r.ULID, Kind: r.Kind, Status: r.Status, Scheduled: r.RequestedBy == nil, RowsRead: r.RowsRead, Rows: r.Rows, Error: r.Error, Output: r.Output,
		StartedAt: api.Time(r.StartedAt), FinishedAt: api.Time(r.FinishedAt), CreatedAt: api.Time(&r.CreatedAt), Checks: []TransformCheck{},
	}
	if r.Checked != nil {
		made.Checks = r.Checked.V
	}
	if all {
		made.Said = r.Said
	}

	return made
}
