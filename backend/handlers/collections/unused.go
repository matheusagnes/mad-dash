package collections

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/api"
	"app/content"
	"app/input"
	"app/monitoring"
	"app/permissions"
	"app/services"
)

type unused struct {
	// Counting is false where the installation does not write down what people open. Then
	// nobody can tell what is not used.
	Counting bool `json:"counting"`
	// CountedSince is when it began to. What was used only before is here too.
	CountedSince *string        `json:"countedSince"`
	Days         int            `json:"days"`
	Items        []content.Card `json:"items"`
	// More: there are others that did not fit in the list.
	More bool `json:"more"`
}

// Unused lists what nobody opened for a while and nothing else needs: dashboards without
// visits, cards that are on no dashboard and models without cards. What was changed in that time
// is not old enough to tell.
func Unused(r *web.Request) *web.Response {
	const shown = 200

	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("days", "sometimes|integer|between:30,365")); err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	counted := services.From(r).Settings.Usage
	found := unused{Counting: counted.Enabled, Days: 90, Items: []content.Card{}}
	if days := data.IntOrNil("days"); days != nil {
		found.Days = int(*days)
	}
	// What is forgotten cannot be told from what never was.
	if kept := int(counted.Age / (24 * time.Hour)); kept > 0 {
		found.Days = min(found.Days, kept)
	}
	if !counted.Enabled {
		return api.OK(found)
	}
	since, err := monitoring.Counted(r)
	if err != nil {
		return web.Fail(err)
	}
	found.CountedSince = api.Time(&since)
	all, err := monitoring.ReadContent(r)
	if err != nil {
		return web.Fail(err)
	}
	refs, err := all.Unused(r, date.Now(r).AddDate(0, 0, -found.Days))
	if err != nil {
		return web.Fail(err)
	}
	if found.Items, err = content.Cards(r, may, shown+1, refs); err != nil {
		return web.Fail(err)
	}
	if found.More = len(found.Items) > shown; found.More {
		found.Items = found.Items[:shown]
	}

	return api.OK(found)
}
