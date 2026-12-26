// Package devices shows notices in the phones and computers where people asked for them. A notice
// goes to whom an email of the same message goes, so it tells nobody anything new.
package devices

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"strings"
	"sync"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/notify"
	"app/services"
	"app/tenant"
)

// Most is how many a person has.
const Most = 10

var ErrMost = errors.New("this person has enough devices")

// Pusher is who this installation is for the services of the browsers. Its key comes from the one
// of the installation, so there is nothing to configure; when that one changes, each browser asks
// again the next time that the studio opens in it.
func Pusher(ctx context.Context) (notify.Pusher, error) {
	settings := &services.From(ctx).Settings
	derived := hmac.New(sha256.New, []byte(settings.Key))
	derived.Write([]byte("notices of devices"))
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), derived.Sum(nil))

	return notify.Pusher{Key: key, Site: settings.StudioURL}, err
}

// Of are the ones of a person, the oldest first.
func Of(ctx context.Context, user int64) ([]models.PushDevice, error) {
	return model.Query[models.PushDevice]().WhereEq("user_id", user).OrderBy("id").Get(ctx)
}

// written gives what is stored of a browser that asks in the session of a person.
func written(ctx context.Context, user *models.User, name string, address notify.Device) (db.Values, string, error) {
	if err := address.Validate(); err != nil {
		return nil, "", err
	}
	text, err := json.Marshal(address)
	if err != nil {
		return nil, "", err
	}
	sealed, err := crypt.EncryptString(ctx, string(text))
	sum := sha256.Sum256([]byte(address.Endpoint))
	hash := hex.EncodeToString(sum[:])
	values := db.Values{"token_id": user.SessionID, "only_in": nil, "name": name, "address": sealed, "address_hash": hash}
	if user.OnlyIn != 0 {
		values["only_in"] = user.OnlyIn
	}

	return values, hash, err
}

// Add keeps the browser of the session that asks. One that is known changes hands: whoever is in
// it now is who sees what it shows.
func Add(ctx context.Context, user *models.User, name string, address notify.Device) (*models.PushDevice, error) {
	values, hash, err := written(ctx, user, name, address)
	if err != nil {
		return nil, err
	}

	return db.TransactionValue(ctx, func(ctx context.Context) (*models.PushDevice, error) {
		if _, err := model.Query[models.PushDevice]().WhereEq("address_hash", hash).Delete(ctx); err != nil {
			return nil, err
		}
		count, err := model.Query[models.PushDevice]().WhereEq("user_id", user.ID).Count(ctx)
		if err != nil {
			return nil, err
		}
		if count >= Most {
			return nil, ErrMost
		}
		device := models.PushDevice{UserID: user.ID, Address: values["address"].(string), AddressHash: hash}
		if err := model.Create(ctx, &device); err != nil {
			return nil, err
		}

		return &device, model.Update(ctx, &device, values)
	})
}

// Renew ties a device to the session that is in it now, so that ending that one ends its notices.
// It also takes the address that the browser has now.
func Renew(ctx context.Context, user *models.User, device *models.PushDevice, name string, address notify.Device) error {
	values, hash, err := written(ctx, user, name, address)
	if err != nil {
		return err
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := model.Query[models.PushDevice]().WhereEq("address_hash", hash).WhereNe("id", device.ID).Delete(ctx); err != nil {
			return err
		}

		return model.Update(ctx, device, values)
	})
}

// Send shows a notice in one device. It forgets the one that does not want any more.
func Send(ctx context.Context, device *models.PushDevice, notice notify.Notice, isUrgent bool) error {
	text, err := crypt.DecryptString(ctx, device.Address)
	var address notify.Device
	if err == nil {
		err = json.Unmarshal([]byte(text), &address)
	}
	if err != nil {
		// The key of the installation changed, and nobody can read it again.
		return errors.Join(err, model.Delete(ctx, device))
	}
	from, err := Pusher(ctx)
	if err != nil {
		return err
	}
	gone, failed := services.From(ctx).Sender.Push(ctx, from, address, notice, isUrgent)
	if gone {
		return errors.Join(failed, model.Delete(ctx, device))
	}
	values := db.Values{"last_sent_at": date.Now(ctx), "last_error": nil}
	if failed != nil {
		values = db.Values{"last_error": failed.Error()}
	}
	if _, err := model.Query[models.PushDevice]().WhereEq("id", device.ID).Update(ctx, values); err != nil {
		return err
	}

	return failed
}

// Tell shows a message in the devices of the people of the organization with these emails.
// Whatever goes wrong is only written in the log: the email is the one that counts.
func Tell(ctx context.Context, emails []string, m notify.Message) {
	found, err := reached(ctx, emails)
	if err != nil {
		slog.ErrorContext(ctx, "the devices of who receives a message were not found", "error", err)

		return
	}
	notice := notify.NoticeOf(ctx, m)
	const together = 5
	slots := make(chan struct{}, together)
	var all sync.WaitGroup
	for i := range found {
		slots <- struct{}{}
		all.Go(func() {
			defer func() { <-slots }()
			if err := Send(ctx, &found[i], notice, m.Kind == notify.Alert); err != nil {
				slog.WarnContext(ctx, "a notice was not shown", "device", found[i].ID, "error", err)
			}
		})
	}
	all.Wait()
}

func reached(ctx context.Context, emails []string) ([]models.PushDevice, error) {
	wanted := map[string]bool{}
	for _, email := range emails {
		wanted[strings.ToLower(email)] = true
	}
	if len(wanted) == 0 {
		return nil, nil
	}
	members, err := tenant.People(ctx).WhereNull("deactivated_at").With("user").Get(ctx)
	if err != nil {
		return nil, err
	}
	var users []int64
	for _, member := range members {
		if member.User != nil && member.User.DeactivatedAt == nil && wanted[strings.ToLower(member.User.Email)] {
			users = append(users, member.UserID)
		}
	}
	if len(users) == 0 {
		return nil, nil
	}

	return model.Query[models.PushDevice]().WhereIn("user_id", users).
		WhereRaw("(only_in IS NULL OR only_in = ?)", tenant.Organization(ctx).ID).OrderBy("id").Get(ctx)
}
