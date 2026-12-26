// Package phones decides who may get a message on WhatsApp: it keeps who asked to stop, counts what leaves
// in a day and reads what the service tells.
package phones

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/engine/whatsapp"
	"app/models"
	"app/notify"
	"app/services"
	"app/tenant"
)

// Path is where the service talks to a channel, before its ULID.
const Path = "/api/whatsapp/v1/"

// Ledger is the notify.Ledger of a channel.
type Ledger struct{ Channel *models.NotificationChannel }

func (l Ledger) Heard() bool { return l.Channel.HeardAt != nil }

func (l Ledger) Take(ctx context.Context, phone string) (int64, notify.Refusal, error) {
	stopped, err := tenant.Query[models.WhatsAppPerson](ctx).WhereEq("phone", digest(ctx, whatsapp.Same(phone))).WhereEq("stopped", true).Exists(ctx)
	if err != nil {
		return 0, "", err
	}
	if stopped {
		return 0, notify.AskedToStop, nil
	}
	// It is written before it is counted, so two deliveries at the same time cannot both take the last place.
	message := models.WhatsAppMessage{NotificationChannelID: l.Channel.ID, Status: "sent"}
	if err := tenant.Create(ctx, &message); err != nil {
		return 0, "", err
	}
	sent, err := Today(ctx)
	if err == nil && sent <= services.From(ctx).Settings.WhatsAppDaily {
		return message.ID, "", nil
	}

	return 0, notify.TooManyToday, errors.Join(err, forget(ctx, message.ID))
}

func (l Ledger) Sent(ctx context.Context, ticket int64, phone string, sent whatsapp.Sent) error {
	if _, err := tenant.Query[models.WhatsAppMessage](ctx).WhereEq("id", ticket).Update(ctx, db.Values{"message": sent.ID}); err != nil {
		return err
	}
	if sent.User == "" {
		return nil
	}

	return know(ctx, phone, sent.User)
}

func (l Ledger) Lost(ctx context.Context, ticket int64, phone string, kind whatsapp.Kind) error {
	if kind == whatsapp.Unsure {
		return nil
	}
	err := forget(ctx, ticket)
	if kind == whatsapp.Stopped {
		err = errors.Join(err, ask(ctx, whatsapp.Person{Phone: phone}, true, date.Now(ctx)))
	}

	return err
}

func forget(ctx context.Context, ticket int64) error {
	_, err := tenant.Query[models.WhatsAppMessage](ctx).WhereEq("id", ticket).Delete(ctx)

	return err
}

// Today counts what left since the day began where the organization is.
func Today(ctx context.Context) (int, error) {
	zone, err := tenant.Organization(ctx).Clock()
	if err != nil {
		return 0, err
	}
	year, month, day := date.Now(ctx).In(zone).Date()

	return tenant.Query[models.WhatsAppMessage](ctx).Where("created_at", ">=", time.Date(year, month, day, 0, 0, 0, 0, zone).UTC()).Count(ctx)
}

// Stopped gives which of the numbers asked to stop.
func Stopped(ctx context.Context, phones []string) (map[string]bool, error) {
	digests := map[string]string{}
	keys := []string{}
	for _, phone := range phones {
		digests[phone] = digest(ctx, whatsapp.Same(phone))
		keys = append(keys, digests[phone])
	}
	found, err := tenant.Query[models.WhatsAppPerson](ctx).WhereIn("phone", keys).WhereEq("stopped", true).Pluck[string](ctx, "phone")
	if err != nil {
		return nil, err
	}
	stopped := map[string]bool{}
	for _, phone := range phones {
		for _, one := range found {
			stopped[phone] = stopped[phone] || one == digests[phone]
		}
	}

	return stopped, nil
}

// digest is another one in each organization, so that nothing says that two of them know the same person.
func digest(ctx context.Context, identity string) string {
	sum := hmac.New(sha256.New, []byte(services.From(ctx).Settings.Key))
	fmt.Fprintf(sum, "mad-dash whatsapp %d %s", tenant.Organization(ctx).ID, identity)

	return hex.EncodeToString(sum.Sum(nil))
}

// know keeps which account a number is of: who hides the number answers with the account alone.
func know(ctx context.Context, phone, account string) error {
	mine, theirs := digest(ctx, whatsapp.Same(phone)), digest(ctx, account)
	person, err := tenant.Query[models.WhatsAppPerson](ctx).WhereEq("phone", mine).First(ctx)
	if err == nil && person.Account != nil && *person.Account == theirs {
		return nil
	}
	if err != nil && !db.IsNotFound(err) {
		return err
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		person, err := row(ctx, "phone", mine)
		if err != nil {
			return err
		}
		person.Account = &theirs
		// The account may have asked before anybody knew its number.
		before, err := tenant.Query[models.WhatsAppPerson](ctx).WhereEq("account", theirs).WhereNull("phone").First(ctx)
		if err == nil {
			if before.AskedAt != nil && (person.AskedAt == nil || before.AskedAt.After(*person.AskedAt)) {
				person.Stopped, person.AskedAt = before.Stopped, before.AskedAt
			}
			err = model.Delete(ctx, &before)
		}
		if err != nil && !db.IsNotFound(err) {
			return err
		}

		return model.Save(ctx, person)
	})
}

// ask writes what somebody wants. The service tells things again and out of order: an older one changes
// nothing.
func ask(ctx context.Context, who whatsapp.Person, stop bool, at time.Time) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		var people []*models.WhatsAppPerson
		if who.Phone != "" {
			person, err := row(ctx, "phone", digest(ctx, whatsapp.Same(who.Phone)))
			if err != nil {
				return err
			}
			if who.User != "" {
				person.Account = new(digest(ctx, who.User))
			}
			people = append(people, person)
		}
		if who.User != "" {
			known, err := tenant.Query[models.WhatsAppPerson](ctx).WhereEq("account", digest(ctx, who.User)).Get(ctx)
			if err != nil {
				return err
			}
			for i := range known {
				if len(people) == 0 || people[0].ID != known[i].ID {
					people = append(people, &known[i])
				}
			}
			if len(people) == 0 {
				people = append(people, &models.WhatsAppPerson{Account: new(digest(ctx, who.User))})
			}
		}
		for _, person := range people {
			if person.AskedAt == nil || !at.Before(*person.AskedAt) {
				person.Stopped, person.AskedAt = stop, new(at.UTC())
			}
			if err := keep(ctx, person); err != nil {
				return err
			}
		}

		return nil
	})
}

// row gives the person, who may be new.
func row(ctx context.Context, column, value string) (*models.WhatsAppPerson, error) {
	found, err := tenant.Query[models.WhatsAppPerson](ctx).WhereEq(column, value).First(ctx)
	if !db.IsNotFound(err) {
		return &found, err
	}
	found = models.WhatsAppPerson{Phone: &value}

	return &found, tenant.Create(ctx, &found)
}

func keep(ctx context.Context, person *models.WhatsAppPerson) error {
	if person.ID == 0 {
		return tenant.Create(ctx, person)
	}

	return model.Save(ctx, person)
}

// Hear takes what the service told, which was signed.
func Hear(ctx context.Context, body []byte) error {
	news, err := whatsapp.Read(body)
	if err != nil {
		return err
	}
	for _, one := range news {
		if one.Stop || one.Return {
			if err := ask(ctx, one.Person, one.Stop, one.At); err != nil {
				return err
			}
		}
		if one.Status != "" {
			if err := follow(ctx, one); err != nil {
				return err
			}
		}
	}

	return nil
}

var later = map[string][]string{"delivered": {"sent"}, "read": {"sent", "delivered"}, "failed": {"sent"}}

// follow writes how a message went. One that came late does not undo what is known.
func follow(ctx context.Context, one whatsapp.News) error {
	before := later[one.Status]
	if before == nil {
		return nil
	}
	message, err := tenant.Query[models.WhatsAppMessage](ctx).WhereEq("message", one.Message).WhereIn("status", before).First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	message.Status = one.Status
	if one.Code != 0 {
		message.Code = new(int64(one.Code))
	}
	if err := model.Save(ctx, &message); err != nil || one.Status != "failed" {
		return err
	}
	_, err = tenant.Query[models.NotificationChannel](ctx).WhereEq("id", message.NotificationChannelID).Update(ctx, db.Values{
		"last_error":    "WhatsApp took a message and did not deliver it: " + notify.WhatsAppSays(&whatsapp.Failure{Kind: whatsapp.KindOf(one.Code), Code: one.Code}),
		"last_error_at": date.Now(ctx),
	})

	return err
}

// Verify is what somebody types at the service, which sends it to see whether the address is of this server.
func Verify(ctx context.Context, channel string) string {
	sum := hmac.New(sha256.New, []byte(services.From(ctx).Settings.Key))
	sum.Write([]byte("mad-dash whatsapp verify " + channel))

	return hex.EncodeToString(sum.Sum(nil)[:16])
}
