// Package connector reads what people have in other services: ads, shops, spreadsheets, any API
// with JSON. Where the rows go, and when, is up to who calls it. It only writes in the services that
// are a Destination, in a place that it made itself.
package connector

import (
	"context"
	"slices"
	"time"
)

// Connector is one service.
type Connector interface {
	Spec() *Spec
	// Check tells whose the credential is, or fails when it does not work.
	Check(ctx context.Context, s *Session) (*Identity, error)
	// Accounts are the ones that the credential opens.
	Accounts(ctx context.Context, s *Session) ([]Account, error)
	// Tables are what can be read of an account.
	Tables(account *Account) ([]Table, error)
	// Read gives the rows of a table, each with a value for every column of the request.
	Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error)
}

// Explorer is a connector whose tables are decided by the person who connects.
type Explorer interface {
	Connector
	// Explore reads the beginning of what the options point at.
	Explore(ctx context.Context, s *Session, options map[string]any) (*Preview, error)
}

// Detailer is a connector whose list of accounts does not say all that is known of one.
type Detailer interface {
	Connector
	// Detail fills in the currency and the time zone of an account that somebody chose.
	Detail(ctx context.Context, s *Session, account *Account) error
}

// Spec is what is known of a service before anybody connects.
type Spec struct {
	Name     string // stored with each connection, so it cannot change
	Title    string // a brand, the same in every language
	Category Category
	Version  string // of the API
	Docs     string // the official page that this was written from
	Ends     string // the day when the version stops working, or empty
	Auth     Auth
	// Options are asked for each account, besides what a table is.
	Options []Field
	// Samples are lists to begin from, for a service whose tables a person decides.
	Samples []Sample
	// Limits are the ones of the service, for each app and account.
	Limits []Limit
	// Hours is the least time between two readings that makes sense.
	Hours int
}

type Category string

const (
	Files     Category = "files"
	Ads       Category = "ads"
	Social    Category = "social"
	Analytics Category = "analytics"
	Sales     Category = "sales"
	CRM       Category = "crm"
	Email     Category = "email"
	Calls     Category = "calls"
)

type Auth struct {
	Fields []Field // what the person types
	OAuth  *OAuth  // or nil for a service with a key
	// Enter trades the fields for a token, in the services where a key alone opens nothing. The
	// token is kept until it ends.
	Enter func(ctx context.Context, s *Session, now time.Time) (*Tokens, error)
	// Asks are the only requests that leave, besides the ones for a token, when the credential may
	// also change something at the service, or nobody here can tell.
	Asks []Ask
}

// Field is something that a person types or chooses.
type Field struct {
	Name     string   `json:"name"`
	Secret   bool     `json:"secret"`
	Address  bool     `json:"address"` // where the secrets are sent to
	Required bool     `json:"required"`
	Choices  []string `json:"choices"`
	Default  string   `json:"default"`
	Long     bool     `json:"long"` // it has many lines, as a file does
	// Schemes are the ones that an address may have, when they are not only the ones of the web.
	Schemes []string `json:"-"`
}

// Limit is how many requests fit in a time.
type Limit struct {
	Requests int
	Per      time.Duration
}

// Identity is whose a credential is.
type Identity struct {
	ID   string
	Name string
}

// Account is a thing to read: an ad account, a shop, a sheet of a workbook.
type Account struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Currency string            `json:"currency"`
	Timezone string            `json:"timezone"`
	Details  map[string]string `json:"details"` // what Read needs to find it again
	Options  map[string]any    `json:"options"`
}

// Option is one of the choices of the account, or empty.
func (a *Account) Option(name string) string {
	text, _ := a.Options[name].(string)

	return text
}

// Mode is what a reading does with the rows that the table had.
type Mode string

const (
	Whole   Mode = "whole"   // everything each time
	Window  Mode = "window"  // the days of a period, in the place of what they had
	Changed Mode = "changed" // what is new or changed, by key
	Daily   Mode = "daily"   // how things are today, because the service does not say it later
)

// ReadAt is a column that the tables of changes have besides their own: when each row came the
// last time. A row that a whole reading does not bring is not at the service any more.
const ReadAt = "read_at"

// IsComplete is a column of the tables whose last days are not whole yet.
const IsComplete = "is_complete"

// Table is what can be read of an account.
type Table struct {
	Name    string
	Mode    Mode
	Key     []string // what tells a row from the others of the account
	Date    string   // the column with the day, of a window
	Columns []Column
	// Again is how many days are read again each time, because they still change.
	Again int
	// History is how many days are read the first time.
	History int
	// Part is how many days one request asks for.
	Part int
	// Settles is how many days it takes for the numbers to be whole. The rows of the days
	// before that say so in the column "is_complete".
	Settles int
	// Keeps is for a table of changes whose rows leave the service, and stay here.
	Keeps bool
	// Here is for a table that is made of the others of the account, and never read from the service.
	Here bool
}

func (t *Table) Column(name string) *Column {
	i := slices.IndexFunc(t.Columns, func(c Column) bool { return c.Name == name })
	if i < 0 {
		return nil
	}

	return &t.Columns[i]
}

type Type string

const (
	Text    Type = "text"
	Integer Type = "integer"
	Number  Type = "number"
	Date    Type = "date"
	Moment  Type = "moment" // in UTC
	Boolean Type = "boolean"
)

var Types = []Type{Text, Integer, Number, Date, Moment, Boolean}

// Column of a table. The titles are in words.go, by name.
type Column struct {
	Name string `json:"name"`
	Type Type   `json:"type"`
	// From is where the value is in the answer of the service, when it is not by the name.
	From string `json:"from"`
	// Label is the title that the service or the person gives, for a column that is not in
	// words.go.
	Label string `json:"label"`
	// Money and Percent say how to write a number.
	Money   bool `json:"money"`
	Percent bool `json:"percent"`
	// Divide is for the amounts that come in cents, or in millionths.
	Divide float64 `json:"-"`
	// Comma is for a text where the decimals come after a comma.
	Comma bool `json:"comma"`
	// Personal is about somebody. It is only read when a person turns it on.
	Personal bool `json:"personal"`
	// Rare is for what many records do not have, so that nobody is told that it is gone.
	Rare bool `json:"-"`
}

// Request is what to read.
type Request struct {
	Account *Account
	Table   *Table
	Columns []Column
	// Since and Until limit the days of a window, and the changes of a changed table. Until is
	// not in it. A zero Since is the beginning.
	Since, Until time.Time
	// Page is where the last reading stopped, or empty.
	Page string
	// Version is the one of Next, of the last reading that ended. It is empty to read anyway.
	Version string
	// Now is in the time zone of the account.
	Now time.Time
}

// Wants tells whether a column was asked for.
func (r *Request) Wants(name string) bool {
	return slices.ContainsFunc(r.Columns, func(c Column) bool { return c.Name == name })
}

// Next is what became of a reading.
type Next struct {
	// Page is where to go on from, or empty when it is over. Only a changed table has pages:
	// the others are put in place at once.
	Page string
	// Missing are the columns that the service does not give any more. They are empty, not zero.
	Missing []string
	// New are the names of what the service gives now and nobody asked for.
	New []string
	// Notes say why the rows may not add up to what the service shows.
	Notes []string
	// Version tells what was read from what comes later, for the connectors that can.
	Version string
	// Same is for a table that is as it was in the version of the request, so there are no rows.
	Same bool
}

const (
	Grouped = "grouped" // the smallest groups came as one, called "(other)"
	Hidden  = "hidden"  // rows with few people may have been left out
	Sampled = "sampled" // the numbers were estimated from a part of the events
	Same    = "same"    // nothing changed since the last reading, so nothing was written
)

// Preview is the beginning of a table, for a person to say what each column is.
type Preview struct {
	Places  []string   `json:"places"` // the sheets that can be chosen
	Columns []Column   `json:"columns"`
	Rows    [][]string `json:"rows"`
	Key     []string   `json:"key"`
}
