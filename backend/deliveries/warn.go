package deliveries

import (
	"context"
	"log/slog"

	"app/appearance"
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
	name, path, err := what()
	if err != nil {
		return ignoreMissing(err)
	}
	brand, err := appearance.Mail(ctx, tenant.Organization(ctx), nil)
	if err != nil {
		return err
	}
	message := notify.Message{Kind: notify.Stopped, Brand: brand, Title: name, URL: services.From(ctx).Settings.StudioURL + path}
	for _, address := range author {
		result := services.From(ctx).Sender.Send(ctx, notify.Channel{
			Type: notify.Email, Enabled: true, Config: notify.Config{Recipients: []string{address}},
		}, message)
		if !result.OK {
			slog.WarnContext(ctx, "nobody was told that a delivery stopped", "of", t.column, "id", t.id)
		}
	}

	return nil
}
