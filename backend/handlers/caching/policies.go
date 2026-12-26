// Package caching is about answers that do not cost a query to the data source: for how
// long one is given again, and the tables that answer in place of the source.
package caching

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/content"
	"app/engine/ordered"
	"app/engine/schedule"
	"app/input"
	"app/models"
	"app/permissions"
	"app/services"
	"app/tenant"
)

type policies struct {
	Policy    *boards.Policy `json:"policy"`    // nil when it inherits one
	Effective *boards.Policy `json:"effective"` // the one that counts
}

func policiesOf(ctx context.Context, name string, stored *string, board *models.Dashboard, source *models.DataSource) (policies, error) {
	own, err := boards.PolicyOf(name, stored)
	if err != nil {
		return policies{}, err
	}
	effective, err := boards.PolicyFor(ctx, board, source)

	return policies{own, effective}, err
}

func answer(shown any, err error) *web.Response {
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func ShowOrganization(r *web.Request) *web.Response {
	return answer(policiesOf(r, "organization", tenant.Organization(r).CachePolicy, nil, nil))
}

func UpdateOrganization(r *web.Request) *web.Response {
	policy, err := policy(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, tenant.Organization(r), db.Values{"cache_policy": policy}); err != nil {
		return web.Fail(err)
	}

	return ShowOrganization(r)
}

func ShowDataSource(r *web.Request) *web.Response {
	source, _, err := find[models.DataSource](r)
	if err != nil {
		return web.Fail(err)
	}

	return answer(policiesOf(r, "datasource", source.CachePolicy, nil, source))
}

func UpdateDataSource(r *web.Request) *web.Response {
	source, may, err := find[models.DataSource](r)
	if err == nil {
		err = may.MustEdit(models.DataSourceSubject, source.ID)
	}
	if err != nil {
		return web.Fail(err)
	}
	policy, err := policy(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, source, db.Values{"cache_policy": policy}); err != nil {
		return web.Fail(err)
	}

	return answer(policiesOf(r, "datasource", source.CachePolicy, nil, source))
}

func ShowDashboard(r *web.Request) *web.Response {
	board, _, err := find[models.Dashboard](r)
	if err != nil {
		return web.Fail(err)
	}

	return showDashboard(r, board)
}

func showDashboard(ctx context.Context, board *models.Dashboard) *web.Response {
	found, err := policiesOf(ctx, "dashboard", board.CachePolicy, board, nil)

	return answer(struct {
		policies
		WarmedAt *string `json:"warmedAt"`
	}{found, api.Time(board.CacheWarmedAt)}, err)
}

func UpdateDashboard(r *web.Request) *web.Response {
	board, err := editableDashboard(r)
	if err != nil {
		return web.Fail(err)
	}
	policy, err := policy(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, board, db.Values{"cache_policy": policy}); err != nil {
		return web.Fail(err)
	}

	return showDashboard(r, board)
}

// WarmDashboard asks for the numbers of the dashboard while the editor waits.
func WarmDashboard(r *web.Request) *web.Response {
	board, err := editableDashboard(r)
	if err != nil {
		return web.Fail(err)
	}
	warmed, err := boards.Warm(r, board)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		*boards.Warmed
		WarmedAt *string `json:"warmedAt"`
	}{warmed, api.Time(board.CacheWarmedAt)})
}

type clearing struct {
	ClearedAt *string `json:"clearedAt"`
}

// clear leaves aside everything kept until now, for what is written on the row. The next one
// to look at each number asks the database for it.
func clear[M any](r *web.Request, row *M, updated time.Time) *web.Response {
	// The database may keep whole seconds, and what was answered in this one goes too.
	at := date.Now(r).Truncate(time.Second).Add(time.Second)
	if err := model.Update(r, row, db.Values{"cache_cleared_at": at, "updated_at": updated}); err != nil {
		return web.Fail(err)
	}

	return api.OK(clearing{api.Time(&at)})
}

func ClearOrganization(r *web.Request) *web.Response {
	organization := tenant.Organization(r)

	return clear(r, organization, organization.UpdatedAt)
}

func ClearDataSource(r *web.Request) *web.Response {
	source, may, err := find[models.DataSource](r)
	if err == nil {
		err = may.MustEdit(models.DataSourceSubject, source.ID)
	}
	if err != nil {
		return web.Fail(err)
	}

	return clear(r, source, source.UpdatedAt)
}

func ClearDashboard(r *web.Request) *web.Response {
	board, err := editableDashboard(r)
	if err != nil {
		return web.Fail(err)
	}

	return clear(r, board, board.UpdatedAt)
}

func editableDashboard(r *web.Request) (*models.Dashboard, error) {
	board, may, err := find[models.Dashboard](r)
	if err != nil {
		return nil, err
	}

	return board, may.MustEditContent(permissions.Place{Collection: board.CollectionID})
}

func find[M any](r *web.Request) (*M, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	found, err := content.Find[M](r, may, r.PathValue("ulid"))

	return found, may, err
}

// policy reads the one that was sent. It is null to inherit, which has to be said: leaving
// it out is a mistake.
func policy(r *web.Request) (*string, error) {
	data, err := input.Read(r)
	if err != nil {
		return nil, err
	}
	if data, err = data.Validate(r, input.F("policy", "present|nullable|array")); err != nil {
		return nil, err
	}
	sent, _ := data.Get("policy")
	if sent == nil {
		return nil, nil
	}
	object, _ := sent.(*ordered.Map)
	if object == nil {
		object = &ordered.Map{}
	}

	mode, _ := object.Get("mode")
	name, _ := mode.(string)
	policy := models.CachePolicy{Mode: name}
	switch name {
	case "ttl", "scheduled":
		policy.TTL = int64(services.From(r).Settings.CacheAge.Seconds())
		if written, _ := object.Get("ttlS"); written != nil {
			var ok bool
			if policy.TTL, ok = written.(int64); !ok || policy.TTL < 0 {
				return nil, invalidPolicy("ttlS", "The cache TTL must be a non-negative number of seconds.")
			}
		}
	case "adaptive":
		const usual, most = 60, 10_000

		policy.Times = usual
		if written, _ := object.Get("times"); written != nil {
			var ok bool
			if policy.Times, ok = written.(int64); !ok || policy.Times < 1 || policy.Times > most {
				return nil, invalidPolicy("times", "The number of times must be between 1 and 10000.")
			}
		}
	case "off":
	default:
		return nil, invalidPolicy("mode", "Cache mode must be one of: off, ttl, adaptive, scheduled.")
	}
	if name == "scheduled" {
		written, _ := object.Get("schedule")
		when, err := schedule.Parse(written)
		if err != nil {
			return nil, scheduled(err, api.CachePolicyInvalid)
		}
		policy.Schedule = &when
	}
	stored, err := json.Marshal(policy)

	return new(string(stored)), err
}

func invalidPolicy(field, message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.CachePolicyInvalid, message, map[string]string{"field": field})
}

// scheduled says with a code of the client what is wrong with a schedule.
func scheduled(err error, code string) error {
	if wrong, ok := errors.AsType[*schedule.Invalid](err); ok {
		return api.Fail(http.StatusUnprocessableEntity, code, wrong.Message, map[string]string{"field": wrong.In("schedule")})
	}

	return err
}
