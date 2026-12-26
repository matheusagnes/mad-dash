package content

import (
	"context"
	"net/http"

	"app/api"
	"app/models"
	"app/tenant"
)

// MustBeTrusted refuses the assistant what no administrator answers for, in an organization that
// chose so.
func MustBeTrusted(ctx context.Context, badges ...models.Verification) error {
	if !tenant.Organization(ctx).Assistant().OnlyVerified {
		return nil
	}
	for i := range badges {
		if badges[i].Stands() {
			return nil
		}
	}

	return api.Fail(http.StatusForbidden, api.AINotVerified, "In this organization the assistant only answers with verified models and dashboards, and this is not one.")
}
