package models

// CachePolicy is for how long the answers of a dashboard, of a data source or of the whole
// organization may be given again.
type CachePolicy struct {
	Mode string `json:"mode"`           // off, ttl or scheduled
	TTL  int64  `json:"ttl_s,omitzero"` // in seconds, of the mode ttl
}
