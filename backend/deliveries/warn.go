package deliveries

import (
	"context"
	"log/slog"

	"app/appearance"
	"app/devices"
	"app/mailroom"
	"app/models"
	"app/notify"
	"app/services"
	"app/tenant"
)

// warn tells whoever saved a delivery that it stopped, only the first time that it does. When
// they are not a member any more, the owners of the organization are told.
func (t *try[M]) warn(ctx context.Context, saved *int64, what func() (name, path string, err error)) error {
	if t.state.Reason != "access" && t.state.Reason != "filters" || t.state.Reason == t.before {
		return nil
	}
	name, path, err := what()
	if err != nil {
		return ignoreMissing(err)
	}

	return TellStopped(ctx, notify.Stopped, saved, name, path)
}

// TellStopped writes to whoever made something that people outside get, or to the owners of the
// organization when they are not a member any more.
func TellStopped(ctx context.Context, kind notify.Kind, saved *int64, name, path string) error {
	members, err := tenant.People(ctx).WhereNull("deactivated_at").With("user").Get(ctx)
	if err != nil {
		return err
	}
	var author, owners []string
	for _, member := range members {
		if member.User == nil || member.User.DeactivatedAt != nil {
			continue
		}
		if saved != nil && member.UserID == *saved {
			author = []string{member.User.Email}
		}
		if member.Role == models.Owner {
			owners = append(owners, member.User.Email)
		}
	}
	if author == nil {
		author = owners
	}
	brand, err := appearance.Mail(ctx, tenant.Organization(ctx), nil)
	if err != nil {
		return err
	}
	envelope, err := mailroom.Envelope(ctx)
	if err != nil {
		return err
	}
	message := notify.Message{Kind: kind, Brand: brand, Envelope: envelope, Title: name, URL: services.From(ctx).Settings.StudioURL + path}
	for _, address := range author {
		result := services.From(ctx).Sender.Send(ctx, notify.Channel{
			Type: notify.Email, Enabled: true, Config: notify.Config{Recipients: []string{address}},
		}, message)
		if !result.OK {
			slog.WarnContext(ctx, "nobody was told that something stopped", "kind", kind, "of", path)
		}
	}
	devices.Tell(ctx, author, message)

	return nil
}
