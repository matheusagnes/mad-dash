package notify

import (
	"context"

	"go.laravel.com/lang"
)

// GoalEnded is the title of the event that tells how a goal ended.
func GoalEnded(ctx context.Context, name, period string, isMet bool) string {
	if isMet {
		return lang.Get(ctx, "Goal met: :name (:period)", "name", name, "period", period)
	}

	return lang.Get(ctx, "Goal missed: :name (:period)", "name", name, "period", period)
}
