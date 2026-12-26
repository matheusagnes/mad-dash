package commands

import (
	"context"
	"time"

	"go.laravel.com/schedule"

	"app/metrics"
	"app/services"
)

// Schedule is what the server does by itself. With more than one server, only one of them
// does each thing.
func Schedule(ctx context.Context, s *schedule.Schedule) {
	if in := services.From(ctx); in.Metrics != nil {
		s.Call("beat", func(ctx context.Context) error { return metrics.SendBeats(ctx, in.Settings.MetricsQueues) }).
			EveryMinute().OnOneRunner()
	}
	// Each alert says how often it is looked at.
	s.Command((&CheckAlerts{}).Name()).EveryMinute().OnOneRunner()
	// The schedule of a subscription says the hour, so a quarter of an hour is often enough, and
	// one that was missed is caught up.
	s.Command((&SendSubscriptions{}).Name()).EveryFifteenMinutes().OnOneRunner()
	s.Command((&MarkGoals{}).Name()).Hourly().OnOneRunner()
	s.Command((&SendOutlets{}).Name()).EveryFifteenMinutes().OnOneRunner()
	answersAhead(s)
	s.Command((&SendWebhooks{}).Name()).EveryMinute().OnOneRunner()
	s.Command((&TellComments{}).Name()).EveryMinute().OnOneRunner()
	s.Command((&PruneDemos{}).Name()).EveryFiveMinutes().OnOneRunner()
	s.Command((&PruneExports{}).Name()).Hourly().OnOneRunner()
	s.Command((&SyncSchemas{}).Name() + " --due").EveryFifteenMinutes().OnOneRunner()

	// Not all at once, and when few people are around.
	s.Command((&PruneUsage{}).Name()).DailyAt("00:00").OnOneRunner()
	s.Command((&PruneQueryRuns{}).Name()).DailyAt("02:40").OnOneRunner()
	s.Command((&PruneAgentCalls{}).Name()).DailyAt("03:00").OnOneRunner()
	s.Command((&PruneSignIns{}).Name()).DailyAt("03:10").OnOneRunner()
	s.Command((&PruneWebhooks{}).Name()).DailyAt("03:15").OnOneRunner()
	s.Command((&PruneTasks{}).Name()).DailyAt("03:25").OnOneRunner()
	s.Command((&PruneAudit{}).Name()).DailyAt("03:30").OnOneRunner()
	s.Command((&PruneTrash{}).Name()).DailyAt("03:20").OnOneRunner()

	s.Command((&SyncAccounts{}).Name()).EveryMinute().OnOneRunner().WithoutOverlappingFor(10 * time.Minute)
	if services.From(ctx).LDAP.Enabled() {
		s.Command((&CheckDirectory{}).Name()).Hourly().OnOneRunner().WithoutOverlappingFor(time.Hour)
	}
	s.Command((&PruneReadings{}).Name()).DailyAt("03:50").OnOneRunner()
	s.Command((&PruneTables{}).Name()).DailyAt("03:55").OnOneRunner()
	s.Command((&MakeTables{}).Name()).EveryMinute().OnOneRunner().WithoutOverlappingFor(10 * time.Minute)
	s.Command((&PublishPosts{}).Name()).EveryMinute().OnOneRunner()
	s.Command((&ApplyAdChanges{}).Name()).EveryMinute().OnOneRunner()
	s.Command((&PrunePosts{}).Name()).DailyAt("03:55").OnOneRunner()
	s.Command((&CheckModels{}).Name()).EveryMinute().OnOneRunner().WithoutOverlappingFor(10 * time.Minute)
	if services.From(ctx).Lake != nil {
		s.Command((&CopyTables{}).Name()).EveryMinute().OnOneRunner().WithoutOverlappingFor(10 * time.Minute)
		s.Command((&TidyLakes{}).Name()).DailyAt("04:00").OnOneRunner().WithoutOverlappingFor(6 * time.Hour)
	}
	s.Command("workflow:recover").EveryFiveMinutes().OnOneRunner()
	s.Command("workflow:prune").DailyAt("03:40").OnOneRunner()
	s.Command((&PrunePictures{}).Name()).DailyAt("03:40").OnOneRunner()
}
