// Command browser does what the browser tests cannot wait for, to the server that the browser
// is seeing. It uses the settings of that server, except that emails only go to the log.
//
//	browser alert|subscription <ulid>             runs it at once
//	browser attempted <ago> <alert> <subscription>  as if both had last run then, without trouble
//	browser seen scheduler|<queue> <ago>          as if it had last worked then
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/bootstrap"
	"app/deliveries"
	"app/metrics"
	"app/models"
	"app/tenant"
)

const why = "the test says which one, and the job takes the organization from it"

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string) error {
	os.Setenv("MAIL_MAILER", "log")
	app, err := laravel.New(bootstrap.Options())
	if err != nil {
		return err
	}
	defer app.Close()
	if app.Config().App.Env == "production" {
		return errors.New("this is only for tests")
	}
	ctx = app.Context(ctx)

	switch {
	case len(args) == 2 && args[0] == "alert":
		alert, err := alertOf(args[1]).First(ctx)
		if err != nil {
			return err
		}
		// Its time came since then.
		if _, err := alertOf(args[1]).Update(ctx, db.Values{"checked_at": nil}); err != nil {
			return err
		}

		return deliveries.CheckAlert{AlertID: alert.ID}.Handle(ctx)
	case len(args) == 2 && args[0] == "subscription":
		return send(ctx, args[1])
	case len(args) == 4 && args[0] == "attempted":
		return attempted(ctx, args[1], args[2], args[3])
	case len(args) == 3 && args[0] == "seen":
		at, err := before(ctx, args[2])
		if err != nil {
			return err
		}
		if args[1] == "scheduler" {
			return metrics.SchedulerSeen(ctx, at)
		}

		return metrics.WorkerSeen(ctx, args[1], at)
	}

	return errors.New("usage: browser alert|subscription <ulid>, attempted <ago> <alert> <subscription> or seen scheduler|<queue> <ago>")
}

func alertOf(ulid string) *model.Builder[models.WidgetAlert] {
	return tenant.Unscoped[models.WidgetAlert](why).WhereEq("ulid", ulid)
}

func subscriptionOf(ulid string) *model.Builder[models.DashboardSubscription] {
	return tenant.Unscoped[models.DashboardSubscription](why).WhereEq("ulid", ulid)
}

func before(ctx context.Context, ago string) (time.Time, error) {
	past, err := time.ParseDuration(ago)

	return date.Now(ctx).Add(-past), err
}

func send(ctx context.Context, ulid string) error {
	subscription, err := subscriptionOf(ulid).First(ctx)
	if err != nil {
		return err
	}
	// Its hour came since then.
	if _, err := subscriptionOf(ulid).Update(ctx, db.Values{"created_at": date.Now(ctx).AddDate(0, -2, 0), "last_sent_at": nil}); err != nil {
		return err
	}

	return deliveries.SendSubscription{SubscriptionID: subscription.ID}.Handle(ctx)
}

// attempted prints the moment as the API does.
func attempted(ctx context.Context, ago, alert, subscription string) error {
	at, err := before(ctx, ago)
	if err != nil {
		return err
	}
	moment := api.Time(&at)
	state := func(status string) db.JSON[models.DeliveryState] {
		return db.NewJSON(models.DeliveryState{
			DeliveryOutcome: models.DeliveryOutcome{Status: status, StartedAt: *moment, FinishedAt: moment},
		})
	}
	created := date.Now(ctx).AddDate(0, 0, -3)
	alerts, err := alertOf(alert).Update(ctx, db.Values{"last_evaluation": state("quiet"), "created_at": created, "updated_at": at})
	if err != nil {
		return err
	}
	subscriptions, err := subscriptionOf(subscription).Update(ctx, db.Values{
		"last_delivery": state("accepted"), "last_sent_at": at, "created_at": created, "updated_at": at,
	})
	if err == nil && (alerts != 1 || subscriptions != 1) {
		err = fmt.Errorf("%d alerts and %d subscriptions have these identifiers", alerts, subscriptions)
	}
	if err == nil {
		fmt.Println(*moment)
	}

	return err
}
