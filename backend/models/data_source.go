package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/lake"
	"app/engine/ordered"
	"app/engine/schedule"
)

// LakeEngine is the one of the data source with the copies of the organization. Nobody chooses it:
// the first table that is copied brings it.
const LakeEngine = "lake"

// Engines are the databases that somebody can connect a data source to.
var Engines = []string{"mysql", "pgsql", "sqlite", "sqlsrv", "clickhouse", "bigquery", "snowflake", "oracle", "firebird", "redshift", "trino", "athena", "databricks", "spark", "mongodb", "motherduck", "druid", "vertica", "sybase"}

// DataSource is a database of a customer. Password, WritePassword, Credentials, SSHPassword and
// SSHPrivateKey hold what is stored, which is encrypted: package sources opens them, and
// only to connect.
type DataSource struct {
	model.Model

	ID             int64   `json:"-"`
	ULID           string  `json:"-" db:"ulid"`
	OrganizationID int64   `json:"-"`
	Name           string  `json:"-"`
	Engine         string  `json:"-"`
	Mode           string  `json:"-"`
	Host           *string `json:"-"`
	Port           *int64  `json:"-"`
	Database       *string `json:"-"`
	Username       *string `json:"-"`
	Password       *string `json:"-"`
	Credentials    *string `json:"-"`
	// WriteUsername and WritePassword are of the login that writes. Without one, nothing does.
	WriteUsername *string `json:"-"`
	WritePassword *string `json:"-"`
	SSHHost       *string `json:"-" db:"ssh_host"`
	SSHPort       *int64  `json:"-" db:"ssh_port"`
	SSHUser       *string `json:"-" db:"ssh_user"`
	SSHPassword   *string `json:"-" db:"ssh_password"`
	SSHPrivateKey *string `json:"-" db:"ssh_private_key"`
	SSHUseKey     bool    `json:"-" db:"ssh_use_key"`
	ReadOnly      bool    `json:"-"`
	Options       *string `json:"-"`
	Status        string  `json:"-"`
	ServerVersion *string `json:"-"`
	CachePolicy   *string `json:"-"` // JSON
	// CacheClearedAt is when somebody asked for numbers of now: older answers are not given again.
	CacheClearedAt            *time.Time            `json:"-"`
	LastCheckedAt             *time.Time            `json:"-"`
	SyncRhythm                *db.JSON[lake.Rhythm] `json:"-"` // when its tables are read again, or nil for EverySixHours
	TableFilter               *db.JSON[TableFilter] `json:"-"` // or nil for every table
	SyncAt                    *time.Time            `json:"-"` // the next time, or nil for as soon as possible
	Restricted                bool                  `json:"-"`
	CustomerID                *int64                `json:"-"` // restricted, when there is one
	PerCustomer               bool                  `json:"-"` // each customer reads its own database in place of it
	RowSecurityEnabled        bool                  `json:"-"` // whoever turns it on calls semantic.ForgetCopies
	RowSecurityConnectionHash *string               `json:"-"`
	// RoleAttribute says which attribute of a member has their role in the database. With it, the
	// database decides what each one reads, and the rules here are not used.
	RoleAttribute *string    `json:"-"`
	CreatedBy     *int64     `json:"-"`
	CreatedAt     time.Time  `json:"-"`
	UpdatedAt     time.Time  `json:"-"`
	DeletedAt     *time.Time `json:"-"`
	DeletedBy     *int64     `json:"-"`
}

// Manual is the kind of a rhythm that never comes: the tables are only read when somebody asks.
const Manual schedule.Kind = "manual"

// EverySixHours is for whom nobody chose another.
var EverySixHours = lake.Rhythm{Schedule: schedule.Schedule{Kind: lake.Interval, Timezone: "UTC"}, Minutes: 6 * 60}

// Rhythm is when the tables of the source are read again.
func (d *DataSource) Rhythm() lake.Rhythm {
	if d.SyncRhythm == nil {
		return EverySixHours
	}

	return d.SyncRhythm.V
}

// Filter is of what people see of its tables.
func (d *DataSource) Filter() TableFilter {
	filter := TableFilter{Only: []string{}, Except: []string{}}
	if d.TableFilter != nil {
		filter.Only = append(filter.Only, d.TableFilter.V.Only...)
		filter.Except = append(filter.Except, d.TableFilter.V.Except...)
	}

	return filter
}

// ByRole tells whether each member reads with a role of the database.
func (d *DataSource) ByRole() bool { return d.RowSecurityEnabled && d.RoleAttribute != nil }

// HasCopies tells whether the results of its models may be kept apart. A copy has every row, and
// the lake is one already.
func (d *DataSource) HasCopies() bool { return !d.RowSecurityEnabled && d.Engine != LakeEngine }

func (d *DataSource) SetOrganization(id int64) { d.OrganizationID = id }

func (d *DataSource) Creating(ctx context.Context) error {
	d.ULID = newULID(ctx)

	return nil
}

// Option is one of the settings only some engines have, or nil.
func (d *DataSource) Option(name string) any {
	options, _ := d.options().(*ordered.Map)
	if options == nil {
		return nil
	}
	value, _ := options.Get(name)

	return value
}

func (d *DataSource) options() any {
	if d.Options == nil {
		return nil
	}
	options, _ := ordered.Decode([]byte(*d.Options))

	return options
}

// Abilities is what the studio offers someone to do with a resource.
type Abilities struct {
	Edit         bool `json:"canEdit"`
	ManageAccess bool `json:"canManageAccess"`
	// Queries is what the member may ask a connection by themselves, when it is less than their
	// role allows: none or builder.
	Queries string `json:"queries,omitzero"`
}

// DataSourceSummary is what the API shows of a data source. It says which secrets are
// stored and never what they are.
type DataSourceSummary struct {
	ULID           string      `json:"ulid"`
	Permissions    Abilities   `json:"permissions"`
	Name           string      `json:"name"`
	Engine         string      `json:"engine"`
	Mode           string      `json:"mode"`
	Host           *string     `json:"host"`
	Port           *int64      `json:"port"`
	Database       *string     `json:"database"`
	Username       *string     `json:"username"`
	SSHHost        *string     `json:"sshHost"`
	SSHPort        *int64      `json:"sshPort"`
	SSHUser        *string     `json:"sshUser"`
	SSHUseKey      bool        `json:"sshUseKey"`
	ReadOnly       bool        `json:"readOnly"`
	Restricted     bool        `json:"restricted"`
	Options        any         `json:"options"`
	Status         string      `json:"status"`
	ServerVersion  *string     `json:"serverVersion"`
	LastCheckedAt  *string     `json:"lastCheckedAt"`
	Sync           lake.Rhythm `json:"sync"`
	SyncAt         *string     `json:"syncAt"`
	Tables         TableFilter `json:"tables"`
	HasPassword    bool        `json:"hasPassword"`
	HasCredentials bool        `json:"hasCredentials"`
	HasSSHKey      bool        `json:"hasSshKey"`
	CreatedAt      *string     `json:"createdAt"`
	UpdatedAt      *string     `json:"updatedAt"`
}

func (d *DataSource) Summary(may Abilities) DataSourceSummary {
	stored := func(secret *string) bool { return secret != nil && *secret != "" }

	return DataSourceSummary{
		ULID: d.ULID, Permissions: may, Name: d.Name, Engine: d.Engine, Mode: d.Mode,
		Host: d.Host, Port: d.Port, Database: d.Database, Username: d.Username,
		SSHHost: d.SSHHost, SSHPort: d.SSHPort, SSHUser: d.SSHUser, SSHUseKey: d.SSHUseKey,
		ReadOnly: d.ReadOnly, Restricted: d.Restricted, Options: d.options(),
		Status: d.Status, ServerVersion: d.ServerVersion, LastCheckedAt: api.Time(d.LastCheckedAt),
		Sync: d.Rhythm(), SyncAt: api.Time(d.SyncAt), Tables: d.Filter(),
		HasPassword: stored(d.Password), HasCredentials: stored(d.Credentials), HasSSHKey: stored(d.SSHPrivateKey),
		CreatedAt: api.Time(&d.CreatedAt), UpdatedAt: api.Time(&d.UpdatedAt),
	}
}
