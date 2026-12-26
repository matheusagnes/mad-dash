// Package spaces answers about the copies of the content that people change apart.
package spaces

import (
	"context"

	"go.laravel.com/web"

	"app/api"
	"app/contentcode"
	"app/input"
	"app/models"
	"app/spaces"
	"app/tenant"
)

type space struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
	// Organization is what to enter to work in it.
	Organization string   `json:"organization"`
	LeftOut      []string `json:"leftOut"`
	CreatedBy    *string  `json:"createdBy"`
	CreatedAt    *string  `json:"createdAt"`
}

func Index(r *web.Request) *web.Response {
	found, err := tenant.Query[models.Space](r).OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := show(r, found...)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func show(ctx context.Context, found ...models.Space) ([]space, error) {
	shown := make([]space, len(found))
	for i := range found {
		one := &found[i]
		copied, err := spaces.Of(ctx, one)
		if err != nil {
			return nil, err
		}
		shown[i] = space{ULID: one.ULID, Name: one.Name, Organization: copied.ULID, LeftOut: append([]string{}, one.LeftOut.V...), CreatedAt: api.Time(&one.CreatedAt)}
		if one.CreatedBy != nil {
			if shown[i].CreatedBy, err = spaces.Author(ctx, *one.CreatedBy); err != nil {
				return nil, err
			}
		}
	}

	return shown, nil
}

func Store(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("name", "required|string|max:60")); err != nil {
		return web.Fail(err)
	}
	made, err := spaces.Create(r, data.String("name"))
	if err != nil {
		return web.Fail(err)
	}
	shown, err := show(r, *made)
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(shown[0])
}

func Destroy(r *web.Request) *web.Response {
	found, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := spaces.Erase(r, found); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Enter lets another administrator in, who then switches to its organization.
func Enter(r *web.Request) *web.Response {
	found, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	organization, err := spaces.Enter(r, found)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		Organization string `json:"organization"`
	}{organization.ULID})
}

func find(r *web.Request) (*models.Space, error) {
	found, err := tenant.Query[models.Space](r).WhereEq("ulid", r.PathValue("ulid")).First(r)

	return &found, err
}

func choices(more ...input.Field) []input.Field {
	return append([]input.Field{
		input.F("to", "required", input.In(string(spaces.Home), string(spaces.Copy))),
		input.F("take", "sometimes|array|list|max:5000"),
		input.F("take.*", "string|max:300"),
	}, more...)
}

// Plan says what bringing the changes would do, and changes nothing.
func Plan(r *web.Request) *web.Response {
	found, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, choices()...); err != nil {
		return web.Fail(err)
	}
	compared, err := spaces.Compare(r, found, spaces.Direction(data.String("to")), data.Strings("take"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(compared)
}

// Bring applies the plan that somebody read.
func Bring(r *web.Request) *web.Response {
	found, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, choices(input.F("review", "required|string|max:128"), input.F("publish", "sometimes|boolean"))...); err != nil {
		return web.Fail(err)
	}
	brought, err := spaces.Bring(r, found, spaces.Direction(data.String("to")), data.Strings("take"),
		contentcode.Options{Publish: data.Bool("publish"), Review: data.String("review")})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(brought)
}
