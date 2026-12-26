package models

import (
	"context"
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
	MadeOf      string     `json:"-"`
	Rows        *int64     `json:"-"`
	PublishedAt *time.Time `json:"-"`
	LastRunID   *int64     `json:"-"`
	CreatedBy   *int64     `json:"-"`
	CreatedAt   time.Time  `json:"-"`
	UpdatedAt   time.Time  `json:"-"`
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
	Origins []int64 `json:"origins"`
	MadeOf  string  `json:"madeOf"`
}

// Inspection is what went into a table and what came out of it, in one run. It has no value of any row.
type Inspection struct {
	Read []InspectedTable  `json:"read"`
	Made []InspectedColumn `json:"made"`
}

type InspectedTable struct {
	Name string `json:"name"`
	Rows *int64 `json:"rows"`
}

type InspectedColumn struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Empty int64  `json:"empty"`
}

type TransformRun struct {
	model.Model

	ID             int64                    `json:"-"`
	ULID           string                   `json:"-" db:"ulid"`
	OrganizationID int64                    `json:"-"`
	TransformID    int64                    `json:"-"`
	Kind           string                   `json:"-"`
	RequestedBy    *int64                   `json:"-"` // nil when nobody did
	Status         string                   `json:"-"`
	Found          *db.JSON[TransformFound] `json:"-"`
	RowsRead       int64                    `json:"-"`
	Rows           *int64                   `json:"-"` // that the table had after
	Error          *string                  `json:"-"`
	Said           *string                  `json:"-"` // by the database, for who may read it
	Output         *string                  `json:"-"` // of the code, that may have rows: for who sees the transform, and no log
	Inspection     *db.JSON[Inspection]     `json:"-"`
	StartedAt      *time.Time               `json:"-"`
	FinishedAt     *time.Time               `json:"-"`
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

type TransformFrom struct {
	ULID  string `json:"ulid"`
	Label string `json:"label"`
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
	Reads       []string             `json:"reads"`
	From        []TransformFrom      `json:"from"`
	Rows        *int64               `json:"rows"`
	PublishedAt *string              `json:"publishedAt"`
	LastRun     *TransformRunSummary `json:"lastRun"`
	CreatedAt   *string              `json:"createdAt"`
	UpdatedAt   *string              `json:"updatedAt"`
}

func (t *Transform) Summary(source string, dataset *string, last *TransformRunSummary) (TransformSummary, error) {
	made := TransformSummary{
		ULID: t.ULID, SourceULID: source, Name: t.Name, Label: t.Label, Description: t.Description, SQL: t.SQL, Code: t.Code, DatasetULID: dataset,
		Mode: t.Mode, ChangedColumn: t.ChangedColumn, Overlap: t.Overlap, Key: t.Key.V, Reads: t.Reads.V, Rows: t.Rows,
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
	ULID       string      `json:"ulid"`
	Kind       string      `json:"kind"`
	Status     string      `json:"status"`
	Scheduled  bool        `json:"scheduled"`
	RowsRead   int64       `json:"rowsRead"`
	Rows       *int64      `json:"rows"`
	Error      *string     `json:"error"`
	Said       *string     `json:"driverMessage"`
	Output     *string     `json:"output"`
	Inspection *Inspection `json:"inspection"`
	StartedAt  *string     `json:"startedAt"`
	FinishedAt *string     `json:"finishedAt"`
	CreatedAt  *string     `json:"createdAt"`
}

// Summary has the words of the database only for who may read them.
func (r *TransformRun) Summary(all bool) TransformRunSummary {
	made := TransformRunSummary{
		ULID: r.ULID, Kind: r.Kind, Status: r.Status, Scheduled: r.RequestedBy == nil, RowsRead: r.RowsRead, Rows: r.Rows, Error: r.Error, Output: r.Output,
		StartedAt: api.Time(r.StartedAt), FinishedAt: api.Time(r.FinishedAt), CreatedAt: api.Time(&r.CreatedAt),
	}
	if r.Inspection != nil {
		made.Inspection = &r.Inspection.V
	}
	if all {
		made.Said = r.Said
	}

	return made
}
