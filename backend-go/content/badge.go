package content

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
	"app/tenant"
)

// Verify gives the badge, or gives it again after the content changed.
func (s *Subject) Verify(ctx context.Context, note *string) error {
	now := date.Now(ctx)

	return s.badge(ctx, models.Verification{VerifiedAt: &now, VerifiedBy: tenant.Author(ctx), VerificationNote: note}, "verified")
}

func (s *Subject) Unverify(ctx context.Context) error {
	if s.VerifiedAt == nil {
		return nil
	}

	return s.badge(ctx, models.Verification{}, "unverified")
}

// badge does not count as a change of the content, so updated_at stays.
func (s *Subject) badge(ctx context.Context, badge models.Verification, action string) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		_, err := db.Table(tables[s.Kind]).WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("id", s.ID).
			Update(ctx, db.Values{
				"verified_at": badge.VerifiedAt, "verified_by": badge.VerifiedBy, "verification_note": badge.VerificationNote,
				"verification_revoked_at": nil, "verification_revoked_reason": nil,
			})
		if err != nil {
			return err
		}
		s.Verification = badge

		return tenant.Create(ctx, &models.VerificationEvent{
			SubjectType: s.Kind, SubjectID: s.ID, Action: action, Note: badge.VerificationNote,
			ActorID: tenant.Author(ctx), OccurredAt: date.Now(ctx),
		})
	})
}

var tables = map[models.Kind]string{models.DashboardKind: "dashboards", models.DatasetKind: "datasets"}
