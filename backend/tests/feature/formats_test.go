package feature_test

import (
	"net/http"
	"testing"

	"app/models"
	"app/tests"
)

func TestTheFormatsOfAnOrganizationReachEveryReader(t *testing.T) {
	c := clicking(t)
	owner, editor := c.client.WithToken(c.ana.Token), c.client.WithToken(c.eva.Token)
	bia := tests.Join(t, c.client, "bia@example.com", models.Owner, nil)
	const url = "/api/v1/organizations/current"
	weeks := c.card(by(map[string]any{"field": "day", "bucket": "week"}, "revenue"), map[string]any{"type": "bar"})
	days := c.card(by(map[string]any{"field": "day", "bucket": "day-of-week"}, "revenue"), map[string]any{"type": "table"})
	visit := c.link(weeks, days)
	shown := func() string { return c.client.Get(visit + weeks + "/render").AssertOK().Body }
	contains(t, shown(), "2026-01-05") // a Monday
	lacks(t, shown(), "2026-01-04")

	chosen := map[string]any{"formats": map[string]any{"firstWeekday": 0, "dates": "dmy", "numbers": "point"}}
	refused(t, editor.PatchJSON(url, chosen), http.StatusForbidden, "auth.forbidden")
	for _, wrong := range []map[string]any{{"firstWeekday": 7}, {"firstWeekday": -1}, {"dates": "<img src=x>"}, {"numbers": "comma-point"}} {
		owner.PatchJSON(url, map[string]any{"formats": wrong}).AssertStatus(http.StatusUnprocessableEntity)
	}
	owner.PatchJSON(url, chosen).AssertOK()

	const said = `"formats":{"firstWeekday":0,"dates":"dmy","numbers":"point"}`
	contains(t, editor.Get(url).AssertOK().Body, said)
	contains(t, c.client.Get(visit[:len(visit)-len("/widgets/")]).AssertOK().Body, said)
	lacks(t, c.client.WithToken(bia.Token).Get(url).AssertOK().Body, `"firstWeekday"`)
	contains(t, shown(), "2026-01-04")
	lacks(t, shown(), "2026-01-05")

	// The days that the notes have are Monday, Tuesday and Saturday.
	owner.PatchJSON(url, map[string]any{"formats": map[string]any{"firstWeekday": 6}}).AssertOK()
	var got []any
	for _, row := range readOpened(t, c.client.Get(visit+days+"/render")).Data.Block.Rows {
		got = append(got, row["day"])
	}
	if len(got) != 3 || got[0] != 6.0 || got[1] != 1.0 || got[2] != 2.0 {
		t.Errorf("the days are %v", got)
	}

	// Without a name of the chosen parts, nothing is said.
	owner.PatchJSON(url, map[string]any{"formats": nil}).AssertOK()
	lacks(t, owner.Get(url).AssertOK().Body, `"firstWeekday"`)
	contains(t, shown(), "2026-01-05")
}
