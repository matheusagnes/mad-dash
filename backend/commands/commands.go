// Package commands are the ones of mad-dash, beside the ones of the framework.
package commands

import (
	"context"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/model"

	"app/models"
	"app/tenant"
)

var All = []laravel.Command{
	&Start{}, &Healthy{}, &CheckRecovery{},
	&ExportModels{}, &ImportModels{}, &ValidateModels{}, &ExportContent{}, &ImportContent{}, &Setup{}, &SetPassword{}, &ResetFactor{}, &AllowAnyAddress{}, &DisableSSO{}, &CheckDirectory{}, &PruneTrash{}, &PruneExports{}, &PrunePictures{},
	&CheckAlerts{}, &SendSubscriptions{}, &MarkGoals{}, &PruneQueryRuns{}, &PruneUsage{}, &PruneAgentCalls{}, &PruneAudit{}, &PruneSignIns{}, &SendWebhooks{}, &TellComments{}, &PruneWebhooks{}, &PruneTasks{},
	&SendOutlets{},
	&MaterializeDatasets{}, &RefreshRollups{}, &WarmCache{}, &SyncSchemas{}, &PruneDemos{},
	&SyncAccounts{}, &PruneReadings{}, &ListReferrals{},
	&CopyTables{}, &TidyLakes{}, &MoveLakes{}, &MakeTables{}, &PruneTables{}, &ListErasures{}, &RepeatErasures{},
	&PublishPosts{}, &ApplyAdChanges{}, &PrunePosts{},
	&CheckModels{},
}

// misused is the status of a command that was not told right what to do.
var misused = console.Exit(2)

// within returns the context of an organization, by its slug. An installation with only one
// does not have to say it.
func within(ctx context.Context, c *console.Console, slug string) (context.Context, error) {
	query := model.Query[models.Organization]().WhereNull("deleted_at")
	if slug != "" {
		query = query.WhereEq("slug", slug)
	}
	found, err := query.OrderBy("slug").Limit(20).Get(ctx)
	if err != nil {
		return nil, err
	}
	switch {
	case len(found) == 1:
		// Whoever runs commands in the server may do anything in it.
		return tenant.WithMembership(ctx, &models.Membership{Organization: &found[0], Role: models.Owner}), nil
	case slug != "":
		c.Errorf("There is no organization %q.", slug)
	case len(found) == 0:
		c.Error("There is no organization yet.")
	default:
		slugs := make([]string, len(found))
		for i := range found {
			slugs[i] = found[i].Slug
		}
		c.Errorf("Say which organization with --org: %s.", strings.Join(slugs, ", "))
	}

	return nil, misused
}
