// Package onboarding answers about the first steps of a member in an organization.
package onboarding

import (
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/models"
	"app/onboarding"
	"app/permissions"
	"app/samples"
	"app/services"
)

func Show(r *web.Request) *web.Response {
	return answer(r, func(*onboarding.Progress) {})
}

func Start(r *web.Request) *web.Response { return answer(r, (*onboarding.Progress).Start) }

func Skip(r *web.Request) *web.Response { return answer(r, (*onboarding.Progress).Skip) }

func Reset(r *web.Request) *web.Response { return answer(r, (*onboarding.Progress).Reset) }

func Finish(r *web.Request) *web.Response {
	return answer(r, func(p *onboarding.Progress) { p.Finish(onboarding.Step(r.PathValue("step"))) })
}

func Intend(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("intent", "present|nullable", input.In(onboarding.Intents...)))
	if err != nil {
		return web.Fail(err)
	}

	return answer(r, func(p *onboarding.Progress) { p.Intent = data.StringOrNil("intent") })
}

func answer(r *web.Request, change func(*onboarding.Progress)) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	snapshot, err := onboarding.Change(r, may, change)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(snapshot)
}

// LoadSample makes the example of a small business, once.
func LoadSample(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("locale", "sometimes|required", input.In(models.Locales...)))
	if err != nil {
		return web.Fail(err)
	}
	locale := r.User[models.User]().Locale
	if data.Has("locale") {
		locale = data.String("locale")
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	sample, err := samples.Install(r, services.From(r).Databases, may, locale)
	if err != nil {
		return web.Fail(err)
	}
	snapshot, err := onboarding.Change(r, may, (*onboarding.Progress).LoadSample)
	if err != nil {
		return web.Fail(err)
	}

	type named struct {
		ULID string `json:"ulid"`
		Name string `json:"name"`
	}

	return api.WithMeta(map[string]any{
		"dataSource": named{sample.Source.ULID, sample.Source.Name},
		"dataset":    named{sample.Dataset.ULID, sample.Dataset.Name},
		"dashboard":  named{sample.Dashboard.ULID, sample.Dashboard.Name},
		"created":    sample.Created,
	}, map[string]any{"onboarding": snapshot})
}
