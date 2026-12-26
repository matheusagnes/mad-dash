// Package regions manages the maps that an organization made.
package regions

import (
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/engine/places"
	"app/input"
	"app/models"
	"app/tenant"
)

func Index(r *web.Request) *web.Response {
	found, err := tenant.Query[models.RegionMap](r).Select("ulid", "name", "places", "updated_at").OrderBy("name").Get[models.RegionMap](r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.RegionMapSummary, len(found))
	for i := range found {
		shown[i] = found[i].Summary()
	}

	return api.OK(shown)
}

func Store(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "required|string|max:80", tenant.Unique(r, "region_maps", "name", nil)),
		input.F("property", "required|string|max:200"),
		input.F("file", "required|string|max:5242880"),
	)
	if err != nil {
		return web.Fail(err)
	}
	count, err := tenant.Query[models.RegionMap](r).Count(r)
	if err != nil {
		return web.Fail(err)
	}
	if count >= models.MaxRegionMaps {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "There are too many maps.", map[string]int{"max": models.MaxRegionMaps}))
	}
	region, err := places.Clean([]byte(data.String("file")), data.String("property"))
	if err != nil {
		return web.Fail(err)
	}
	stored := models.RegionMap{Name: data.String("name"), Drawing: string(region.File), Places: region.Count(), CreatedBy: tenant.Author(r)}
	if err := tenant.Create(r, &stored); err != nil {
		return web.Fail(err)
	}

	return api.Created(stored.Summary())
}

func Update(r *web.Request) *web.Response {
	region, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("name", "required|string|max:80", tenant.Unique(r, "region_maps", "name", &region.ID))); err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, &region, db.Values{"name": data.String("name")}); err != nil {
		return web.Fail(err)
	}

	return api.OK(region.Summary())
}

// Destroy leaves the cards of the map without it, until it comes back from the trash.
func Destroy(r *web.Request) *web.Response {
	region, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, &region, db.Values{"deleted_at": date.Now(r), "deleted_by": tenant.Author(r)}); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func find(r *web.Request) (models.RegionMap, error) {
	return tenant.Query[models.RegionMap](r).WhereEq("ulid", r.PathValue("ulid")).First(r)
}
