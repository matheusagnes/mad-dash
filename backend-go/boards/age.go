package boards

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"app/engine/widget"
	"app/models"
	"app/services"
	"app/tenant"
)

// age is for how long the answer to a widget may be given again: what the widget says, or
// its dashboard, or the data source, or the organization, or else the installation.
func age(ctx context.Context, display widget.Display, board *models.Dashboard, source *models.DataSource) (time.Duration, error) {
	settings := services.From(ctx).Settings
	if display.CacheTTL != nil {
		return min(time.Duration(*display.CacheTTL)*time.Second, settings.CacheMaxAge), nil
	}
	policies := []*string{source.CachePolicy, tenant.Organization(ctx).CachePolicy}
	if board != nil {
		policies = append([]*string{board.CachePolicy}, policies...)
	}
	for _, stored := range policies {
		if stored == nil {
			continue
		}
		var policy models.CachePolicy
		if err := json.Unmarshal([]byte(*stored), &policy); err != nil {
			return 0, fmt.Errorf("a cache policy: %w", err)
		}
		switch policy.Mode {
		case "off":
			return 0, nil
		case "scheduled":
			// The answers of a night have to last until the next one.
			return settings.CacheScheduledAge, nil
		}

		return min(time.Duration(policy.TTL)*time.Second, settings.CacheMaxAge), nil
	}

	return min(settings.CacheAge, settings.CacheMaxAge), nil
}
