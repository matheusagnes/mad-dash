package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/engine/connector"
	"app/engine/schedule"
)

// NotificationChannel is where the organization wants to be told of things. Config holds
// what is stored, which is encrypted: package deliveries opens it.
type NotificationChannel struct {
	model.Model

	ID             int64      `json:"-"`
	ULID           string     `json:"-" db:"ulid"`
	OrganizationID int64      `json:"-"`
	Type           string     `json:"-"` // of notify.ChannelType
	Name           string     `json:"-"`
	Config         string     `json:"-"`
	Enabled        bool       `json:"-"`
	LastDeliveryAt *time.Time `json:"-"`
	LastError      *string    `json:"-"`
	LastErrorAt    *time.Time `json:"-"`
	// HeardAt is when WhatsApp first told something to this server for the channel. Nothing is sent
	// before it, for nobody could ask to stop.
	HeardAt   *time.Time `json:"-"`
	CreatedBy *int64     `json:"-"`
	CreatedAt time.Time  `json:"-"`
	UpdatedAt time.Time  `json:"-"`
	DeletedAt *time.Time `json:"-"`
	DeletedBy *int64     `json:"-"`
}

func (c *NotificationChannel) SetOrganization(id int64) { c.OrganizationID = id }

func (c *NotificationChannel) Creating(ctx context.Context) error {
	c.ULID = newULID(ctx)

	return nil
}

// WidgetAlert tells people when a number of a widget goes over a limit. It reads with the
// access of RunAsUserID, who is the last that saved it.
type WidgetAlert struct {
	model.Model

	ID             int64             `json:"-"`
	ULID           string            `json:"-" db:"ulid"`
	OrganizationID int64             `json:"-"`
	WidgetID       int64             `json:"-"`
	DashboardID    *int64            `json:"-"` // where a Personal one reads the card, as it was published
	MetricPath     string            `json:"-"`
	Operator       string            `json:"-"` // of insight.Operator
	Threshold      float64           `json:"-"`
	Aggregation    string            `json:"-"` // of insight.Aggregation
	Recipients     db.JSON[[]string] `json:"-"` // addresses, beside the channels
	// Schedule is when somebody looks at the number.
	Schedule        db.JSON[schedule.Schedule] `json:"-" db:"schedule_json"`
	CheckedAt       *time.Time                 `json:"-"` // the last time that it could be
	CooldownMinutes int64                      `json:"-"`
	Once            bool                       `json:"-" db:"only_once"` // it turns itself off after telling
	Attachments     db.JSON[[]string]          `json:"-"`                // of sheet.Format
	Summary         *string                    `json:"-"`                // of the author, for notify.Message.Say
	Enabled         bool                       `json:"-"`
	RunAsUserID     *int64                     `json:"-"`
	ExecutionBound  bool                       `json:"-"`
	// Personal is of who only reads, and nobody but them receives it: Recipients is empty.
	Personal bool `json:"-"`
	// Customers are the ones that it had something of when somebody last saved it.
	Customers       db.JSON[[]int64] `json:"-" db:"customers_json"`
	LastTriggeredAt *time.Time       `json:"-"`
	LastValue       *float64         `json:"-"`
	// LastValueScopeHash is the access LastValue was read with.
	LastValueScopeHash *string `json:"-"`
	// LastState is the insight.Standing.Key of a goal when somebody last heard of it.
	LastState      *string                 `json:"-"`
	LastEvaluation *db.JSON[DeliveryState] `json:"-"`
	CustomerID     *int64                  `json:"-"` // whose databases it reads, where each one has its own
	CreatedBy      *int64                  `json:"-"`
	CreatedAt      time.Time               `json:"-"`
	UpdatedAt      time.Time               `json:"-"`
	DeletedAt      *time.Time              `json:"-"`
	DeletedBy      *int64                  `json:"-"`
}

// EveryFewMinutes is how often an alert is looked at when nobody chose.
var EveryFewMinutes = schedule.Schedule{Kind: schedule.Minutes, Every: 15, Timezone: "UTC"}

func (a *WidgetAlert) SetOrganization(id int64) { a.OrganizationID = id }

func (a *WidgetAlert) Creating(ctx context.Context) error {
	a.ULID = newULID(ctx)
	if a.Schedule.V.Kind == "" {
		a.Schedule.V = EveryFewMinutes
	}

	return nil
}

// DashboardSubscription sends a dashboard every hour, day, week or month, as RunAsUserID sees it.
type DashboardSubscription struct {
	model.Model

	ID             int64                    `json:"-"`
	ULID           string                   `json:"-" db:"ulid"`
	OrganizationID int64                    `json:"-"`
	DashboardID    int64                    `json:"-"`
	Mode           string                   `json:"-"` // digest, or insight for what is worth telling
	Insight        *db.JSON[InsightOptions] `json:"-" db:"insight_json"`
	Recipients     db.JSON[[]string]        `json:"-"`
	Attachments    *db.JSON[[]string]       `json:"-"` // of sheet.Format
	// Filters are values of the filters of the dashboard, by their keys. A period like
	// last-30-days is counted from the day of each delivery.
	Filters        *db.JSON[map[string]string] `json:"-"`
	Charts         bool                        `json:"-"` // as pictures in the message
	OnlyWithRows   bool                        `json:"-"` // nothing is sent when every card is empty
	Subject        *string                     `json:"-"` // of the email, in place of the name of the dashboard
	ReplyTo        *string                     `json:"-"`
	Summary        *string                     `json:"-"` // of the author, for notify.Message.Say
	ScheduleKind   string                      `json:"-"` // with the next ones, a schedule.Schedule
	Hour           int64                       `json:"-"`
	Weekday        *int64                      `json:"-"`
	Monthday       *int64                      `json:"-"`
	Timezone       string                      `json:"-"`
	Enabled        bool                        `json:"-"`
	RunAsUserID    *int64                      `json:"-"`
	ExecutionBound bool                        `json:"-"`
	Personal       bool                        `json:"-"`                     // as in WidgetAlert
	Customers      db.JSON[[]int64]            `json:"-" db:"customers_json"` // as in WidgetAlert
	LastSentAt     *time.Time                  `json:"-"`
	LastDelivery   *db.JSON[DeliveryState]     `json:"-"`
	CustomerID     *int64                      `json:"-"` // whose databases it reads, where each one has its own
	CreatedBy      *int64                      `json:"-"`
	CreatedAt      time.Time                   `json:"-"`
	UpdatedAt      time.Time                   `json:"-"`
	DeletedAt      *time.Time                  `json:"-"`
	DeletedBy      *int64                      `json:"-"`
}

// WidgetOutlet keeps a table of another service with all the rows of a widget, as RunAsUserID sees
// them. Each time the new rows go in the place of the ones from before.
type WidgetOutlet struct {
	model.Model

	ID                    int64                              `json:"-"`
	ULID                  string                             `json:"-" db:"ulid"`
	OrganizationID        int64                              `json:"-"`
	WidgetID              int64                              `json:"-"`
	ConnectorConnectionID int64                              `json:"-"`
	Name                  string                             `json:"-"`
	Place                 db.JSON[connector.Place]           `json:"-"`
	Types                 db.JSON[map[string]connector.Type] `json:"-"` // of the columns, the last time
	ScheduleKind          string                             `json:"-"` // with the next ones, a schedule.Schedule
	Hour                  int64                              `json:"-"`
	Weekday               *int64                             `json:"-"`
	Monthday              *int64                             `json:"-"`
	Timezone              string                             `json:"-"`
	Enabled               bool                               `json:"-"`
	RunAsUserID           *int64                             `json:"-"`
	ExecutionBound        bool                               `json:"-"`
	Customers             db.JSON[[]int64]                   `json:"-" db:"customers_json"` // as in WidgetAlert
	CustomerID            *int64                             `json:"-"`                     // whose databases it reads, where each one has its own
	LastRunAt             *time.Time                         `json:"-"`
	LastSentAt            *time.Time                         `json:"-"`
	Rows                  *int64                             `json:"-" db:"sent_rows"`
	LastDelivery          *db.JSON[DeliveryState]            `json:"-"`
	CreatedBy             *int64                             `json:"-"`
	CreatedAt             time.Time                          `json:"-"`
	UpdatedAt             time.Time                          `json:"-"`
}

func (o *WidgetOutlet) SetOrganization(id int64) { o.OrganizationID = id }

func (o *WidgetOutlet) Creating(ctx context.Context) error {
	o.ULID = newULID(ctx)

	return nil
}

type InsightOptions struct {
	// Drill looks for what made each number move, which asks more of the database.
	Drill bool `json:"drill"`
}

func (s *DashboardSubscription) SetOrganization(id int64) { s.OrganizationID = id }

func (s *DashboardSubscription) Creating(ctx context.Context) error {
	s.ULID = newULID(ctx)

	return nil
}

// DeliveryState is how the last try went. Saving the alert or the subscription clears it.
type DeliveryState struct {
	// Run is the try. Only the one that is written here may send.
	Run string `json:"runId"`
	// Scope is the access it read with.
	Scope *string `json:"scopeHash"`
	DeliveryOutcome
}

// DeliveryOutcome is the part that the studio shows.
type DeliveryOutcome struct {
	Status     string  `json:"status"`    // started, accepted, partial, failed, skipped, quiet or unavailable
	StartedAt  string  `json:"startedAt"` // as the API writes a moment
	FinishedAt *string `json:"finishedAt"`
	Reason     string  `json:"reason,omitzero"`
	*DeliveryCounts
	*DeliveryContents
}

// DeliveryCounts are of the addresses and channels.
type DeliveryCounts struct {
	Accepted int `json:"accepted"`
	Failed   int `json:"failed"`
	Skipped  int `json:"skipped"`
}

// DeliveryContents are of the dashboard that was sent.
type DeliveryContents struct {
	RenderedWidgets    int   `json:"renderedWidgets"`
	UnavailableWidgets int   `json:"unavailableWidgets"`
	OmittedWidgets     int   `json:"omittedWidgets"`
	AttachmentWarnings int   `json:"attachmentWarnings"`
	Unsaid             int   `json:"unsaid,omitzero"` // names in the summary that nothing had
	PDFFailed          bool  `json:"pdfFailed"`
	Version            int64 `json:"version"`
}
