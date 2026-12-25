package commands

import (
	"context"

	"go.laravel.com/schedule"
)

// Schedule is what the server does by itself. With more than one server, only one of them
// does each thing.
func Schedule(_ context.Context, s *schedule.Schedule) {
	// A schedule says the hour, so a quarter of an hour is often enough, and one that was
	// missed is caught up.
	s.Command((&CheckAlerts{}).Name()).EveryFifteenMinutes().OnOneRunner()
	s.Command((&SendSubscriptions{}).Name()).EveryFifteenMinutes().OnOneRunner()

	// Not all at once, and when few people are around.
	s.Command((&PruneUsage{}).Name()).DailyAt("00:00").OnOneRunner()
	s.Command((&PruneQueryRuns{}).Name()).DailyAt("02:40").OnOneRunner()
	s.Command((&PruneTrash{}).Name()).DailyAt("03:20").OnOneRunner()
}
