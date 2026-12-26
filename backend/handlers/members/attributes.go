package members

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"go.laravel.com/web"

	"app/api"
	"app/attributes"
	"app/audit"
	"app/input"
	"app/models"
)

type attribute struct {
	Name   string        `json:"name"`
	Values []string      `json:"values"`
	Source models.Source `json:"source"`
	Used   bool          `json:"used"` // or another origin comes before this one
}

func ShowAttributes(r *web.Request) *web.Response {
	membership, err := byRoute(r)
	if err != nil {
		return web.Fail(err)
	}

	return showAttributes(r, membership.UserID)
}

func showAttributes(r *web.Request, user int64) *web.Response {
	given, err := attributes.Given(r, user)
	if err != nil {
		return web.Fail(err)
	}
	shown, seen := []attribute{}, map[string]bool{}
	for _, origin := range attributes.Origins {
		values := given[user][origin]
		for _, name := range slices.Sorted(maps.Keys(values)) {
			shown = append(shown, attribute{name, append([]string{}, values[name]...), origin, !seen[name]})
			seen[name] = true
		}
	}

	return api.OK(shown)
}

// UpdateAttributes replaces the ones that administrators wrote. The ones of a directory
// are not theirs to change, but a value written here is used in place of them.
func UpdateAttributes(r *web.Request) *web.Response {
	membership, err := byRoute(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("attributes", "present|array|list|max:"+strconv.Itoa(attributes.Most)),
		input.F("attributes.*", "required|array:name,values"),
		input.F("attributes.*.name", "required|string", input.Matching(attributes.IsName)),
		input.F("attributes.*.values", "present|array|list|max:"+strconv.Itoa(attributes.MostValues)),
		input.F("attributes.*.values.*", "required|string|max:"+strconv.Itoa(attributes.LongestText)),
	)
	if err != nil {
		return web.Fail(err)
	}
	given := attributes.Values{}
	sent, _ := data.Get("attributes")
	entries, _ := sent.([]any)
	for i, entry := range entries {
		one := input.NewData(entry)
		name := one.String("name")
		if _, twice := given[name]; twice {
			return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The request payload is invalid.",
				map[string][]string{"attributes." + strconv.Itoa(i) + ".name": {"distinct"}}))
		}
		given[name] = attributes.Text(one.Strings("values"))
	}
	// Only the names: a value may be the code of a customer.
	names := audit.Details{"attributes": slices.Sorted(maps.Keys(given))}
	err = audit.Change(r, models.MemberAttributed, audit.OfUser(membership.User), names, func(ctx context.Context) error {
		return attributes.Set(ctx, membership.UserID, models.Local, given)
	})
	if err != nil {
		return web.Fail(err)
	}

	return showAttributes(r, membership.UserID)
}

// IndexAttributes lists the names in use, for whoever writes a rule.
func IndexAttributes(r *web.Request) *web.Response {
	given, err := attributes.Given(r)
	if err != nil {
		return web.Fail(err)
	}
	people := map[string]int{}
	for _, origins := range given {
		for name, values := range attributes.Winning(origins) {
			if len(values) > 0 {
				people[name]++
			}
		}
	}
	type used struct {
		Name    string `json:"name"`
		Members int    `json:"members"`
	}
	shown := []used{}
	for _, name := range slices.Sorted(maps.Keys(people)) {
		shown = append(shown, used{name, people[name]})
	}

	return api.OK(shown)
}
