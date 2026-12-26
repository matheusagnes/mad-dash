package models

import (
	"context"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/lake"
	"app/engine/transport"
)

// LakeSource is what the copies may take from a database.
type LakeSource struct {
	model.Model

	ID             int64 `json:"-"`
	OrganizationID int64 `json:"-"`
	DataSourceID   int64 `json:"-"`
	RowsPerSecond  int64 `json:"-"` // or zero for no limit
	// Hours is when it may be read, or nil for any.
	Hours *db.JSON[lake.Window] `json:"-"`
	// MaxBytes is what one copy may read where that is charged, or zero for the limit of a query.
	MaxBytes  int64     `json:"-"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

func (s *LakeSource) SetOrganization(id int64) { s.OrganizationID = id }

// How a table is copied.
const (
	LakeWhole   = "whole"   // all of it each time
	LakeChanged = "changed" // only the rows that are newer than the last ones
	LakeKeys    = "keys"    // only of a run: the keys, to find out what was deleted
	LakeAccount = "account" // only of a run: the rows of a connected account
	LakeForget  = "left"    // only of a run: what must not be in the lake any more, nor in its past
	LakePeriod  = "period"  // only of a run: the rows of some days
	LakeBack    = "back"    // only of a run: the table as another run left it, and nothing is read
)

// LakeTable is a table of a customer that is copied to the lake.
type LakeTable struct {
	model.Model

	ID             int64                  `json:"-"`
	ULID           string                 `json:"-" db:"ulid"`
	OrganizationID int64                  `json:"-"`
	DataSourceID   int64                  `json:"-"`
	SourceTable    string                 `json:"-"`
	Name           string                 `json:"-"` // in the lake
	Label          string                 `json:"-"`
	Columns        db.JSON[[]lake.Column] `json:"-"`
	Key            db.JSON[[]string]      `json:"-"`
	Mode           string                 `json:"-"`
	ChangedColumn  *string                `json:"-"`
	Checks         db.JSON[[]lake.Check]  `json:"-"`
	Rhythm         *db.JSON[lake.Rhythm]  `json:"-"` // or nil for only when somebody asks
	NextAt         *time.Time             `json:"-"`
	// Mark is the last change that is in the lake. Without it the next run copies everything.
	Mark          *db.JSON[lake.Mark] `json:"-"`
	KeysCheckedAt *time.Time          `json:"-"`
	Rows          *int64              `json:"-"`
	Bytes         *int64              `json:"-"`
	PublishedAt   *time.Time          `json:"-"`
	// Fields are the columns that people read, which are the ones of the last publication: the
	// choice may have changed since.
	Fields *db.JSON[[]lake.Field] `json:"-"`
	// Changes are what is another in the source since the columns were chosen, until somebody
	// decides about each one.
	Changes *db.JSON[[]LakeChange] `json:"-"`
	// Told are the changes that stopped the copies and that people got an email about.
	Told      *db.JSON[[]string] `json:"-"`
	LastRunID *int64             `json:"-"`
	// PastRunID is the last run whose version was deleted, with all of the ones before.
	PastRunID *int64 `json:"-"`
	// Kept is for a table that somebody took back to a version from before. It stays like that until
	// a person asks for a copy: the schedule would bring the rows of now again.
	Kept *db.JSON[LakeVersion] `json:"-"`
	// ForgetPast is for a column that must not be there any more: the versions from before
	// still have it.
	ForgetPast bool `json:"-"`
	// Generated is for a table that a Transform makes of others. Its data source is the lake, and
	// Origins are the ones that its rows came from, or nil before the first time.
	Generated bool              `json:"-"`
	Origins   *db.JSON[[]int64] `json:"-"`
	// Opened is the decision to show a generated table to who does not see all of its origins.
	Opened *db.JSON[LakeOpening] `json:"-"`
	// CodedWith tells which key made the codes that the table has.
	CodedWith *string   `json:"-"`
	CreatedBy *int64    `json:"-"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

func (t *LakeTable) SetOrganization(id int64) { t.OrganizationID = id }

// From are the data sources that the rows of the table come from.
func (t *LakeTable) From() []int64 {
	switch {
	case !t.Generated:
		return []int64{t.DataSourceID}
	case t.Origins == nil:
		return nil
	}

	return t.Origins.V
}

// Needs tells of a column without which the rows cannot be told apart, or what changed.
func (t *LakeTable) Needs(column string) bool {
	return t.HasKey(column) || t.ChangedColumn != nil && *t.ChangedColumn == column
}

// Changed is empty when there is nothing to decide.
func (t *LakeTable) Changed() []LakeChange {
	if t.Changes == nil {
		return []LakeChange{}
	}

	return t.Changes.V
}

func (t *LakeTable) HasKey(column string) bool { return slices.Contains(t.Key.V, column) }

func (t *LakeTable) Creating(ctx context.Context) error {
	t.ULID = newULID(ctx)

	return nil
}

// What may happen to a column of a source.
const (
	LakeColumnNew  = "new"
	LakeColumnGone = "gone"
	LakeColumnType = "type" // its values do not fit in the lake any more
)

type LakeChange struct {
	Kind string `json:"kind"`
	Name string `json:"name"` // in the lake, unless it is new
	// Native and Type are the ones of now. Type is empty for what cannot be copied.
	Native string `json:"native"`
	Type   string `json:"type"`
	Was    string `json:"was"` // the type in the lake
	// Like is the new column that a gone one may be, with another name.
	Like     string        `json:"like"`
	Personal lake.Personal `json:"personal"`
	// Needed is for a column of the key, or the one that says what changed.
	Needed bool `json:"needed"`
}

// The states of a run. Only LakePublished changes what people read.
const (
	LakeWaiting    = "waiting"
	LakeReading    = "reading"
	LakePublishing = "publishing"
	LakePublished  = "published"
	LakeHeld       = "held" // a check failed, and a person decides
	LakeDiscarded  = "discarded"
	LakeFailed     = "failed"
	LakeCancelled  = "cancelled"
)

// LakeProgress is where a run is. It is saved with each part, so another worker goes on from
// there.
type LakeProgress struct {
	Planned bool          `json:"planned"`
	Print   string        `json:"print"` // of the key that makes the codes
	Columns []lake.Column `json:"columns"`
	Range   lake.Range    `json:"range"`
	Walk    lake.Walk     `json:"walk"`
	Files   []string      `json:"files"`
	Seconds float64       `json:"seconds"` // spent reading
	Ready   bool          `json:"ready"`   // to be published
	// Until is the mark of the table when this is published.
	Until *lake.Mark `json:"until"`
	// Missing is how many keys were not in the lake, when a run of them goes on to bring their
	// rows, and Fetched how many it has asked for.
	Missing int64 `json:"missing"`
	Fetched int   `json:"fetched"`
	// Reading is what the database said when this was planned.
	Reading lake.Reading `json:"reading,omitzero"`
	// Strict is for a key that somebody chose: the copy proves it.
	Strict bool `json:"strict,omitzero"`
	// Kept is the answer that is being read, of a database that keeps it, and Asked how many times
	// one was asked for.
	Kept  *transport.Kept `json:"kept,omitzero"`
	Asked int             `json:"asked,omitzero"`
	// Charged is about how many bytes the database charges for.
	Charged int64 `json:"charged,omitzero"`
}

// LakeVersion is how a delivery left a table.
type LakeVersion struct {
	Run string    `json:"run"` // the name of the delivery
	At  time.Time `json:"at"`
}

// LakeRun is one time that a table was copied, or is being.
type LakeRun struct {
	model.Model

	ID             int64                  `json:"-"`
	ULID           string                 `json:"-" db:"ulid"`
	OrganizationID int64                  `json:"-"`
	LakeTableID    int64                  `json:"-"`
	DataSourceID   int64                  `json:"-"`
	Kind           string                 `json:"-"`
	RequestedBy    *int64                 `json:"-"` // nil for the schedule
	Status         string                 `json:"-"`
	Progress       db.JSON[LakeProgress]  `json:"-"`
	RowsRead       int64                  `json:"-"`
	Receipt        *db.JSON[lake.Receipt] `json:"-"`
	Error          *string                `json:"-"`
	Anyway         bool                   `json:"-"` // somebody saw what the checks found
	Account        *string                `json:"-"` // whose rows these are, or nil for all of them
	Period         *db.JSON[lake.Period]  `json:"-"` // of LakePeriod
	Version        *db.JSON[LakeVersion]  `json:"-"` // of LakeBack
	// Fields are the columns that people read after it.
	Fields     *db.JSON[[]lake.Field] `json:"-"`
	ArrivalID  *int64                 `json:"-"` // that it was asked for by
	ReadyAt    time.Time              `json:"-"` // when it may begin
	StartedAt  *time.Time             `json:"-"`
	FinishedAt *time.Time             `json:"-"`
	// The database does not let two rows have the same value in these, so whatever two servers
	// do at the same time there is one run of a table, one of a source, and so many of the
	// installation.
	OpenTableID     *int64    `json:"-"`
	ReadingSourceID *int64    `json:"-"`
	Slot            *int64    `json:"-"`
	CreatedAt       time.Time `json:"-"`
	UpdatedAt       time.Time `json:"-"`
}

func (r *LakeRun) SetOrganization(id int64) { r.OrganizationID = id }

func (r *LakeRun) Creating(ctx context.Context) error {
	r.ULID = newULID(ctx)

	return nil
}

// LakeArrival is an account whose rows have to come to a table, or to leave it. Each one waits for its
// turn, because a table has one run at a time.
type LakeArrival struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	LakeTableID    int64     `json:"-"`
	Account        string    `json:"-"` // or empty for the whole table
	Gone           bool      `json:"-"` // it stays here until the rows are out
	ReadyAt        time.Time `json:"-"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (a *LakeArrival) SetOrganization(id int64) { a.OrganizationID = id }

// The states of a LakePlan. LakePlanExpired is never stored.
const (
	LakePlanWaiting  = "waiting"
	LakePlanApproved = "approved"
	LakePlanRefused  = "refused"
	LakePlanExpired  = "expired"
)

// LakeOpening is for what a table had when somebody decided it: other rows, or another rule for one of
// the origins, take another decision.
type LakeOpening struct {
	Within  string             `json:"within"` // of the transform
	Origins []LakeOpenedOrigin `json:"origins"`
	By      *int64             `json:"by"`
	At      time.Time          `json:"at"`
}

type LakeOpenedOrigin struct {
	ID    int64 `json:"id"`
	Rules bool  `json:"rules"` // it already had rules for its rows
}

// OpenTo tells whether somebody decided that who does not see all of an origin sees the table.
func (t *LakeTable) OpenTo(origin *DataSource) bool {
	return t.Generated && t.Opened != nil && slices.ContainsFunc(t.Opened.V.Origins, func(one LakeOpenedOrigin) bool {
		return one.ID == origin.ID && (one.Rules || !origin.RowSecurityEnabled)
	})
}

// LakeChoice is everything that a person decides about the copy of a table.
type LakeChoice struct {
	Label         string        `json:"label"`
	Columns       []lake.Column `json:"columns"`
	Key           []string      `json:"key"`
	Mode          string        `json:"mode"`
	ChangedColumn *string       `json:"changedColumn"`
	Checks        []lake.Check  `json:"checks"`
	Rhythm        *lake.Rhythm  `json:"schedule"`
}

// LakePlan is a copy that a program wants to be made or changed, and that waits for a person.
type LakePlan struct {
	model.Model

	ID             int64                `json:"-"`
	ULID           string               `json:"-" db:"ulid"`
	OrganizationID int64                `json:"-"`
	DataSourceID   int64                `json:"-"`
	SourceTable    string               `json:"-"`
	Changes        bool                 `json:"-"` // a table that is there
	LakeTableID    *int64               `json:"-"` // the one that it changes, or the one that was made of it
	Choice         db.JSON[LakeChoice]  `json:"-"`
	Before         *db.JSON[LakeChoice] `json:"-"`
	Rows           *int64               `json:"-"` // of the source, by estimate
	Seal           string               `json:"-"` // of all that is above
	Status         string               `json:"-"`
	ProposedBy     *int64               `json:"-"`
	DecidedBy      *int64               `json:"-"`
	DecidedAt      *time.Time           `json:"-"`
	ExpiresAt      time.Time            `json:"-"`
	CreatedAt      time.Time            `json:"-"`
	UpdatedAt      time.Time            `json:"-"`
}

func (p *LakePlan) SetOrganization(id int64) { p.OrganizationID = id }

func (p *LakePlan) Creating(ctx context.Context) error {
	p.ULID = newULID(ctx)

	return nil
}

func (p *LakePlan) State(now time.Time) string {
	if p.Status == LakePlanWaiting && !now.Before(p.ExpiresAt) {
		return LakePlanExpired
	}

	return p.Status
}

type LakePlanSummary struct {
	ULID        string      `json:"ulid"`
	Status      string      `json:"status"`
	SourceULID  string      `json:"dataSourceUlid"`
	SourceName  string      `json:"dataSourceName"`
	SourceTable string      `json:"sourceTable"`
	Changes     bool        `json:"changes"`
	TableULID   *string     `json:"tableUlid"`
	Choice      LakeChoice  `json:"choice"`
	Before      *LakeChoice `json:"before"`
	Rows        *int64      `json:"rows"`
	Seal        string      `json:"seal"`
	ProposedBy  *string     `json:"proposedBy"`
	DecidedBy   *string     `json:"decidedBy"`
	DecidedAt   *string     `json:"decidedAt"`
	ExpiresAt   *string     `json:"expiresAt"`
	CreatedAt   *string     `json:"createdAt"`
}

func (p *LakePlan) Summary(source *DataSource, table, proposed, decided *string, now time.Time) LakePlanSummary {
	made := LakePlanSummary{
		ULID: p.ULID, Status: p.State(now), SourceULID: source.ULID, SourceName: source.Name, SourceTable: p.SourceTable, Changes: p.Changes,
		TableULID: table, Choice: p.Choice.V, Rows: p.Rows, Seal: p.Seal, ProposedBy: proposed, DecidedBy: decided,
		DecidedAt: api.Time(p.DecidedAt), ExpiresAt: api.Time(&p.ExpiresAt), CreatedAt: api.Time(&p.CreatedAt),
	}
	if p.Before != nil {
		made.Before = &p.Before.V
	}

	return made
}

// The states of a LakeErasure.
const (
	LakeErasing   = "erasing"
	LakeErased    = "done"
	LakeNotErased = "failed"
)

// LakeSign is a column that says who a person is. The person is only there as codes, which cannot
// be read back without the key of the installation.
type LakeSign struct {
	SourceULID  string   `json:"source"`
	SourceTable string   `json:"sourceTable"`
	Table       string   `json:"table"` // as people call it
	Column      string   `json:"column"`
	Codes       []string `json:"codes"`
	Rows        int64    `json:"rows"` // that were erased
}

// LakeErasure is a person who was taken out of the lake. It stays for good: the database that the
// tables come from may still have them, and so may a backup.
type LakeErasure struct {
	model.Model

	ID             int64               `json:"-"`
	ULID           string              `json:"-" db:"ulid"`
	OrganizationID int64               `json:"-"`
	RequestedBy    *int64              `json:"-"`
	Status         string              `json:"-"`
	Signs          db.JSON[[]LakeSign] `json:"-"`
	// Prints tell which keys made the codes. Without any of them nobody can be recognized.
	Prints db.JSON[[]string] `json:"-"`
	// Sealed is who it is, and it is only there until they are erased.
	Sealed     *string    `json:"-"`
	Error      *string    `json:"-"`
	FinishedAt *time.Time `json:"-"`
	CreatedAt  time.Time  `json:"-"`
	UpdatedAt  time.Time  `json:"-"`
}

func (e *LakeErasure) SetOrganization(id int64) { e.OrganizationID = id }

func (e *LakeErasure) Creating(ctx context.Context) error {
	if e.ULID == "" {
		e.ULID = newULID(ctx)
	}

	return nil
}

type LakeErasureSummary struct {
	ULID       string            `json:"ulid"`
	Status     string            `json:"status"`
	Error      *string           `json:"error"`
	By         *string           `json:"by"`
	Columns    []LakeErasedPlace `json:"columns"`
	CreatedAt  *string           `json:"createdAt"`
	FinishedAt *string           `json:"finishedAt"`
}

type LakeErasedPlace struct {
	Table  string `json:"table"`
	Column string `json:"column"`
	Rows   int64  `json:"rows"`
}

func (e *LakeErasure) Summary(by *string) LakeErasureSummary {
	made := LakeErasureSummary{
		ULID: e.ULID, Status: e.Status, Error: e.Error, By: by, Columns: make([]LakeErasedPlace, len(e.Signs.V)),
		CreatedAt: api.Time(&e.CreatedAt), FinishedAt: api.Time(e.FinishedAt),
	}
	for i, sign := range e.Signs.V {
		made.Columns[i] = LakeErasedPlace{Table: sign.Table, Column: sign.Column, Rows: sign.Rows}
	}

	return made
}

type LakeTableSummary struct {
	ULID          string          `json:"ulid"`
	SourceULID    string          `json:"dataSourceUlid"`
	SourceTable   string          `json:"sourceTable"`
	Name          string          `json:"name"`
	Label         string          `json:"label"`
	Columns       []lake.Column   `json:"columns"`
	Key           []string        `json:"key"`
	Mode          string          `json:"mode"`
	ChangedColumn *string         `json:"changedColumn"`
	Checks        []lake.Check    `json:"checks"`
	Schedule      *lake.Rhythm    `json:"schedule"`
	NextAt        *string         `json:"nextAt"`
	Rows          *int64          `json:"rows"`
	Bytes         *int64          `json:"bytes"`
	PublishedAt   *string         `json:"publishedAt"`
	LastRun       *LakeRunSummary `json:"lastRun"`
	State         LakeState       `json:"state"`
	Changes       []LakeChange    `json:"changes"`
	KeptFrom      *string         `json:"keptFrom"` // of the version that somebody went back to
	CreatedAt     *string         `json:"createdAt"`
	UpdatedAt     *string         `json:"updatedAt"`
}

// LakeState is how the copy of a table is, for people.
type LakeState string

const (
	LakeOK      LakeState = "ok"
	LakeEmpty   LakeState = "empty"   // nothing was published yet
	LakeRunning LakeState = "running" // or about to
	LakeWaits   LakeState = "held"    // for a person to decide
	LakeBroken  LakeState = "failed"  // the last time, and what was there stays
	LakeLate    LakeState = "late"
	LakeKept    LakeState = "kept" // at a version from before, until a person asks for a copy
)

// lateAfter is how long the time of a copy may have passed before somebody should look.
const lateAfter = 30 * time.Minute

func (t *LakeTable) State(last *LakeRun, now time.Time) LakeState {
	if last != nil {
		switch last.Status {
		case LakeWaiting, LakeReading, LakePublishing:
			return LakeRunning
		case LakeHeld:
			return LakeWaits
		case LakeFailed:
			return LakeBroken
		}
	}
	switch {
	case t.Kept != nil:
		return LakeKept
	case t.NextAt != nil && now.Sub(*t.NextAt) > lateAfter:
		return LakeLate
	case t.PublishedAt == nil:
		return LakeEmpty
	}

	return LakeOK
}

func (t *LakeTable) Summary(source string, last *LakeRun, now time.Time) LakeTableSummary {
	made := LakeTableSummary{
		ULID: t.ULID, SourceULID: source, SourceTable: t.SourceTable, Name: t.Name, Label: t.Label, Columns: t.Columns.V, Key: t.Key.V,
		Mode: t.Mode, ChangedColumn: t.ChangedColumn, Checks: t.Checks.V, NextAt: api.Time(t.NextAt), Rows: t.Rows, Bytes: t.Bytes,
		State: t.State(last, now), Changes: t.Changed(), PublishedAt: api.Time(t.PublishedAt), CreatedAt: api.Time(&t.CreatedAt), UpdatedAt: api.Time(&t.UpdatedAt),
	}
	if t.Rhythm != nil {
		made.Schedule = &t.Rhythm.V
	}
	if t.Kept != nil {
		made.KeptFrom = api.Time(&t.Kept.V.At)
	}
	if last != nil {
		made.LastRun = new(last.Summary())
	}

	return made
}

type LakeRunSummary struct {
	ULID       string        `json:"ulid"`
	Kind       string        `json:"kind"`
	Status     string        `json:"status"`
	Scheduled  bool          `json:"scheduled"`
	RowsRead   int64         `json:"rowsRead"`
	Charged    int64         `json:"charged"` // bytes, about, where the database charges for them
	Receipt    *lake.Receipt `json:"receipt"`
	Error      *string       `json:"error"`
	ReadyAt    *string       `json:"readyAt"`
	StartedAt  *string       `json:"startedAt"`
	FinishedAt *string       `json:"finishedAt"`
	CreatedAt  *string       `json:"createdAt"`
	// Back tells whether the table can go back to how this run left it.
	Back bool `json:"back"`
	// Period is for LakePeriod, and From for LakeBack: when the version was made.
	Period *lake.Period `json:"period"`
	From   *string      `json:"from"`
}

func (r *LakeRun) Summary() LakeRunSummary {
	made := LakeRunSummary{
		ULID: r.ULID, Kind: r.Kind, Status: r.Status, Scheduled: r.RequestedBy == nil, RowsRead: r.RowsRead, Charged: r.Progress.V.Charged, Error: r.Error,
		ReadyAt: api.Time(&r.ReadyAt), StartedAt: api.Time(r.StartedAt), FinishedAt: api.Time(r.FinishedAt), CreatedAt: api.Time(&r.CreatedAt),
	}
	if r.Receipt != nil {
		made.Receipt = &r.Receipt.V
	}
	if r.Period != nil {
		made.Period = &r.Period.V
	}
	if r.Version != nil {
		made.From = api.Time(&r.Version.V.At)
	}

	return made
}
