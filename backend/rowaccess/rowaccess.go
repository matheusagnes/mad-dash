// Package rowaccess tells when a member may only read part of the rows of a data source.
//
// Once an organization protects one data source, every other one it has is suspect: it may
// reach the same database by another way. So nobody below administrator reads a source, or
// changes one, until an administrator reviewed exactly the settings it has now.
package rowaccess

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"path/filepath"
	"strings"

	"go.laravel.com/db"

	"app/api"
	"app/attributes"
	"app/engine/ordered"
	"app/models"
	"app/tenant"
)

// Enforced tells whether the organization protects any data source, or ever did: the one
// it protected may be in the trash while others that reach the same database are not.
func Enforced(ctx context.Context) (bool, error) {
	id := tenant.Organization(ctx).ID
	row, err := db.SelectOne[struct{ Enforced bool }](ctx, `SELECT
		EXISTS (SELECT 1 FROM organizations WHERE id = ? AND row_security_enforced = true)
		OR EXISTS (SELECT 1 FROM data_sources WHERE organization_id = ? AND row_security_enabled = true) AS enforced`, id, id)

	return row.Enforced, err
}

// Restricted tells whether the member may only read a source through its rules, and fails
// when they may not read it at all.
func Restricted(ctx context.Context, source *models.DataSource) (bool, error) {
	all := tenant.Role(ctx).Includes(models.Admin)
	enforced := false
	if !all {
		var err error
		if enforced, err = Enforced(ctx); err != nil {
			return false, err
		}
	}
	if enforced {
		isClosed, err := closed(ctx, source)
		if err != nil {
			return false, err
		}
		if isClosed {
			return false, Refused("row_scope_connection_review")
		}
		if source.RowSecurityEnabled {
			return true, nil
		}
	}
	hidden, ruled, err := ofLake(ctx, source)

	return len(hidden)+len(ruled) > 0, err
}

// closed tells of a source that no member reads while rows are protected, because nobody decided about
// it as it is now.
func closed(ctx context.Context, source *models.DataSource) (bool, error) {
	reviewed, err := Reviewed(source)

	return !reviewed || !source.RowSecurityEnabled && HoldsUploads(ctx, source), err
}

// Uncounted gives the sources that the member cannot be told the number of rows of: what
// they may not read is the difference.
func Uncounted(ctx context.Context, sources ...models.DataSource) (map[int64]bool, error) {
	if tenant.Role(ctx).Includes(models.Admin) {
		return nil, nil
	}
	enforced, err := Enforced(ctx)
	if err != nil {
		return nil, err
	}
	uncounted := map[int64]bool{}
	for i := range sources {
		source := &sources[i]
		if hidden, ruled, err := ofLake(ctx, source); err != nil {
			return nil, err
		} else if len(hidden)+len(ruled) > 0 {
			uncounted[source.ID] = true
		}
		if !enforced {
			continue
		}
		reviewed, err := Reviewed(source)
		if err != nil {
			return nil, err
		}
		uncounted[source.ID] = uncounted[source.ID] || source.RowSecurityEnabled || !reviewed || HoldsUploads(ctx, source)
	}

	return uncounted, nil
}

// MayUseCopies tells whether the member may read, make and know of the copies of rows that
// the product keeps. They have every row, and in an organization that protects a source any
// of the others may reach the same ones.
func MayUseCopies(ctx context.Context) (bool, error) {
	if tenant.Role(ctx).Includes(models.Admin) {
		return true, nil
	}
	enforced, err := Enforced(ctx)

	return err == nil && !enforced, err
}

// Ruled tells whether the member is somebody that the rules of the organization could be about.
func Ruled(ctx context.Context) (bool, error) {
	if tenant.Role(ctx).Includes(models.Admin) {
		return false, nil
	}

	return Enforced(ctx)
}

// Limited tells whether something may be hidden from the member: they are somebody that rules
// could be about, in an organization that has them, or the lake has tables for others. It is where
// to begin, and never a reason to close what does not read them.
func Limited(ctx context.Context) (bool, error) {
	if tenant.Role(ctx).Includes(models.Admin) {
		hidden, ruled, err := others(ctx)

		return len(hidden)+len(ruled) > 0, err
	}

	return Guarded(ctx)
}

// Guarded tells whether the organization has rules, or the lake has tables that are not for the
// member.
func Guarded(ctx context.Context) (bool, error) {
	enforced, err := Enforced(ctx)
	if err != nil || enforced {
		return enforced, err
	}
	hidden, ruled, err := others(ctx)

	return len(hidden)+len(ruled) > 0, err
}

// MustNotBeRuled refuses to whoever is, for what shows the models as they are written.
func MustNotBeRuled(ctx context.Context) error {
	ruled, err := Ruled(ctx)
	if err == nil && ruled {
		err = Refused("row_scope_hidden_parts")
	}

	return err
}

// MustReadAll refuses whoever is restricted. It is for queries that the rules cannot be
// written into, such as one that somebody typed.
func MustReadAll(ctx context.Context, source *models.DataSource) error {
	restricted, err := Restricted(ctx, source)
	switch {
	case err != nil || !restricted:
		return err
	case source.ByRole():
		_, err = Role(ctx, source) // the database looks at every query, whoever wrote it

		return err
	}

	return Refused("row_scope_prepared_query_required")
}

// Role is the one of the database that the member reads a source with, or empty for its login: the
// one of administrators, and of everybody where nothing chooses a role. Whoever should have one and
// does not reads nothing.
func Role(ctx context.Context, source *models.DataSource) (string, error) {
	if !source.ByRole() || tenant.Role(ctx).Includes(models.Admin) {
		return "", nil
	}
	if source.PerCustomer || tenant.UserID(ctx) == 0 {
		return "", Refused("row_scope_role_missing") // another database has other roles, and a visitor none
	}
	known, err := attributes.Of(ctx, tenant.UserID(ctx))
	if err != nil {
		return "", err
	}
	roles := known[*source.RoleAttribute]
	if len(roles) != 1 {
		return "", Refused("row_scope_role_missing")
	}

	return roles[0], nil
}

// MustManageSources refuses changes to data sources by anyone but administrators while
// rows are protected.
func MustManageSources(ctx context.Context) error {
	if tenant.Role(ctx).Includes(models.Admin) {
		return nil
	}
	enforced, err := Enforced(ctx)
	if err == nil && enforced {
		err = api.Fail(http.StatusForbidden, api.AuthForbidden,
			"Connection changes require an administrator while row security is in use.",
			map[string]string{"reason": "row_scope_connection_administration"})
	}

	return err
}

// Refused is the answer to who asks for more than the rules let anybody have.
func Refused(reason string) error {
	return api.Fail(http.StatusForbidden, api.AuthForbidden,
		"This operation is not authorized under the current row access policy.", map[string]string{"reason": reason})
}

// Reviewed tells whether an administrator reviewed the settings that the source has now.
func Reviewed(source *models.DataSource) (bool, error) {
	if source.RowSecurityConnectionHash == nil {
		return false, nil
	}
	fingerprint, err := Fingerprint(source)

	return fingerprint == *source.RowSecurityConnectionHash, err
}

// Fingerprint changes with anything that decides where a source connects and as whom. It
// uses the secrets as stored, still encrypted.
func Fingerprint(source *models.DataSource) (string, error) {
	var options any
	if source.Options != nil {
		var err error
		if options, err = ordered.Decode([]byte(*source.Options)); err != nil {
			return "", err
		}
	}
	settings := &ordered.Map{}
	for name, value := range map[string]any{
		"engine": source.Engine, "mode": source.Mode, "host": value(source.Host), "port": value(source.Port),
		"database": value(source.Database), "username": value(source.Username),
		"ssh_host": value(source.SSHHost), "ssh_port": value(source.SSHPort), "ssh_user": value(source.SSHUser),
		"ssh_use_key": source.SSHUseKey, "read_only": source.ReadOnly, "options": options,
		"password": value(source.Password), "credentials": value(source.Credentials),
		"ssh_password": value(source.SSHPassword), "ssh_private_key": value(source.SSHPrivateKey),
	} {
		settings.Set(name, value)
	}
	canonical, err := ordered.Canonical(settings)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)

	return hex.EncodeToString(sum[:]), nil
}

func value[T any](p *T) any {
	if p == nil {
		return nil
	}

	return *p
}

// HoldsUploads recognizes the file with the spreadsheets of the organization.
func HoldsUploads(ctx context.Context, source *models.DataSource) bool {
	if source.Engine != "sqlite" || source.Database == nil {
		return false
	}
	name := filepath.Join("uploads", "org_"+strings.ToLower(tenant.Organization(ctx).ULID)+".sqlite")
	is := func(path string) bool { return strings.HasSuffix(path, string(filepath.Separator)+name) }
	actual, err := filepath.EvalSymlinks(*source.Database)

	return is(*source.Database) || err == nil && is(actual)
}
