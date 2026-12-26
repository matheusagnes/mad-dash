// Package solutions takes dashboards from one organization to another in a file.
package solutions

import (
	"bytes"
	"fmt"
	"io"
	"maps"

	"go.laravel.com/web"

	"app/api"
	"app/engine/failure"
	"app/engine/ordered"
	"app/input"
	"app/permissions"
	"app/rowaccess"
	"app/services"
	"app/solutions"
)

// Export gives the SQL in the file, to an editor who asked for it. No other answer has it.
func Export(r *web.Request) *web.Response {
	if err := rowaccess.MustNotBeLimited(r); err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("dashboard", "required|string|size:26")); err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	document, contents, err := solutions.Export(r, may, data.String("dashboard"))
	if err != nil {
		return web.Fail(err)
	}

	return web.Attachment(document.Key+".mad-dash.json", bytes.NewReader(contents)).
		WithHeader("Content-Type", "application/octet-stream").
		WithHeader("Cache-Control", "no-store, private")
}

type counts struct {
	Models     int `json:"models"`
	Widgets    int `json:"widgets"`
	Dashboards int `json:"dashboards"`
}

func Inspect(r *web.Request) *web.Response {
	document, _, err := read(r)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		Key     string             `json:"key"`
		Name    string             `json:"name"`
		Sources []solutions.Source `json:"sources"`
		Counts  counts             `json:"counts"`
	}{document.Key, document.Name, document.Sources, counts{len(document.Models), len(document.Widgets), len(document.Dashboards)}})
}

// Plan writes nothing, not even the file: it is sent again to be applied.
func Plan(r *web.Request) *web.Response {
	if err := rowaccess.MustNotBeLimited(r); err != nil {
		return web.Fail(err)
	}
	install, _, err := chosen(r)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	plan, err := install.Plan(r, may, []byte(services.From(r).Settings.Key))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(plan)
}

func Apply(r *web.Request) *web.Response {
	install, reviewed, err := chosen(r, input.F("reviewToken", "required|string|size:64"))
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	result, err := install.Apply(r, may, []byte(services.From(r).Settings.Key), reviewed)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(result)
}

func read(r *web.Request, more ...input.Field) (*solutions.Document, input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return nil, data, err
	}
	data, err = data.Validate(r, append(more, input.F("file", fmt.Sprintf("required|file|max:%d", solutions.MaxKB)))...)
	if err != nil {
		return nil, data, err
	}
	file, err := data.File("file").Open()
	if err != nil {
		return nil, data, err
	}
	defer file.Close()
	contents, err := io.ReadAll(file)
	if err != nil {
		return nil, data, err
	}
	document, err := solutions.Read(r, contents)

	return document, data, err
}

func chosen(r *web.Request, more ...input.Field) (install solutions.Install, reviewed string, err error) {
	document, data, err := read(r, append(more,
		input.F("mapping", "required|string|max:10000"),
		input.F("installationKey", "required", input.Matching(solutions.IsKey)),
	)...)
	if err != nil {
		return install, "", err
	}
	mapping, err := ordered.Decode([]byte(data.String("mapping")))
	named, ok := mapping.(*ordered.Map)
	if list, isList := mapping.([]any); isList && len(list) == 0 { // {} is read as one
		named, ok = &ordered.Map{}, true
	}
	if err != nil || !ok {
		return install, "", failure.New(failure.Invalid, "The connection mapping is invalid.", failure.Details("reason", "invalid_mapping"))
	}
	install.Mapping = maps.Collect(named.All())
	install.Document, install.Key = document, data.String("installationKey")

	return install, data.String("reviewToken"), nil
}
