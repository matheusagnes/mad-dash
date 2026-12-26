package monitoring

import (
	"strconv"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/monitoring"
	"app/services"
)

// ShowContent tells administrators what of the content fails, is not used, is repeated or is
// broken.
func ShowContent(r *web.Request) *web.Response {
	longest := services.From(r).Settings.HistoryDays
	data, err := read(r,
		input.F("problem", "required", input.In("failing", "unused", "duplicated", "broken")),
		input.F("days", "sometimes|integer|between:1,"+strconv.Itoa(longest)),
	)
	if err != nil {
		return web.Fail(err)
	}
	problem, days := data.String("problem"), 7
	if problem == "unused" {
		days = longest
	}
	if n := data.IntOrNil("days"); n != nil {
		days = int(*n)
	}
	now := date.Now(r)
	since := now.AddDate(0, 0, -days)

	meta := struct {
		Total      int     `json:"total"`
		Days       int     `json:"days"`
		ObservedAt *string `json:"observedAt"`
		// CountedSince is of the ones that are not used: nil when nothing is counted.
		CountedSince *string `json:"countedSince"`
	}{Days: days, ObservedAt: api.Time(&now)}

	var found []monitoring.Finding
	if problem == "failing" {
		found, err = monitoring.Failing(r, since)
	} else {
		var content *monitoring.Content
		if content, err = monitoring.ReadContent(r); err != nil {
			return web.Fail(err)
		}
		switch problem {
		case "unused":
			counted, failed := monitoring.Counted(r)
			if failed != nil {
				return web.Fail(failed)
			}
			meta.CountedSince = api.Time(counted)
			if counted == nil {
				found = []monitoring.Finding{} // everything would look unused

				break
			}
			found, err = content.Unused(r, since)
		case "duplicated":
			found = content.Duplicated(r)
		case "broken":
			found, err = content.Broken(r)
		}
	}
	if err != nil {
		return web.Fail(err)
	}
	const most = 500

	meta.Total = len(found)

	return api.WithMeta(found[:min(len(found), most)], meta)
}

// IndexDeliveries lists every alert and report, whoever made them.
func IndexDeliveries(r *web.Request) *web.Response {
	data, err := read(r,
		input.F("kind", "sometimes|nullable", input.In("alert", "report")),
		input.F("show", "sometimes|nullable", input.In("attention", "ownerless", "paused")),
		input.F("search", "sometimes|nullable|string|max:100"),
		input.F("page", "sometimes|integer|min:1"),
	)
	if err != nil {
		return web.Fail(err)
	}
	all, err := monitoring.ReadDeliveries(r)
	if err != nil {
		return web.Fail(err)
	}
	kind, show, search := data.String("kind"), data.String("show"), strings.ToLower(strings.TrimSpace(data.String("search")))
	number := 1
	if page := data.IntOrNil("page"); page != nil {
		number = int(min(*page, 1e9))
	}
	shown, total := []monitoring.Delivery{}, 0
	for _, one := range all {
		switch {
		case kind != "" && kind != one.Kind,
			show == "attention" && one.Signal.State != monitoring.Attention,
			show == "ownerless" && one.Owner != nil,
			show == "paused" && one.Enabled,
			!strings.Contains(strings.ToLower(one.Resource.Name), search):
			continue
		}
		if total/pageSize == number-1 {
			shown = append(shown, one)
		}
		total++
	}
	now := date.Now(r)

	return api.WithMeta(shown, pageOf{Page: number, PerPage: pageSize, Total: total, ObservedAt: api.Time(&now)})
}

// ShowSecurity tells administrators what is open, and which protections are off.
func ShowSecurity(r *web.Request) *web.Response {
	all, err := monitoring.Security(r)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(all)
}
