package boards

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"app/engine/schedule"
	"app/engine/widget"
	"app/models"
	"app/services"
	"app/sources"
	"app/tenant"
)

// Policy is for how long answers may be given again, and what says so: dashboard,
// datasource, organization or default, which is the installation.
type Policy struct {
	Mode     string             `json:"mode"`
	TTL      int64              `json:"ttlS"`
	Times    int64              `json:"times,omitzero"` // of the mode adaptive
	Schedule *schedule.Schedule `json:"schedule"`
	Source   string             `json:"source"`
}

// PolicyOf reads the policy that something has of its own, or nil when it has none.
func PolicyOf(source string, stored *string) (*Policy, error) {
	if stored == nil {
		return nil, nil
	}
	var policy models.CachePolicy
	if err := json.Unmarshal([]byte(*stored), &policy); err != nil {
		return nil, fmt.Errorf("the cache policy of the %s: %w", source, err)
	}

	return &Policy{policy.Mode, policy.TTL, policy.Times, policy.Schedule, source}, nil
}

// PolicyFor is the first policy there is: of the dashboard, of the data source, of the
// organization, or of the installation. The first two may be nil.
func PolicyFor(ctx context.Context, board *models.Dashboard, source *models.DataSource) (*Policy, error) {
	if board != nil {
		if policy, err := PolicyOf("dashboard", board.CachePolicy); err != nil || policy != nil {
			return policy, err
		}
	}
	if source != nil {
		if policy, err := PolicyOf("datasource", source.CachePolicy); err != nil || policy != nil {
			return policy, err
		}
	}
	if policy, err := PolicyOf("organization", tenant.Organization(ctx).CachePolicy); err != nil || policy != nil {
		return policy, err
	}

	return &Policy{Mode: "ttl", TTL: int64(services.From(ctx).Settings.CacheAge.Seconds()), Source: "default"}, nil
}

// keepFor is for how long the answer to a widget may be given again: what the widget says, or
// else the policy.
func keepFor(ctx context.Context, display widget.Display, board *models.Dashboard, source *models.DataSource) (sources.Keep, error) {
	settings, keep := services.From(ctx).Settings, sources.Keep{}
	if board != nil {
		keep.After = board.CacheClearedAt
	}
	if display.CacheTTL != nil {
		keep.For = min(time.Duration(*display.CacheTTL)*time.Second, settings.CacheMaxAge)

		return keep, nil
	}
	policy, err := PolicyFor(ctx, board, source)
	if err != nil {
		return keep, err
	}
	switch policy.Mode {
	case "off":
	case "scheduled":
		// The answers of a night have to last until the next one.
		keep.For = settings.CacheScheduledAge
	case "adaptive":
		keep.For, keep.Times = settings.CacheMaxAge, policy.Times
	default:
		keep.For = min(time.Duration(policy.TTL)*time.Second, settings.CacheMaxAge)
	}

	return keep, nil
}
