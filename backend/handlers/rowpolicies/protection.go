package rowpolicies

import (
	"context"
	"crypto/hmac"
	"net/http"
	"slices"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/attributes"
	"app/audit"
	"app/customers"
	"app/engine/transport"
	"app/input"
	"app/models"
	"app/rowaccess"
	"app/semantic"
	"app/tenant"
)

// Protect decides how members who are not administrators read a connection: by its rules,
// or the whole of it. The decision is about the settings that the connection has now, and
// about the rules that the administrator saw.
//
// Once one connection has rules, the others are closed until somebody says the same about
// them, since they may reach the same rows. So the request can also open others.
func Protect(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("mode", "required", input.In("rules", "roles", "open")),
		input.F("roleAttribute", "sometimes|nullable|string|max:64"),
		input.F("baseline", "required|string", input.Matching(digest.MatchString)),
		input.F("open", "sometimes|array|list|max:500"),
		input.F("open.*", "required|array:ulid,seal"),
		input.F("open.*.ulid", "required|string|size:26"),
		input.F("open.*.seal", "required|string", input.Matching(digest.MatchString)),
		input.F(customers.ConfirmField, "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	byRules := data.String("mode") != "open"
	var attribute *string
	if data.String("mode") == "roles" {
		attribute = new(data.String("roleAttribute"))
	}

	err = db.Transaction(r, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		source, err := tenant.Query[models.DataSource](ctx).WhereEq("ulid", r.PathValue("ulid")).First(ctx)
		if err != nil {
			return err
		}
		now, err := current(ctx, &source)
		if err != nil {
			return err
		}
		expected, err := now.baseline(ctx)
		if err != nil {
			return err
		}
		if !hmac.Equal([]byte(expected), []byte(data.String("baseline"))) {
			return stale("baseline_stale")
		}
		opened, err := decide(ctx, &source, byRules, attribute, "mode")
		if err != nil {
			return err
		}

		sent, _ := data.Get("open")
		for i, entry := range list(sent) {
			field, other := "open."+strconv.Itoa(i), input.NewData(entry)
			source, err := tenant.Query[models.DataSource](ctx).WhereEq("ulid", other.String("ulid")).First(ctx)
			if err != nil {
				return err
			}
			seal, err := sealOf(ctx, &source)
			if err != nil {
				return err
			}
			if source.ULID == r.PathValue("ulid") || source.RowSecurityEnabled || !hmac.Equal([]byte(seal), []byte(other.String("seal"))) {
				return fail(http.StatusConflict, field, "review_stale")
			}
			more, err := decide(ctx, &source, false, nil, field)
			if err != nil {
				return err
			}
			opened = append(opened, more...)
		}
		if err := customers.MustConfirm(opened, data.Bool(customers.ConfirmField)); err != nil {
			return err
		}
		if !byRules {
			return nil
		}

		return enforce(ctx, true)
	})
	if err != nil {
		return web.Fail(err)
	}

	return Show(r)
}

// enforce remembers that the organization protects its data, even without a connection that
// has rules.
func enforce(ctx context.Context, protects bool) error {
	_, err := db.Table("organizations").WhereEq("id", tenant.Organization(ctx).ID).Update(ctx, db.Values{"row_security_enforced": protects})

	return err
}

// decide gives what the people of customers would read whole from then on.
func decide(ctx context.Context, source *models.DataSource, byRules bool, attribute *string, field string) ([]customers.Whole, error) {
	switch {
	case attribute == nil:
	case !attributes.IsName(*attribute):
		return nil, invalid("roleAttribute", "attribute")
	case source.Engine != transport.Postgres:
		return nil, invalid(field, "roles_engine") // in the others, a query can leave its role, or keeps the login's
	case source.PerCustomer || rowaccess.HoldsUploads(ctx, source):
		return nil, invalid(field, "roles_source")
	}
	if !byRules && rowaccess.HoldsUploads(ctx, source) {
		// It has the spreadsheets of everybody, and some may not know of others.
		return nil, invalid(field, "uploads_need_rules")
	}
	fingerprint, err := rowaccess.Fingerprint(source)
	if err != nil {
		return nil, err
	}
	readers, err := customers.ReadersOf(ctx, source)
	if err != nil {
		return nil, err
	}
	before, err := customers.RowsOf(ctx, source)
	if err != nil {
		return nil, err
	}
	after := before
	after.ByRules = byRules && attribute == nil
	opened := after.Opened(&before, readers)
	starts, mode := byRules && !source.RowSecurityEnabled, "open"
	if byRules {
		mode = "rules"
	}
	if attribute != nil {
		mode = "roles"
	}
	err = model.Update(ctx, source, db.Values{"row_security_enabled": byRules, "role_attribute": attribute, "row_security_connection_hash": fingerprint})
	if err == nil {
		details := audit.Details{"mode": mode}
		if len(opened) > 0 {
			details["shared"] = len(opened)
		}
		err = audit.Record(ctx, models.ProtectionChanged, audit.OfDataSource(source), details)
	}
	if err != nil || !starts {
		return opened, err
	}

	return opened, semantic.ForgetCopies(ctx, source)
}

// sealOf names the settings of a connection as an administrator saw them.
func sealOf(ctx context.Context, source *models.DataSource) (string, error) {
	fingerprint, err := rowaccess.Fingerprint(source)
	if err != nil {
		return "", err
	}

	return sign(ctx, tenant.UserID(ctx), "connection", source.ID, fingerprint, source.RowSecurityEnabled)
}

// Unprotect lets everybody read what their access opens again, as if no connection had
// ever had rules. Every connection with rules has to be opened first, even in the trash.
func Unprotect(r *web.Request) *web.Response {
	err := db.Transaction(r, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		sources, err := tenant.WithTrash[models.DataSource](ctx).Get(ctx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(sources, func(s models.DataSource) bool { return s.RowSecurityEnabled }) {
			return api.Fail(http.StatusConflict, api.ValidationFailed, "Open every connection that has rules first, even the ones in the trash.",
				map[string]string{"reason": "row_policy_connections_with_rules"})
		}

		if err := enforce(ctx, false); err != nil {
			return err
		}

		return audit.Record(ctx, models.ProtectionChanged, audit.OfOrganization(ctx), audit.Details{"mode": "off"})
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
