// Package monitoring shows to whoever takes care of several organizations which of them
// need attention.
package monitoring

import (
	"context"
	"net/http"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/audit"
	"app/input"
	"app/models"
	"app/monitoring"
	"app/tenant"
)

const pageSize = 25

type pageOf struct {
	Page         int         `json:"page"`
	PerPage      int         `json:"perPage"`
	Total        int         `json:"total"`
	ObservedAt   *string     `json:"observedAt"`
	Organization *identified `json:"organization,omitzero"`
}

type identified struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

// Index lists the organizations that let the person monitor them, with nothing but totals.
func Index(r *web.Request) *web.Response {
	data, err := read(r, input.F("search", "sometimes|nullable|string|max:100"), input.F("page", "sometimes|integer|min:1"))
	if err != nil {
		return web.Fail(err)
	}
	allowed, err := access.Memberships(r.User[models.User]()).WhereEq("operational_monitoring", true).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	ids := make([]int64, 0, len(allowed))
	for _, one := range allowed {
		refusal, err := access.Refusal(r, r.User[models.User](), &one)
		if err != nil {
			return web.Fail(err)
		}
		if refusal == "" {
			ids = append(ids, one.OrganizationID)
		}
	}
	page, err := model.Query[models.Organization]().WhereIn("id", ids).
		WhereContainsIf(data.String("search") != "", "name", data.String("search")).
		OrderBy("name").OrderBy("id").Paginate(r, r.Page(pageSize))
	if err != nil {
		return web.Fail(err)
	}
	found := page.Items()
	ids = make([]int64, len(found))
	for i := range found {
		ids[i] = found[i].ID
	}
	totals, err := monitoring.Sum(r, ids)
	if err != nil {
		return web.Fail(err)
	}
	type summary struct {
		identified
		*monitoring.Totals
	}
	shown := make([]summary, len(found))
	for i := range found {
		shown[i] = summary{identified{found[i].ULID, found[i].Name}, totals[found[i].ID]}
	}
	now := date.Now(r)

	return api.WithMeta(shown, pageOf{Page: page.CurrentPage(), PerPage: pageSize, Total: page.Total(), ObservedAt: api.Time(&now)})
}

// Show lists what the totals of the current organization count. The names take the same
// access as everywhere, besides the permission to monitor.
func Show(r *web.Request) *web.Response {
	if !tenant.Monitors(r) {
		return web.Fail(api.Fail(http.StatusNotFound, api.ResourceNotFound, "Monitoring authorization not found."))
	}
	states := []string{}
	for _, state := range monitoring.States {
		states = append(states, string(state))
	}
	data, err := read(r,
		input.F("category", "required", input.In(monitoring.Categories...)),
		input.F("state", "sometimes", input.In(append(states, "all")...)),
		input.F("search", "sometimes|nullable|string|max:100"),
		input.F("page", "sometimes|integer|min:1"),
	)
	if err != nil {
		return web.Fail(err)
	}
	all, err := monitoring.Details(r, data.String("category"))
	if err != nil {
		return web.Fail(err)
	}
	state, search, number := data.String("state"), strings.ToLower(strings.TrimSpace(data.String("search"))), 1
	if !data.Has("state") {
		state = string(monitoring.Attention)
	}
	if page := data.IntOrNil("page"); page != nil {
		number = int(min(*page, 1e9))
	}
	shown, total := []monitoring.Detail{}, 0
	for _, one := range all {
		if state != "all" && state != string(one.State) || !strings.Contains(strings.ToLower(one.Name), search) {
			continue
		}
		if total/pageSize == number-1 {
			shown = append(shown, one)
		}
		total++
	}
	now, organization := date.Now(r), tenant.Organization(r)

	return api.WithMeta(shown, pageOf{
		Page: number, PerPage: pageSize, Total: total, ObservedAt: api.Time(&now),
		Organization: &identified{organization.ULID, organization.Name},
	})
}

// Allow lets a member monitor the organization, or not any more. Nobody can by default,
// not even the owner.
func Allow(r *web.Request) *web.Response {
	data, err := read(r, input.F("enabled", "required|boolean"))
	if err != nil {
		return web.Fail(err)
	}
	membership, err := tenant.People(r).WhereNull("deactivated_at").
		WhereIn("user_id", db.Table("users").WhereEq("ulid", r.PathValue("userUlid")).WhereNull("deactivated_at").Select("id")).
		With("user").First(r)
	if db.IsNotFound(err) {
		err = api.Fail(http.StatusNotFound, api.ResourceNotFound, "Active member not found.")
	}
	if err != nil {
		return web.Fail(err)
	}
	membership.OperationalMonitoring = data.Bool("enabled")
	membership.MonitoringGrantedAt, membership.MonitoringGrantedBy = nil, nil
	if membership.OperationalMonitoring {
		membership.MonitoringGrantedAt, membership.MonitoringGrantedBy = new(date.Now(r)), tenant.Author(r)
	}
	details := audit.Details{"enabled": membership.OperationalMonitoring}
	err = audit.Change(r, models.MemberMonitoring, audit.OfUser(membership.User), details, func(ctx context.Context) error {
		return model.Save(ctx, &membership)
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		ULID                  string `json:"ulid"`
		OperationalMonitoring bool   `json:"operationalMonitoring"`
	}{membership.User.ULID, membership.OperationalMonitoring})
}

func read(r *web.Request, fields ...input.Field) (input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, err
	}

	return data.Validate(r, fields...)
}
