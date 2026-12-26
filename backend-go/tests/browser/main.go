// Command browser runs one alert or one subscription at once, for the browser tests, which
// cannot wait for its hour:
//
//	go run ./tests/browser alert|subscription <ulid>
//
// It uses the settings of the server that the browser is seeing, except that emails only go
// to the log.
package main

import (
	"context"
	"errors"
	"log"
	"os"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/bootstrap"
	"app/deliveries"
	"app/models"
	"app/tenant"
)

const why = "the test says which one, and the job takes the organization from it"

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: browser alert|subscription <ulid>")
	}
	if err := run(context.Background(), os.Args[1], os.Args[2]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, kind, ulid string) error {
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

	if kind == "alert" {
		alert, err := tenant.Unscoped[models.WidgetAlert](why).WhereEq("ulid", ulid).First(ctx)
		if err != nil {
			return err
		}

		return deliveries.CheckAlert{AlertID: alert.ID}.Handle(ctx)
	}
	query := tenant.Unscoped[models.DashboardSubscription](why).WhereEq("ulid", ulid)
	subscription, err := query.First(ctx)
	if err != nil {
		return err
	}
	// Its hour came since then.
	if _, err := query.Update(ctx, db.Values{"created_at": date.Now(ctx).AddDate(0, -2, 0), "last_sent_at": nil}); err != nil {
		return err
	}

	return deliveries.SendSubscription{SubscriptionID: subscription.ID}.Handle(ctx)
}
