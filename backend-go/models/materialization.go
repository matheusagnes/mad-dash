package models

import (
	"encoding/json/v2"
	"time"

	"app/api"
	"app/engine/schedule"
)

// Materialization is how a model keeps a copy of its rows apart from the data source, and
// what is known of that copy.
type Materialization struct {
	Mode         string             `json:"mode"`     // off or table
	Schedule     *schedule.Schedule `json:"schedule"` // when the copy is made again
	LastRunAt    *time.Time         `json:"last_run_at"`
	LastRowCount *int64             `json:"last_row_count"`
	Status       string             `json:"status"` // idle, ok or error
	Error        *string            `json:"error"`
	Token        *string            `json:"token"`       // of the table, another one for each copy
	Fingerprint  string             `json:"fingerprint"` // of all that its rows came from
}

// Copy is the materialization of the model, which is off unless somebody asked for it.
func (d *Dataset) Copy() (Materialization, error) {
	m := Materialization{}
	if d.Materialization != nil {
		if err := json.Unmarshal([]byte(*d.Materialization), &m); err != nil {
			return m, err
		}
	}
	if m.Mode == "" {
		m.Mode = "off"
	}
	if m.Status == "" {
		m.Status = "idle"
	}

	return m, nil
}

// Forgotten is the same configuration with no copy made yet.
func (m Materialization) Forgotten() Materialization {
	return Materialization{Mode: m.Mode, Schedule: m.Schedule, Status: "idle"}
}

// Stored is the materialization as the model keeps it.
func (m Materialization) Stored() (*string, error) {
	stored, err := json.Marshal(m)

	return new(string(stored)), err
}

// Fresh tells whether there is a copy recent enough to answer. No age is no limit.
func (m Materialization) Fresh(now time.Time, age time.Duration) bool {
	return m.Mode == "table" && m.Status == "ok" && m.Token != nil && recent(m.LastRunAt, now, age)
}

type MaterializationSummary struct {
	Mode              string             `json:"mode"`
	Schedule          *schedule.Schedule `json:"schedule"`
	LastRunAt         *string            `json:"lastRunAt"`
	LastRowCount      *int64             `json:"lastRowCount"`
	Status            string             `json:"status"`
	Error             *string            `json:"error"`
	Fresh             bool               `json:"fresh"`
	MaxAgeS           int64              `json:"maxAgeS"`
	DetailsRestricted bool               `json:"detailsRestricted"`
}

// Summary leaves out what the copy says about its rows when restricted: it was made with
// all of them, and the member may only read some.
func (m Materialization) Summary(now time.Time, age time.Duration, restricted bool) MaterializationSummary {
	shown := MaterializationSummary{
		Mode: m.Mode, Schedule: m.Schedule, Status: m.Status, MaxAgeS: int64(age.Seconds()), DetailsRestricted: restricted,
	}
	if !restricted {
		shown.LastRunAt, shown.LastRowCount, shown.Error = api.Time(m.LastRunAt), m.LastRowCount, m.Error
		shown.Fresh = m.Fresh(now, age)
	}

	return shown
}
