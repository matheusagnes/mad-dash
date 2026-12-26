package connectors

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/appearance"
	"app/customers"
	"app/engine/connector"
	"app/mails"
	"app/models"
	"app/services"
	"app/tenant"
)

// after is the next time of a rhythm. One that was missed many times is caught up once.
func after(last, now time.Time, hours int) time.Time {
	step := time.Duration(max(1, hours)) * time.Hour
	if late := now.Sub(last); late >= 0 {
		return last.Add((late/step + 1) * step)
	}

	return last
}

// Tick asks for the accounts whose time has come, goes on with whatever a server left in the
// middle, and keeps the connections alive.
func Tick(ctx context.Context) error {
	now := date.Now(ctx)
	due, err := tenant.Unscoped[models.ConnectorAccount]("the schedule is of the whole installation, and each account is asked for in its organization").
		WhereEq("enabled", true).Where("next_at", "<=", now).OrderBy("next_at").Limit(1000).Get(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for i := range due {
		if err := askDue(ctx, &due[i], now); err != nil {
			failed = append(failed, err)
		}
	}

	// One without a workflow was left by a server that stopped between the two.
	reading, err := tenant.Unscoped[models.ConnectorRun]("each one goes on in its organization").WhereNotNull("slot").Get(ctx)
	if err != nil {
		return errors.Join(append(failed, err)...)
	}
	for i := range reading {
		ctx, err := within(ctx, reading[i].OrganizationID)
		if err == nil {
			err = launch(ctx, &reading[i])
		}
		if ignoreMissing(err) != nil {
			failed = append(failed, err)
		}
	}

	return errors.Join(append(failed, keepAlive(ctx, now), StartWaiting(ctx))...)
}

func askDue(ctx context.Context, account *models.ConnectorAccount, now time.Time) error {
	ctx, err := within(ctx, account.OrganizationID)
	if err != nil {
		return ignoreMissing(err)
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		// Whoever changes it first is who asks.
		count, err := tenant.Query[models.ConnectorAccount](ctx).WhereEq("id", account.ID).WhereEq("next_at", account.NextAt).
			Update(ctx, db.Values{"next_at": after(*account.NextAt, now, account.EveryHours)})
		if err != nil || count == 0 {
			return err
		}
		connection, err := tenant.Query[models.ConnectorConnection](ctx).WhereEq("id", account.ConnectorConnectionID).First(ctx)
		if err != nil || connection.Status == models.ConnectionReconnect {
			return ignoreMissing(err)
		}
		there, err := customers.Awake(ctx, tenant.Query[models.DataSource](ctx).WhereEq("id", account.DataSourceID)).Exists(ctx)
		if err != nil || !there {
			return err
		}
		tables, err := TablesOf(ctx, account.ID)
		if err != nil {
			return err
		}
		for i := range tables {
			if !tables[i].Enabled {
				continue
			}
			err := add(ctx, &tables[i], nil, models.RunScheduled, models.ConnectorProgress{})
			if refused, ok := errors.AsType[*api.Error](err); ok && refused.Code == api.ConnectorRunning {
				continue // the last one did not end yet
			}
			if err != nil {
				return err
			}
		}

		return nil
	})
}

// warning is how long before a connection ends somebody is told.
const warning = 7 * 24 * time.Hour

// keepAlive renews the connections that end if nobody uses them, long before it, and warns of
// the ones that only a person can renew.
func keepAlive(ctx context.Context, now time.Time) error {
	ending, err := tenant.Unscoped[models.ConnectorConnection]("each one is renewed in its organization").
		WhereIn("status", []string{models.ConnectionActive, models.ConnectionExpiring}).Where("renew_until", "<=", now.Add(90*24*time.Hour)).
		OrderBy("renew_until").Limit(1000).Get(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for i := range ending {
		ctx, err := within(ctx, ending[i].OrganizationID)
		if err == nil {
			err = keepOneAlive(ctx, &ending[i], now)
		}
		if ignoreMissing(err) != nil {
			failed = append(failed, err)
		}
	}

	return errors.Join(failed...)
}

func keepOneAlive(ctx context.Context, connection *models.ConnectorConnection, now time.Time) error {
	service := connector.Find(connection.Connector)
	if service == nil || service.Spec().Auth.OAuth == nil {
		return nil
	}
	left := connection.RenewUntil.Sub(now)
	if left <= 0 {
		return needsPerson(ctx, connection, models.ConnectionReconnect, "ended")
	}
	ends := *connection.RenewUntil
	kept, err := unseal(ctx, connection.Secret)
	if err != nil {
		return problem(ctx, connection, err)
	}
	if kept.Refresh != "" || service.Spec().Auth.OAuth.Longer != nil {
		began := connection.CreatedAt
		if connection.RenewedAt != nil {
			began = *connection.RenewedAt
		}
		if left > connection.RenewUntil.Sub(began)/2 {
			return nil
		}
		_, err := renew(ctx, connection, kept.Access)
		if err == nil {
			if connection.RenewUntil == nil || connection.RenewUntil.After(ends) {
				return model.Update(ctx, connection, db.Values{"status": models.ConnectionActive})
			}
		} else if connector.Is(err, connector.Unauthorized) {
			return problem(ctx, connection, err)
		}
		// Anything else may work the next time. If it does not, the person is told below.
	}
	if left <= warning {
		return needsPerson(ctx, connection, models.ConnectionExpiring, "")
	}

	return nil
}

// tell writes to who made a connection and to the administrators that it needs one of them.
func tell(ctx context.Context, connection *models.ConnectorConnection) error {
	return toPeople(ctx, connection.CreatedBy, func(brand mails.Brand, user *models.User) error {
		return mails.ConnectionNeedsYou(ctx, brand, user, tenant.Organization(ctx).Name, connection, services.From(ctx).Settings.StudioURL)
	})
}

// toPeople sends a message to who made something and to the administrators.
func toPeople(ctx context.Context, by *int64, send func(mails.Brand, *models.User) error) error {
	members, err := tenant.People(ctx).Get(ctx)
	if err != nil {
		return err
	}
	var people []int64
	for _, member := range members {
		if member.Role.Includes(models.Admin) || by != nil && *by == member.UserID {
			people = append(people, member.UserID)
		}
	}
	if len(people) == 0 {
		return nil
	}
	users, err := model.Query[models.User]().WhereIn("id", people).Get(ctx)
	if err != nil {
		return err
	}
	brand, err := appearance.Mail(ctx, tenant.Organization(ctx), nil)
	if err != nil {
		return err
	}
	var failed []error
	for i := range users {
		failed = append(failed, send(brand, &users[i]))
	}

	return errors.Join(failed...)
}

// Prune forgets the runs that are too old to matter, the sign-ins that nobody finished, and the
// credentials that came with a link and that nothing uses.
func Prune(ctx context.Context) error {
	now := date.Now(ctx)
	old := now.Add(-services.From(ctx).Settings.HistoryAge)
	_, err := tenant.Unscoped[models.ConnectorRun]("only by their age").WhereNull("open_table_id").Where("created_at", "<", old).Delete(ctx)
	if err != nil {
		return err
	}
	_, err = tenant.Unscoped[models.ConnectorHandshake]("only the ones that are over").Where("expires_at", "<", now).Delete(ctx)
	if err != nil {
		return err
	}

	return releaseIdle(ctx, now)
}
