package seeders

import (
	"context"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/handlers/accounts"
	"app/models"
	"app/onboarding"
	"app/permissions"
	"app/samples"
	"app/services"
	"app/tenant"
)

// monitoring is what the isolated browser tests expect of an empty installation: a partner
// that owns two organizations, and somebody who only reads both. The connections were last
// checked two days ago, and nobody was given access to them.
func monitoring(ctx context.Context) error {
	now := date.Now(ctx)
	person := func(name, email string) (models.User, error) {
		user := models.User{Name: name, Email: email, EmailVerifiedAt: &now, Locale: "pt-BR"}

		return user, user.SetPassword(ctx, "local-monitoring-demo")
	}
	owner, err := person("Equipe Parceira", "monitor-owner@example.test")
	if err != nil {
		return err
	}
	viewer, err := person("Suporte Parceiro", "monitor-viewer@example.test")
	if err != nil {
		return err
	}
	if err := accounts.Open(ctx, &owner, "Loja Horizonte", "monitoring-0", ""); err != nil {
		return err
	}
	viewer.CurrentOrganizationID = owner.CurrentOrganizationID
	if err := model.Create(ctx, &viewer); err != nil {
		return err
	}
	clinic := models.Organization{Name: "Clínica Aurora", Slug: "monitoring-1"}
	if err := model.Create(ctx, &clinic); err != nil {
		return err
	}
	if err := model.Create(ctx, &models.Membership{OrganizationID: clinic.ID, UserID: owner.ID, Role: models.Owner, JoinedAt: &now}); err != nil {
		return err
	}
	for organization, status := range map[int64]string{*owner.CurrentOrganizationID: "offline", clinic.ID: "online"} {
		if err := model.Create(ctx, &models.Membership{OrganizationID: organization, UserID: viewer.ID, Role: models.Viewer, JoinedAt: &now}); err != nil {
			return err
		}
		if err := watched(ctx, organization, owner.ID, status, now.AddDate(0, 0, -2)); err != nil {
			return err
		}
	}

	return nil
}

// watched puts the example in an organization, with the last state of its connection.
func watched(ctx context.Context, organization, owner int64, status string, checked time.Time) error {
	member, err := tenant.Unscoped[models.Membership]("the seeder made the organization").
		WhereEq("organization_id", organization).WhereEq("user_id", owner).With("organization").First(ctx)
	if err != nil {
		return err
	}
	ctx = tenant.WithMembership(ctx, &member)
	may, err := permissions.Of(ctx)
	if err != nil {
		return err
	}
	if _, err := samples.Install(ctx, services.From(ctx).Databases, may, "pt-BR"); err != nil {
		return err
	}
	if _, err := onboarding.Change(ctx, may, (*onboarding.Progress).Start); err != nil {
		return err
	}
	_, err = tenant.Query[models.DataSource](ctx).
		Update(ctx, db.Values{"status": status, "last_checked_at": checked, "restricted": true})

	return err
}
