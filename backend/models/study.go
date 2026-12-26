package models

import (
	"context"
	"encoding/json/jsontext"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// The kinds of a Study.
const (
	Research     = "research"     // answers a question with charts
	Presentation = "presentation" // tells what a dashboard shows
)

// The states of a Study.
const (
	StudyPlanning = "planning"
	StudyPlanned  = "planned" // waits for the person to agree with the plan
	StudyRunning  = "running"
	StudyReady    = "ready"
	StudyFailed   = "failed"
)

// Study is work that a language model does for one person in the queue: charts with a text about
// each one. Package studies does it.
type Study struct {
	model.Model

	ID             int64   `json:"-"`
	ULID           string  `json:"-" db:"ulid"`
	OrganizationID int64   `json:"-"`
	UserID         int64   `json:"-"`
	Kind           string  `json:"-"`
	Question       string  `json:"-"`
	Title          string  `json:"-"`
	Locale         string  `json:"-"`
	DashboardULID  *string `json:"-" db:"dashboard_ulid"` // of a presentation
	Filters        string  `json:"-"`                     // JSON, of the dashboard as the person had it
	Status         string  `json:"-"`
	// Cut is the limit that ended it before its end, or "stopped", and Error why there is nothing.
	Cut     *string                   `json:"-"`
	Error   *string                   `json:"-"`
	Plan    db.JSON[[]string]         `json:"-"`
	Pages   db.JSON[[]StudyPage]      `json:"-"`
	Summary db.JSON[[]StudyParagraph] `json:"-"`
	Queries int                       `json:"-"`
	Calls   int                       `json:"-"` // questions to the model, as the limits count them
	Tokens  int64                     `json:"-"`
	// StoppedAt is when the person asked for the end.
	StoppedAt *time.Time `json:"-"`
	CreatedAt time.Time  `json:"-"`
	UpdatedAt time.Time  `json:"-"`
}

func (s *Study) SetOrganization(id int64) { s.OrganizationID = id }

func (s *Study) Creating(ctx context.Context) error {
	s.ULID = newULID(ctx)

	return nil
}

// StudyPage is a chart and what it says. The numbers in the text are of the same answer as the
// chart.
type StudyPage struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	// Score is how much it answers the question, up to 10, and Why the reason. Only of a research.
	Score  int            `json:"score,omitzero"`
	Why    string         `json:"why,omitzero"`
	Block  jsontext.Value `json:"block"`
	Source StudySource    `json:"source"`
	// GeneratedAt is when the database answered.
	GeneratedAt *string `json:"generatedAt"`
	Rows        int     `json:"rows"`
	// Incomplete is for rows that were left out.
	Incomplete bool `json:"incomplete,omitzero"`
	// Scope is what the person could read then.
	Scope string `json:"scope"`
}

// StudySource is what a chart was made of: a model with a spec, or a widget.
type StudySource struct {
	Dataset   string         `json:"dataset,omitzero"`
	Widget    string         `json:"widget,omitzero"`
	Dashboard string         `json:"dashboard,omitzero"` // where the widget is
	Kind      string         `json:"kind,omitzero"`
	Spec      jsontext.Value `json:"spec,omitzero"`
	Name      string         `json:"name"`
	Verified  bool           `json:"verified,omitzero"`
}

// StudyParagraph is a part of the text about all of the charts, and which of them it is about,
// from 1.
type StudyParagraph struct {
	Text  string `json:"text"`
	Pages []int  `json:"pages"`
}
