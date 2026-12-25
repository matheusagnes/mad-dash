// Package provisioning answers the directory of an organization, in SCIM.
package provisioning

import (
	"errors"
	"io"

	"go.laravel.com/web"

	"app/directory"
	"app/scim"
	"app/services"
)

func base(r *web.Request) scim.Base {
	return scim.Base(services.From(r).Settings.URL + "/scim/v2")
}

func page(r *web.Request) scim.Page {
	return scim.ReadPage(r.URL.Query(), services.From(r).Settings.SCIMPageSize)
}

func body(r *web.Request) (scim.Object, error) {
	content, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}

	return scim.ReadObject(content)
}

// fail puts the refusals of the directory in the words of the protocol.
func fail(err error) *web.Response {
	switch {
	case errors.Is(err, directory.ErrElsewhere):
		err = scim.Uniqueness("That address already has an account outside this directory. Invite the person to this organization instead.")
	case errors.Is(err, directory.ErrLastOwner):
		err = scim.Mutability("Refusing to deprovision the last owner of this organization — " +
			"transfer ownership first, or the workspace would be left with nobody able to administer it.")
	case errors.Is(err, directory.ErrNotManaged):
		err = scim.Mutability("The address of this account is not managed by this directory: " +
			"the person was not created by it, or also belongs to another organization.")
	}

	return web.Fail(err)
}

func Configuration(r *web.Request) *web.Response { return scim.Answer(base(r).Configuration()) }

func ResourceTypes(r *web.Request) *web.Response { return all(base(r).ResourceTypes()) }

func Schemas(r *web.Request) *web.Response { return all(base(r).Schemas()) }

func ResourceType(r *web.Request) *web.Response {
	for _, kind := range base(r).ResourceTypes() {
		if kind.ID == r.PathValue("id") {
			return scim.Answer(kind)
		}
	}

	return web.Fail(scim.NotFound("No such resource type."))
}

func Schema(r *web.Request) *web.Response {
	for _, schema := range base(r).Schemas() {
		if schema.ID == r.PathValue("id") {
			return scim.Answer(schema)
		}
	}

	return web.Fail(scim.NotFound("No such schema."))
}

func all[R any](resources []R) *web.Response {
	return scim.Answer(scim.Page{Start: 1}.List(resources, len(resources)))
}
