package organizations

import (
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/tenant"
)

type signInRules struct {
	RequireSecondFactor bool `json:"requireSecondFactor"`
	// WithoutSecondFactor are the members with a password that have none.
	WithoutSecondFactor int `json:"withoutSecondFactor"`
}

func ShowSignInRules(r *web.Request) *web.Response {
	without, err := tenant.People(r).WhereNull("deactivated_at").
		WhereIn("user_id", db.Table("users").WhereNe("password", "").Select("id")).
		WhereNotIn("user_id", db.Table("second_factors").WhereNotNull("confirmed_at").Select("user_id")).
		Count(r)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(signInRules{tenant.Organization(r).RequiresSecondFactor, int(without)})
}

func UpdateSignInRules(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("requireSecondFactor", "required|boolean"))
	if err != nil {
		return web.Fail(err)
	}
	organization := tenant.Organization(r)
	if err := model.Update(r, organization, db.Values{"requires_second_factor": data.Bool("requireSecondFactor")}); err != nil {
		return web.Fail(err)
	}

	return ShowSignInRules(r)
}
