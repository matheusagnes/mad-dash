package content

import (
	"context"
	"net/http"

	"app/api"
	"app/tenant"
)

// MustBeTrusted refuses the assistant what no administrator answers for, in an organization that
// chose so.
func MustBeTrusted(ctx context.Context, stands bool) error {
	if stands || !tenant.Organization(ctx).Assistant().OnlyVerified {
		return nil
	}

	return api.Fail(http.StatusForbidden, api.AINotVerified, "In this organization the assistant only answers with verified models and dashboards, and this is not one.")
}
