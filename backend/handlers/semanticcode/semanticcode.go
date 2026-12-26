// Package semanticcode takes the models of an organization out as files, and applies files
// to them. mad-dash is not a git client: versions, reviews and merges belong to the
// repository of the customer.
package semanticcode

import (
	"bytes"
	"fmt"
	"io"

	"go.laravel.com/web"

	"app/api"
	"app/engine/modelcode"
	"app/input"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/services"
	"app/tenant"
)

// Archive has the same bytes for the same models.
func Archive(r *web.Request) *web.Response {
	if err := rowaccess.MustNotBeLimited(r); err != nil {
		return web.Fail(err)
	}
	code, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	files, err := code.Files(nil, nil)
	if err != nil {
		return web.Fail(err)
	}
	// The import ignores these, and whoever keeps the files sees that a model is missing.
	for _, slug := range code.Unreadable {
		files["models/"+slug+".unreadable.txt"] = "What is stored of this model cannot be read, so it is not in this archive.\n"
	}
	packed, err := files.Pack()
	if err != nil {
		return web.Fail(err)
	}

	return web.Attachment("mad-dash-models-"+tenant.Organization(r).Slug+".zip", bytes.NewReader(packed)).
		WithHeader("Cache-Control", "no-store, private")
}

// Plan writes nothing, not even the file: it is sent again to be applied.
func Plan(r *web.Request) *web.Response {
	if err := rowaccess.MustNotBeLimited(r); err != nil {
		return web.Fail(err)
	}
	_, plan, err := planOf(r)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(plan)
}

// Import makes the plan again, for the models may have changed since somebody read it.
func Import(r *web.Request) *web.Response {
	code, plan, err := planOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := code.Apply(r, plan); err != nil {
		return web.Fail(err)
	}
	plan.Applied = true

	return api.OK(plan)
}

func planOf(r *web.Request) (*semantic.Code, *modelcode.Plan, error) {
	data, err := input.Read(r)
	if err != nil {
		return nil, nil, err
	}
	data, err = data.Validate(r,
		input.F("file", fmt.Sprintf("required|file|max:%d", services.From(r).Settings.UploadKB)),
		input.F("prune", "sometimes|boolean"),
	)
	if err != nil {
		return nil, nil, err
	}
	file, err := data.File("file").Open()
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	archive, err := io.ReadAll(file)
	if err != nil {
		return nil, nil, err
	}
	files, err := modelcode.Unpack(archive)
	if err != nil {
		return nil, nil, err
	}

	code, err := read(r)
	if err != nil {
		return nil, nil, err
	}
	plan, err := code.Plan(files, data.Bool("prune"))

	return code, plan, err
}

func read(r *web.Request) (*semantic.Code, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, err
	}

	return semantic.ReadCode(r, may)
}
