package webhooks

import (
	"context"
	"net/http"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/models"
	"app/notify"
	"app/services"
	"app/tenant"
)

// waits are how long after each attempt that did not work the next one is. After the last
// one, a day and a half later, the delivery is given up.
var waits = []time.Duration{
	time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 8 * time.Hour, 24 * time.Hour,
}

const (
	// lease is for how long an attempt has a delivery to itself. One that died with its server
	// is tried again after it.
	lease = 5 * time.Minute
	// patience is how many deliveries in a row are given up before the webhook is turned off.
	patience = 10
)

// OldSecretLasts is for how long the secret that was changed signs beside the new one.
const OldSecretLasts = 24 * time.Hour

// Why the server turned off a webhook.
const (
	Gone    = "gone"
	Failing = "failing"
)

// Deliver tries to send one event.
type Deliver struct{ DeliveryID int64 }

func (Deliver) JobName() string           { return "webhooks.deliver" }
func (Deliver) JobOptions() queue.Options { return queue.Options{Timeout: time.Minute} }

func (j Deliver) Handle(ctx context.Context) error {
	delivery, err := tenant.Unscoped[models.WebhookDelivery]("a job only knows the id, and works in the organization of the row").
		WhereEq("id", j.DeliveryID).WhereEq("status", models.DeliveryWaiting).With("webhook").First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	webhook := delivery.Webhook
	if webhook == nil || !webhook.Enabled {
		return giveUp(ctx, &delivery, "The webhook is turned off.")
	}

	return attempt(ctx, webhook, &delivery)
}

func giveUp(ctx context.Context, delivery *models.WebhookDelivery, reason string) error {
	return model.Update(ctx, delivery, db.Values{"status": models.DeliveryGivenUp, "error": reason, "next_attempt_at": nil})
}

// attempt sends the event once. Of two servers that get here together, one finds that the
// other has it.
func attempt(ctx context.Context, webhook *models.Webhook, delivery *models.WebhookDelivery) error {
	now := date.Now(ctx)
	taken, err := tenant.Unscoped[models.WebhookDelivery]("the row was just read").
		WhereEq("id", delivery.ID).WhereEq("status", models.DeliveryWaiting).WhereEq("attempts", delivery.Attempts).
		Where("next_attempt_at", "<=", now).
		Update(ctx, db.Values{"attempts": delivery.Attempts + 1, "next_attempt_at": now.Add(lease)})
	if err != nil || taken == 0 {
		return err
	}
	delivery.Attempts++

	status, problem := post(ctx, webhook, delivery, now)
	values := db.Values{"error": nil, "http_status": nil}
	if status != 0 {
		values["http_status"] = int64(status)
	}
	ofWebhook := db.Values{}
	switch {
	case problem == "":
		values["status"], values["delivered_at"], values["next_attempt_at"] = models.DeliveryDelivered, now, nil
		ofWebhook = db.Values{"given_up": int64(0), "last_delivered_at": now, "last_error": nil}
	case status != http.StatusGone && int(delivery.Attempts) <= len(waits):
		values["error"], values["next_attempt_at"] = problem, now.Add(waits[delivery.Attempts-1])
		ofWebhook["last_error"] = problem
	default:
		values["error"], values["status"], values["next_attempt_at"] = problem, models.DeliveryGivenUp, nil
		ofWebhook["last_error"], ofWebhook["given_up"] = problem, webhook.GivenUp+1
		// Who answers that is saying that nobody waits for it any more.
		if status == http.StatusGone {
			ofWebhook["enabled"], ofWebhook["stopped_for"] = false, Gone
		} else if webhook.GivenUp+1 >= patience {
			ofWebhook["enabled"], ofWebhook["stopped_for"] = false, Failing
		}
	}
	// What was sent is written down also when there is no time left.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := model.Update(ctx, delivery, values); err != nil {
		return err
	}

	return model.Update(ctx, webhook, ofWebhook)
}

// post gives the status of the answer, when there was one, and what went wrong, or "".
func post(ctx context.Context, webhook *models.Webhook, delivery *models.WebhookDelivery, now time.Time) (int, string) {
	address, err := crypt.DecryptString(ctx, webhook.URL)
	if err != nil {
		return 0, "The address cannot be read any more. Type it again."
	}
	secret, err := crypt.DecryptString(ctx, webhook.Secret)
	if err != nil {
		return 0, "The secret cannot be read any more. Make another one."
	}
	secrets := []string{secret}
	if webhook.OldSecret != nil && webhook.OldSecretUntil.After(now) {
		if old, err := crypt.DecryptString(ctx, *webhook.OldSecret); err == nil {
			secrets = append(secrets, old)
		}
	}

	return services.From(ctx).Sender.Post(ctx, address, []byte(delivery.Body), notify.Signed(delivery.Event, delivery.ULID, []byte(delivery.Body), now, secrets...))
}

// Again puts in the queue the deliveries of every organization whose next attempt has come.
func Again(ctx context.Context) (int, error) {
	due, err := tenant.Unscoped[models.WebhookDelivery]("the server tries again for every organization").
		WhereEq("status", models.DeliveryWaiting).Where("next_attempt_at", "<=", date.Now(ctx)).
		OrderBy("next_attempt_at").Limit(500).Pluck[int64](ctx, "id")
	for _, id := range due {
		if err == nil {
			_, err = queue.Dispatch(ctx, Deliver{id})
		}
	}

	return len(due), err
}

// Resend starts a delivery over, whatever became of it.
func Resend(ctx context.Context, delivery *models.WebhookDelivery) error {
	err := model.Update(ctx, delivery, db.Values{
		"status": models.DeliveryWaiting, "attempts": int64(0), "error": nil, "http_status": nil, "delivered_at": nil, "next_attempt_at": date.Now(ctx).Truncate(time.Second),
	})
	if err != nil {
		return err
	}
	_, err = queue.Dispatch(ctx, Deliver{delivery.ID})

	return err
}

// Test sends an event that only says that it is a test, and waits for the answer.
func Test(ctx context.Context, webhook *models.Webhook) (*models.WebhookDelivery, error) {
	by, err := author(ctx)
	if err != nil {
		return nil, err
	}
	delivery, err := write(ctx, webhook, Tested, by, Subject{Kind: "webhook", ULID: webhook.ULID, Name: webhook.Name}, nil, nil)
	if err != nil {
		return nil, err
	}
	if err := attempt(ctx, webhook, delivery); err != nil {
		return nil, err
	}
	// Somebody is looking at the answer, so it is not tried again behind their back.
	if delivery.Status == models.DeliveryWaiting {
		err = giveUp(ctx, delivery, *delivery.Error)
	}

	return delivery, err
}
