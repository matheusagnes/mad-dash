package sso

import (
	"context"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/hostlogins"
	"app/input"
	"app/models"
	"app/tenant"
)

// mostHosts is how many own systems an organization may have: one for each, and another while the
// secret of one is changed.
const mostHosts = 20

type host struct {
	ULID          string   `json:"ulid"`
	Name          string   `json:"name"`
	Enabled       bool     `json:"enabled"`
	AddsPeople    bool     `json:"addsPeople"`
	OpensStudio   bool     `json:"opensStudio"`
	Can           []string `json:"can"`
	CreatedBy     *string  `json:"createdBy"`
	CreatedAt     *string  `json:"createdAt"`
	LastUsedAt    *string  `json:"lastUsedAt"`
	LastRefusal   *string  `json:"lastRefusal"`
	LastRefusedAt *string  `json:"lastRefusedAt"`
	// Secret is only there when it was just made.
	Secret string `json:"secret,omitzero"`
}

func present(h *models.HostLogin) host {
	shown := host{
		ULID: h.ULID, Name: h.Name, Enabled: h.Enabled, AddsPeople: h.AddsPeople, OpensStudio: h.OpensStudio, Can: append([]string{}, h.Can.V...),
		CreatedAt: api.Time(&h.CreatedAt), LastUsedAt: api.Time(h.LastUsedAt), LastRefusal: h.LastRefusal, LastRefusedAt: api.Time(h.LastRefusedAt),
	}
	if h.Creator != nil {
		shown.CreatedBy = &h.Creator.Name
	}

	return shown
}

// IndexHosts lists the own systems of the organization that say who somebody is.
func IndexHosts(r *web.Request) *web.Response {
	found, err := tenant.Query[models.HostLogin](r).With("creator").OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]host, len(found))
	for i := range found {
		shown[i] = present(&found[i])
	}

	return api.OK(shown)
}

func hostFields(presence string) []input.Field {
	return []input.Field{
		input.F("name", presence+"|string|max:120"),
		input.F("enabled", "sometimes|boolean"),
		input.F("addsPeople", "sometimes|boolean"),
		input.F("opensStudio", "sometimes|boolean"),
		input.F("can", "sometimes|array"),
		input.F("can.*", "required|string|distinct", input.In(models.HostAbilities...)),
	}
}

func fill(h *models.HostLogin, data input.Data) {
	if data.Has("name") {
		h.Name = data.String("name")
	}
	for field, value := range map[string]*bool{"enabled": &h.Enabled, "addsPeople": &h.AddsPeople, "opensStudio": &h.OpensStudio} {
		if data.Has(field) {
			*value = data.Bool(field)
		}
	}
	if data.Has("can") {
		h.Can.V = data.Strings("can")
	}
}

func about(h *models.HostLogin) audit.Details {
	return audit.Details{"type": "host", "enabled": h.Enabled, "addsPeople": h.AddsPeople, "opensStudio": h.OpensStudio, "can": h.Can.V}
}

// StoreHost is the only answer with the secret.
func StoreHost(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, hostFields("required")...); err != nil {
		return web.Fail(err)
	}
	h := &models.HostLogin{Enabled: true, Can: db.NewJSON([]string{}), CreatedBy: tenant.Author(r)}
	fill(h, data)
	secret, sealed, err := hostlogins.NewSecret(r)
	if err != nil {
		return web.Fail(err)
	}
	h.Secret = sealed
	err = audit.Change(r, models.KeyCreated, audit.Subject{Kind: audit.Key, Name: h.Name}, about(h), func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		count, err := tenant.Query[models.HostLogin](ctx).Count(ctx)
		if err != nil {
			return err
		}
		if count >= mostHosts {
			return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The organization has as many of these as it may.",
				map[string][]string{"name": {"too_many"}})
		}

		return tenant.Create(ctx, h)
	})
	if err != nil {
		return web.Fail(err)
	}
	h.Creator = r.User[models.User]()
	shown := present(h)
	shown.Secret = secret

	return api.Created(shown)
}

// UpdateHost ends the sessions that the system opened when it may do less than before.
func UpdateHost(r *web.Request) *web.Response {
	h, err := findHost(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, hostFields("sometimes|required")...); err != nil {
		return web.Fail(err)
	}
	could, opened := h.Can.V, h.OpensStudio
	fill(h, data)
	less := !h.Enabled || opened && !h.OpensStudio || slices.ContainsFunc(could, func(one string) bool { return !slices.Contains(h.Can.V, one) })
	err = audit.Change(r, models.KeyChanged, audit.Subject{Kind: audit.Key, Ref: h.ULID, Name: h.Name}, about(h), func(ctx context.Context) error {
		if less {
			if _, err := model.Query[models.AccessToken]().WhereEq("host_login_id", h.ID).Delete(ctx); err != nil {
				return err
			}
		}

		return model.Save(ctx, h)
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(present(h))
}

// DestroyHost ends the sessions that the system opened, which go with it.
func DestroyHost(r *web.Request) *web.Response {
	h, err := findHost(r)
	if err != nil {
		return web.Fail(err)
	}
	err = audit.Change(r, models.KeyRevoked, audit.Subject{Kind: audit.Key, Ref: h.ULID, Name: h.Name}, audit.Details{"type": "host"}, func(ctx context.Context) error {
		return model.Delete(ctx, h)
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func findHost(r *web.Request) (*models.HostLogin, error) {
	found, err := tenant.Query[models.HostLogin](r).WhereEq("ulid", r.PathValue("ulid")).With("creator").First(r)

	return &found, err
}
