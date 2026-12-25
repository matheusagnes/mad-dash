package models

import "app/engine/schedule"

// CachePolicy is for how long the answers of a dashboard, of a data source or of the whole
// organization may be given again.
type CachePolicy struct {
	Mode string `json:"mode"`  // off, ttl or scheduled
	TTL  int64  `json:"ttl_s"` // in seconds, of the mode ttl
	// Schedule is of the mode scheduled: when a dashboard is asked for before people come.
	Schedule *schedule.Schedule `json:"schedule,omitzero"`
}
