package models

import (
	"time"

	"go.laravel.com/model"
)

// Task is a kind of work that nobody waits for.
type Task string

const (
	AlertsTask  Task = "alerts"
	ReportsTask Task = "reports"
	FilesTask   Task = "files"
	CopiesTask  Task = "copies"
	RollupsTask Task = "rollups"
	WarmingTask Task = "warming"
	OutletsTask Task = "outlets"
	TablesTask  Task = "tables" // reading which ones a connection has
	GoalsTask   Task = "goals"  // writing how one ended in a timeline
)

var Tasks = []Task{AlertsTask, ReportsTask, OutletsTask, FilesTask, CopiesTask, RollupsTask, WarmingTask, TablesTask, GoalsTask}

// SourceKind is only of a BackgroundRun: a connection is not content.
const SourceKind Kind = "datasource"

// BackgroundRun is one time that something was done in an organization with nobody waiting.
type BackgroundRun struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	Task           Task      `json:"-"`
	SubjectType    *Kind     `json:"-"`
	SubjectID      *int64    `json:"-"`
	Status         string    `json:"-"` // of package background
	Reason         *string   `json:"-"` // a code, never the words of a database
	TookMS         int64     `json:"-"`
	CreatedAt      time.Time `json:"-"` // when it ended
}

func (r *BackgroundRun) SetOrganization(id int64) { r.OrganizationID = id }

// ScheduledRun is one time that the scheduler ran a command, for the whole installation.
type ScheduledRun struct {
	model.Model

	ID        int64     `json:"-"`
	Command   string    `json:"-"`
	ExitCode  int64     `json:"-"`
	TookMS    int64     `json:"-"`
	CreatedAt time.Time `json:"-"`
}
