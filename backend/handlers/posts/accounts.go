package posts

import (
	"slices"

	"go.laravel.com/web"

	"app/api"
	"app/connectors"
	"app/customers"
	"app/engine/connector"
	"app/engine/social"
	"app/input"
	"app/models"
	"app/posting"
	"app/tenant"
)

type login struct {
	ULID        string  `json:"ulid"`
	Service     string  `json:"service"`
	Title       string  `json:"title"`
	Identity    *string `json:"identity"`
	Status      string  `json:"status"`
	ErrorReason *string `json:"errorReason"`
	RenewUntil  *string `json:"renewUntil"`
	Library     bool    `json:"library"`
}

func loginOf(l *models.PostLogin) login {
	shown := login{ULID: l.ULID, Service: l.Service, Title: l.Service, Identity: l.Identity, Status: l.Status, ErrorReason: l.ErrorReason, RenewUntil: api.Time(l.RenewUntil)}
	if service, err := posting.ServiceOf(l.Service); err == nil {
		shown.Title, shown.Library = service.Title, service.Library
	}

	return shown
}

func IndexLogins(r *web.Request) *web.Response {
	found, err := posting.Logins(r).OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]login, len(found))
	for i := range found {
		shown[i] = loginOf(&found[i])
	}

	return api.OK(shown)
}

// StartLogin gives the address where the person signs in to publish, or to choose files.
func StartLogin(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("service", "required|string|max:40"), input.F("login", "sometimes|nullable|string|max:26")); err != nil {
		return web.Fail(err)
	}
	service, err := posting.ServiceOf(data.String("service"))
	if err != nil {
		return web.Fail(err)
	}
	var again *models.PostLogin
	if ulid := data.String("login"); ulid != "" {
		if again, err = posting.FindLogin(r, ulid); err != nil {
			return web.Fail(err)
		}
		if again.Service != service.Name {
			return web.Fail(api.NotFound())
		}
	}
	address, err := posting.Begin(r, service, again)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(map[string]string{"url": address})
}

func FinishLogin(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("state", "required|string|max:200"), input.F("code", "sometimes|nullable|string|max:4000")); err != nil {
		return web.Fail(err)
	}
	made, err := posting.Finish(r, data.String("state"), data.String("code"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(loginOf(made))
}

func DestroyLogin(r *web.Request) *web.Response {
	found, err := posting.FindLogin(r, r.PathValue("login"))
	if err != nil {
		return web.Fail(err)
	}
	if err := posting.Disconnect(r, found); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

type available struct {
	Reference string `json:"reference"`
	Name      string `json:"name"`
	Added     bool   `json:"added"`
}

// Available lists the pages that a login opens.
func Available(r *web.Request) *web.Response {
	found, err := posting.FindLogin(r, r.PathValue("login"))
	if err != nil {
		return web.Fail(err)
	}
	profiles, err := posting.Available(r, found)
	if err != nil {
		return web.Fail(err)
	}
	had, err := tenant.Query[models.PostProfile](r).WhereEq("network", found.Service).Pluck[string](r, "reference")
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]available, len(profiles))
	for i, one := range profiles {
		shown[i] = available{one.ID, one.Name, slices.Contains(had, one.ID)}
	}

	return api.OK(shown)
}

type profile struct {
	ULID     string          `json:"ulid"`
	Network  string          `json:"network"`
	Name     string          `json:"name"`
	Customer *customers.Name `json:"customer"`
	Enabled  bool            `json:"enabled"`
	PerDay   int             `json:"perDay"`
	// Works is whether its account still lets us in.
	Works     bool    `json:"works"`
	LoginULID *string `json:"loginUlid"` // only for who may change it
}

func IndexProfiles(r *web.Request) *web.Response {
	found, err := posting.Profiles(r).OrderBy("network").OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := profiles(r, found)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func profiles(r *web.Request, found []models.PostProfile) ([]profile, error) {
	logins, err := tenant.Query[models.PostLogin](r).Get(r)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*models.PostLogin{}
	for i := range logins {
		byID[logins[i].ID] = &logins[i]
	}
	owners := make([]*int64, len(found))
	for i, one := range found {
		owners[i] = one.CustomerID
	}
	names, err := customers.Names(r, owners)
	shown := make([]profile, len(found))
	for i, one := range found {
		through := byID[one.PostLoginID]
		shown[i] = profile{ULID: one.ULID, Network: one.Network, Name: one.Name, Enabled: one.Enabled, PerDay: one.PerDay, Works: through != nil && through.Status != models.ConnectionReconnect}
		if one.CustomerID != nil {
			shown[i].Customer = names[*one.CustomerID]
		}
		if through != nil && tenant.Role(r).Includes(models.Admin) {
			shown[i].LoginULID = &through.ULID
		}
	}

	return shown, err
}

func oneProfile(r *web.Request, stored *models.PostProfile, answer func(any) *web.Response) *web.Response {
	shown, err := profiles(r, []models.PostProfile{*stored})
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown[0])
}

// StoreProfile takes in a page of a login. It begins turned off.
func StoreProfile(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("login", "required|string|max:26"), input.F("reference", "required|string|max:255"), input.F(customers.Field, "sometimes|nullable|string|max:26"))
	if err != nil {
		return web.Fail(err)
	}
	through, err := posting.FindLogin(r, data.String("login"))
	if err != nil {
		return web.Fail(err)
	}
	customer, err := customers.Chosen(r, data, nil, true)
	if err != nil {
		return web.Fail(err)
	}
	added, err := posting.AddProfile(r, through, data.String("reference"), customer)
	if err != nil {
		return web.Fail(err)
	}

	return oneProfile(r, added, api.Created)
}

func UpdateProfile(r *web.Request) *web.Response {
	stored, err := posting.FindProfile(r, r.PathValue("profile"))
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("enabled", "sometimes|boolean"), input.F("perDay", "sometimes|integer|min:1|max:500"), input.F(customers.Field, "sometimes|nullable|string|max:26"))
	if err != nil {
		return web.Fail(err)
	}
	var enabled *bool
	if data.Has("enabled") {
		enabled = new(data.Bool("enabled"))
	}
	var daily *int
	if sent := data.IntOrNil("perDay"); sent != nil {
		daily = new(int(*sent))
	}
	var customer **int64
	if data.Has(customers.Field) {
		chosen, err := customers.Chosen(r, data, stored.CustomerID, false)
		if err != nil {
			return web.Fail(err)
		}
		customer = &chosen
	}
	if err := posting.ChangeProfile(r, stored, enabled, daily, customer); err != nil {
		return web.Fail(err)
	}

	return oneProfile(r, stored, api.OK)
}

func DestroyProfile(r *web.Request) *web.Response {
	stored, err := posting.FindProfile(r, r.PathValue("profile"))
	if err != nil {
		return web.Fail(err)
	}
	if err := posting.RemoveProfile(r, stored); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Choices are what the network lets a profile choose now.
func Choices(r *web.Request) *web.Response {
	stored, err := posting.FindProfile(r, r.PathValue("profile"))
	if err != nil {
		return web.Fail(err)
	}
	found, err := posting.Choices(r, stored)
	if err != nil {
		return web.Fail(err)
	}
	if found == nil {
		found = map[string][]social.Choice{}
	}

	return api.OK(found)
}

func appOf(name string) *connector.OAuth {
	i := slices.IndexFunc(posting.Apps(), func(l *connector.OAuth) bool { return l.App == name })
	if i < 0 {
		return nil
	}

	return posting.Apps()[i]
}

func IndexApps(r *web.Request) *web.Response {
	shown := []*connectors.AppState{}
	for _, login := range posting.Apps() {
		state, err := posting.StateOf(r, login)
		if err != nil {
			return web.Fail(err)
		}
		shown = append(shown, state)
	}

	return api.OK(shown)
}

func UpdateApp(r *web.Request) *web.Response {
	login := appOf(r.PathValue("app"))
	if login == nil {
		return web.Fail(api.NotFound())
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("clientId", "required|string|max:255"), input.F("clientSecret", "sometimes|nullable|string|max:1000")); err != nil {
		return web.Fail(err)
	}
	if err := connectors.SaveApp(r, login, data.String("clientId"), data.String("clientSecret"), map[string]string{}); err != nil {
		return web.Fail(err)
	}
	state, err := posting.StateOf(r, login)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(state)
}

func DestroyApp(r *web.Request) *web.Response {
	login := appOf(r.PathValue("app"))
	if login == nil {
		return web.Fail(api.NotFound())
	}
	if err := connectors.ForgetApp(r, login); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
