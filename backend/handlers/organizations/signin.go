package organizations

import (
	"context"
	"encoding/json/v2"
	"maps"
	"net/netip"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/audit"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/services"
	"app/tenant"
)

type signInRules struct {
	RequireSecondFactor bool `json:"requireSecondFactor"`
	// WithoutSecondFactor are the members who would need one and have none.
	WithoutSecondFactor int            `json:"withoutSecondFactor"`
	AllowedIPs          []string       `json:"allowedIps"`
	OpenHours           []models.Hours `json:"openHours"`
	Timezone            string         `json:"timezone"` // of the hours
	RefusePasswords     bool           `json:"refusePasswords"`
	// SignOn is false when there is nothing but passwords. That rule waits then.
	SignOn bool    `json:"signOn"`
	You    visitor `json:"you"`
}

// visitor is where the administrator is, as the server sees it.
type visitor struct {
	Address string `json:"address"`
	// Network is what to allow for them. A machine changes its IPv6 address every day, but
	// not its network.
	Network string `json:"network"`
	// ProxyUnknown means that the address could be of a proxy in front of the server that
	// nobody told it about. Then everybody has the same one.
	ProxyUnknown bool `json:"proxyUnknown"`
}

func ShowSignInRules(r *web.Request) *web.Response {
	without, err := tenant.People(r).WhereNull("deactivated_at").
		WhereRaw(`(provision_source = ? OR user_id IN (SELECT id FROM users WHERE password <> '') OR user_id IN (SELECT user_id FROM social_accounts))`, models.LDAP).
		WhereNotIn("user_id", db.Table("second_factors").WhereNotNull("confirmed_at").Select("user_id")).
		Count(r)
	if err != nil {
		return web.Fail(err)
	}
	organization := tenant.Organization(r)
	you := visitor{Address: r.IP(), Network: r.IPNetwork()}
	if address, err := netip.ParseAddr(you.Address); err == nil && !services.From(r).Settings.BehindProxy {
		you.ProxyUnknown = address.IsPrivate() || address.IsLoopback() || address.IsLinkLocalUnicast()
	}

	other, err := access.SignOn(r, organization)
	if err != nil {
		return web.Fail(err)
	}

	zone, err := organization.Clock()
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(signInRules{
		RequireSecondFactor: organization.RequiresSecondFactor, WithoutSecondFactor: int(without),
		AllowedIPs: organization.Networks(), OpenHours: organization.Open(), Timezone: zone.String(),
		RefusePasswords: organization.RefusesPasswords, SignOn: other, You: you,
	})
}

func matching(name string, test func(text string) bool) input.Rule {
	return input.Rule{Name: name, Check: func(_ context.Context, value any) (bool, error) {
		text, ok := value.(string)

		return ok && test(text), nil
	}}
}

// UpdateSignInRules changes only the ones that were sent.
func UpdateSignInRules(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	clock := matching("clock", func(text string) bool { _, ok := models.Clock(text); return ok })
	data, err = data.Validate(r,
		input.F("requireSecondFactor", "sometimes|boolean"),
		input.F("allowedIps", "sometimes|list|max:100"),
		input.F("allowedIps.*", "required|string|max:64", matching("network", func(text string) bool { _, ok := models.Network(text); return ok })),
		input.F("openHours", "sometimes|list|max:7"),
		input.F("openHours.*.days", "required|list|min:1|max:7"),
		input.F("openHours.*.days.*", "required|integer|min:0|max:6"),
		input.F("openHours.*.from", "required|string", clock),
		input.F("openHours.*.to", "required|string", clock),
		input.F("refusePasswords", "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	changes := db.Values{}
	if data.Has("requireSecondFactor") {
		changes["requires_second_factor"] = data.Bool("requireSecondFactor")
	}
	if data.Has("allowedIps") {
		if changes["allowed_ips"], err = networks(r, data.Strings("allowedIps")); err != nil {
			return web.Fail(err)
		}
	}
	if data.Has("openHours") {
		if changes["open_hours"], err = hours(data); err != nil {
			return web.Fail(err)
		}
	}
	if data.Has("refusePasswords") {
		if changes["refuses_passwords"] = data.Bool("refusePasswords"); data.Bool("refusePasswords") {
			if err := mayRefusePasswords(r); err != nil {
				return web.Fail(err)
			}
		}
	}
	if len(changes) > 0 {
		details := audit.Details{"rules": slices.Sorted(maps.Keys(changes))}
		err := audit.Change(r, models.SignInRulesChanged, audit.OfOrganization(r), details, func(ctx context.Context) error {
			return model.Update(ctx, tenant.Organization(r), changes)
		})
		if err != nil {
			return web.Fail(err)
		}
	}

	return ShowSignInRules(r)
}

func broken(field, rule string) error {
	failures := &ordered.Map{}
	failures.Set(field, []any{rule})

	return api.Invalid(failures)
}

// networks writes each one in one way, and refuses a list without who asks: the next request
// would already be refused, also the one to undo it.
func networks(r *web.Request, texts []string) (any, error) {
	list := []string{}
	for _, text := range texts {
		network, _ := models.Network(text)
		written := network.String()
		if network.IsSingleIP() {
			written = network.Addr().String()
		}
		if !slices.Contains(list, written) {
			list = append(list, written)
		}
	}
	if len(list) == 0 {
		return nil, nil
	}
	if !models.Reaches(list, r.IP()) {
		return nil, broken("allowedIps", "own_address:"+r.IP())
	}

	return db.NewJSON(list), nil
}

func hours(data input.Data) (any, error) {
	var sent struct {
		OpenHours []models.Hours `json:"openHours"`
	}
	content, err := json.Marshal(data.All())
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(content, &sent); err != nil {
		return nil, err
	}
	if len(sent.OpenHours) == 0 {
		return nil, nil
	}

	return db.NewJSON(sent.OpenHours), nil
}

// mayRefusePasswords is for who would still be in afterwards.
func mayRefusePasswords(r *web.Request) error {
	other, err := access.SignOn(r, tenant.Organization(r))
	if err != nil {
		return err
	}
	if !other {
		return broken("refusePasswords", "no_sign_on")
	}
	if tenant.Role(r) != models.Owner && access.Personal(r.User[models.User]().Method) {
		return broken("refusePasswords", "own_session")
	}

	return nil
}
