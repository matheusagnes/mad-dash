package feature_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/engine/block"
	"app/models"
	"app/tenant"
	"app/tests"
	"app/timelines"
)

// marked is a timeline with one event, which has the revenue of the north.
func (w *told) marked(as tests.Person) (timeline, event string) {
	w.t.Helper()
	by := w.client.WithToken(as.Token)
	timeline = timelinesURL + "/" + ulidOf(w.t, by.PostJSON(timelinesURL, map[string]any{"name": "Shop"}).AssertStatus(http.StatusCreated).Body)
	event = timelinesURL + "/events/" + ulidOf(w.t, by.PostJSON(timeline+"/events", map[string]any{
		"title": "A slow day", "at": "2027-01-12", "widget": w.widget, "point": "north",
	}).AssertStatus(http.StatusCreated).Body)

	return timeline, event
}

func TestAnEventKeepsTheNumberOfThatMoment(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	timeline, event := w.marked(w.eva)
	list := func(by tests.Person) string {
		t.Helper()

		return w.client.WithToken(by.Token).Get(timelinesURL + "/events").AssertOK().Body
	}
	contains(t, list(w.ana), `"number":{"label":"Revenue","value":5,`)
	w.exec("INSERT INTO orders (region, total) VALUES ('north', 100)")
	contains(t, list(w.ana), `"value":5,`)
	w.client.Travel(time.Hour) // the card shows the answer from before for some minutes, and so does the event

	// The number is of the card, with the filters of the dashboard, and never one that was typed.
	board := strings.TrimPrefix(w.board, dashboards+"/")
	refused(t, owner.PostJSON(timeline+"/events", map[string]any{"title": "x", "at": "2027-01-12", "widget": w.widget}), http.StatusUnprocessableEntity, "alert.metric_unavailable")
	refused(t, owner.PostJSON(timeline+"/events", map[string]any{"title": "x", "at": "2027-01-12", "widget": w.widget, "point": "west"}), http.StatusUnprocessableEntity, "alert.metric_unavailable")
	refused(t, owner.PostJSON(timeline+"/events", map[string]any{"title": "x", "at": "2027-01-12", "widget": w.widget, "metric": "secret", "point": "north"}), http.StatusUnprocessableEntity, "alert.metric_unavailable")
	contains(t, owner.PostJSON(timeline+"/events", map[string]any{
		"title": "x", "at": "2027-01-12", "widget": w.widget, "dashboard": board, "point": "north",
	}).AssertStatus(http.StatusCreated).Body, `"value":105,`)
	lacks(t, owner.PostJSON(timeline+"/events", map[string]any{"title": "typed", "at": "2027-01-12", "number": map[string]any{"value": 9}}).
		AssertStatus(http.StatusCreated).Body, `"number"`)

	contains(t, owner.PatchJSON(event, map[string]any{"title": "Slow"}).AssertOK().Body, `"value":5,`)
	refused(t, owner.PatchJSON(event, map[string]any{"widget": w.widget}), http.StatusUnprocessableEntity, "validation.failed")
	lacks(t, owner.PatchJSON(event, map[string]any{"widget": nil}).AssertOK().Body, `"number"`)
}

func TestWhoDoesNotSeeTheCardHasTheEventWithoutItsNumber(t *testing.T) {
	w := tell(t, nil)
	owner, editor := w.client.WithToken(w.ana.Token), w.client.WithToken(w.eva.Token)
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	timeline, event := w.marked(w.ana)
	events := func(person tests.Person) string {
		t.Helper()

		return w.client.WithToken(person.Token).Get(timelinesURL + "/events").AssertOK().Body
	}
	drawn := func(person tests.Person) *block.EventNumber {
		t.Helper()
		chart := &block.Line{XLabels: []string{"2027-01-11", "2027-01-12", "2027-01-13"}}
		b, err := timelines.Annotate(inside(w.client, person), chart, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := b.(*block.Line).Events; len(got) != 1 {
			t.Fatalf("drew %+v", got)
		} else {
			return got[0].Number
		}

		return nil
	}
	contains(t, events(leo), `"value":5,`)
	if drawn(w.eva) == nil {
		t.Error("the chart of who sees the card has no number")
	}
	refused(t, w.client.WithToken(leo.Token).PostJSON(timeline+"/events", map[string]any{"title": "x", "at": "2027-01-12", "widget": w.widget, "point": "north"}),
		http.StatusForbidden, "auth.forbidden")
	other := timelinesURL + "/" + ulidOf(t, w.client.WithToken(bia.Token).PostJSON(timelinesURL, map[string]any{"name": "Theirs"}).AssertStatus(http.StatusCreated).Body)
	refused(t, w.client.WithToken(bia.Token).PostJSON(other+"/events", map[string]any{"title": "x", "at": "2027-01-12", "widget": w.widget, "point": "north"}),
		http.StatusNotFound, "resource.not_found")

	folder := filed(t, w.client, w.ana, "Payroll")
	owner.PatchJSON(widgets+"/"+w.widget, map[string]any{"collectionUlid": folder}).AssertOK()
	restrict(t, w.client, w.ana, folder, "view")
	contains(t, events(w.ana), `"value":5,`)
	for _, person := range []tests.Person{w.eva, leo} {
		body := events(person)
		contains(t, body, "A slow day")
		lacks(t, body, `"number"`)
	}
	if drawn(w.eva) != nil {
		t.Error("the chart tells the number of a card that its reader does not see")
	}
	refused(t, editor.PostJSON(timeline+"/events", map[string]any{"title": "x", "at": "2027-01-12", "widget": w.widget, "point": "north"}),
		http.StatusNotFound, "resource.not_found")
	lacks(t, editor.PatchJSON(event, map[string]any{"title": "Slow"}).AssertOK().Body, `"number"`)
	contains(t, events(w.ana), `"value":5,`) // it was kept

	// Nor do they take it to where others would read it.
	mine := ulidOf(t, editor.PostJSON(timelinesURL, map[string]any{"name": "Mine"}).AssertStatus(http.StatusCreated).Body)
	refused(t, editor.PatchJSON(event, map[string]any{"timeline": mine}), http.StatusForbidden, "auth.forbidden")
	refused(t, editor.PostJSON(timeline+"/links/public", map[string]any{"numbers": true}), http.StatusForbidden, "auth.forbidden")
	editor.PostJSON(timeline+"/links/public", nil).AssertStatus(http.StatusCreated)
}

func TestANumberOfAllTheRowsIsNotOfWhoReadsSome(t *testing.T) {
	w := tell(t, nil)
	dataset, _ := w.branched()
	w.widget = w.make(map[string]any{"name": "Takings", "kind": "model", "datasetUlid": dataset, "spec": map[string]any{
		"query": map[string]any{"metrics": []string{"revenue"}, "dimensions": []any{map[string]any{"field": "branch"}}}, "display": map[string]any{"type": "bar"},
	}})
	timeline, _ := w.marked(w.ana)
	w.limit("north")
	contains(t, w.client.WithToken(w.ana.Token).Get(timelinesURL+"/events").AssertOK().Body, `"value":130,`)
	editor := w.client.WithToken(w.eva.Token)
	lacks(t, editor.Get(timelinesURL+"/events").AssertOK().Body, `"number"`)
	refused(t, editor.PostJSON(timeline+"/events", map[string]any{"title": "x", "at": "2027-01-12", "widget": w.widget, "point": "north"}),
		http.StatusForbidden, "auth.forbidden")

	// A visitor is somebody that no rule is about.
	token := linked(t, w.client.WithToken(w.ana.Token).PostJSON(timeline+"/links/public", map[string]any{"numbers": true})).Token
	lacks(t, w.client.Get(publicTimelines+token).AssertOK().Body, `"number"`)
}

func TestAGoalSaysInATimelineHowItEnded(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	owner := w.client.WithToken(w.ana.Token)
	timeline := ulidOf(t, owner.PostJSON(timelinesURL, map[string]any{"name": "Results"}).AssertStatus(http.StatusCreated).Body)
	goal := goals + "/" + w.aimed(dataset)
	mark := func() string {
		t.Helper()
		w.client.Command("mad-dash:mark-goals").AssertSuccessful()

		return w.client.WithToken(w.ana.Token).Get(timelinesURL + "/events").AssertOK().Body
	}
	contains(t, mark(), `"data":[]`) // nobody asked for it
	contains(t, owner.PatchJSON(goal, map[string]any{"timeline": timeline}).AssertOK().Body, `"timeline":{"ulid":"`+timeline+`"`)
	contains(t, mark(), `"data":[]`) // December ended more than a week ago

	// January wants 310, and has 1 + 2 + … + 31.
	w.arrive(time.Date(2027, 2, 1, 7, 30, 0, 0, time.UTC))
	contains(t, mark(), `"data":[]`) // the rows of the night may not be there
	owner = w.arrive(time.Date(2027, 2, 1, 8, 30, 0, 0, time.UTC))
	for range 2 {
		body := mark()
		contains(t, body, `"title":"Goal met: Team goal (`)
		contains(t, body, `"at":"2027-01-31"`)
		contains(t, body, `"value":496,`)
		contains(t, body, `"target":310,"state":"reached"`)
		if strings.Count(body, `"title"`) != 1 {
			t.Fatalf("it was written more than once: %s", body)
		}
	}

	// What somebody deleted is not written again.
	event := ulidOf(t, firstOf(t, owner.Get(timelinesURL+"/events").AssertOK().Body))
	owner.Delete(timelinesURL + "/events/" + event).AssertNoContent()
	contains(t, mark(), `"data":[]`)

	owner.PutJSON(goal+"/values", amounts("month", "2027-02-01", 28)).AssertOK()
	w.exec("INSERT INTO days VALUES ('2027-02-01', 9)")
	w.arrive(time.Date(2027, 3, 1, 8, 30, 0, 0, time.UTC))
	contains(t, mark(), `"title":"Goal missed: Team goal (`)
}

// firstOf makes the answer of a list look like the one of its first item.
// firstOf gives the first one of a list as an answer of its own.
func firstOf(t *testing.T, body string) string {
	t.Helper()
	var list struct {
		Data []jsontext.Value `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil || len(list.Data) == 0 {
		t.Fatalf("%v in %s", err, body)
	}

	return `{"data":` + string(list.Data[0]) + `}`
}

func TestWhoMaySayWhereAGoalEnds(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	owner, editor := w.client.WithToken(w.ana.Token), w.client.WithToken(w.eva.Token)
	goal := goals + "/" + w.aimed(dataset)
	folder := filed(t, w.client, w.ana, "Finance")
	board := arranged(t, w.client, w.ana, "Hidden")
	owner.PatchJSON(board, map[string]any{"collectionUlid": folder}).AssertOK()
	hidden := ulidOf(t, owner.PostJSON(timelinesURL, map[string]any{"name": "Hidden", "dashboard": strings.TrimPrefix(board, dashboards+"/")}).AssertStatus(http.StatusCreated).Body)
	restrict(t, w.client, w.ana, folder, "view")
	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	theirs := ulidOf(t, w.client.WithToken(bia.Token).PostJSON(timelinesURL, map[string]any{"name": "Theirs"}).AssertStatus(http.StatusCreated).Body)
	for _, ulid := range []string{hidden, theirs} {
		refused(t, editor.PatchJSON(goal, map[string]any{"timeline": ulid}), http.StatusUnprocessableEntity, "validation.failed")
	}
	owner.PatchJSON(goal, map[string]any{"timeline": hidden}).AssertOK()
	lacks(t, editor.Get(goal).AssertOK().Body, `"timeline"`)

	// It is written with what its author reads, and not after they lost it.
	open := ulidOf(t, owner.PostJSON(timelinesURL, map[string]any{"name": "Open"}).AssertStatus(http.StatusCreated).Body)
	editor.PatchJSON(goal, map[string]any{"timeline": open}).AssertOK()
	owner.PutJSON("/api/v1/datasources/"+w.source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	owner = w.arrive(time.Date(2027, 2, 1, 8, 30, 0, 0, time.UTC))
	w.client.Command("mad-dash:mark-goals").AssertSuccessful()
	contains(t, owner.Get(timelinesURL+"/events").AssertOK().Body, `"data":[]`)
	owner.PatchJSON(goal, map[string]any{"timeline": open}).AssertOK()
	w.client.Command("mad-dash:mark-goals").AssertSuccessful()
	contains(t, owner.Get(timelinesURL+"/events").AssertOK().Body, "Goal met")
}

// The title says whether it was met, so who may not know the number does not hear of the event.
func TestTheEndOfAGoalIsOnlyForWhoMayKnowIt(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	goal := goals + "/" + w.aimed(dataset)
	owner := w.client.WithToken(w.ana.Token)
	timeline := ulidOf(t, owner.PostJSON(timelinesURL, map[string]any{"name": "Results"}).AssertStatus(http.StatusCreated).Body)
	address := timelinesURL + "/" + timeline
	owner.PatchJSON(goal, map[string]any{"timeline": timeline}).AssertOK()
	owner.PostJSON(address+"/events", map[string]any{"title": "A holiday", "at": "2027-01-30"}).AssertStatus(http.StatusCreated)
	owner = w.arrive(time.Date(2027, 2, 1, 8, 30, 0, 0, time.UTC))
	w.client.Command("mad-dash:mark-goals").AssertSuccessful()
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	reader := w.client.WithToken(leo.Token)

	drawn := func(ctx context.Context) string {
		t.Helper()
		b, err := timelines.Annotate(ctx, &block.Line{XLabels: []string{"2027-01-30", "2027-01-31", "2027-02-01"}}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		var titles []string
		for _, event := range b.(*block.Line).Events {
			titles = append(titles, event.Title)
		}

		return strings.Join(titles, ", ")
	}
	list := reader.Get(timelinesURL + "/events").AssertOK().Body
	contains(t, list, "Goal met: Team goal")
	contains(t, list, `"value":496,`)
	contains(t, reader.Get(address).AssertOK().Body, `"eventsCount":2`)
	contains(t, drawn(inside(w.client, leo)), "Goal met: Team goal")

	hidden := func(who, body string) {
		t.Helper()
		contains(t, body, "A holiday")
		for _, sign := range []string{"Goal met", "Team goal", "Renamed", "496"} {
			if strings.Contains(body, sign) {
				t.Errorf("%s reads %q: %s", who, sign, body)
			}
		}
	}
	organization := w.client.Find[models.Organization](w.ana.Organization.ID)
	hidden("the chart of a visitor", drawn(tenant.WithOrganization(w.client.Context(), &organization)))
	token := linked(t, owner.PostJSON(address+"/links/public", map[string]any{"numbers": false})).Token
	hidden("a link without numbers", w.client.Get(publicTimelines+token).AssertOK().Body)
	owner.PostJSON(address+"/links/public", map[string]any{"numbers": true}).AssertOK()
	contains(t, w.client.Get(publicTimelines+token).AssertOK().Body, "Goal met: Team goal")

	owner.PutJSON("/api/v1/datasources/"+w.source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	list = owner.Get(timelinesURL + "/events?search=Goal").AssertOK().Body
	contains(t, list, "Goal met: Team goal")
	event := timelinesURL + "/events/" + ulidOf(t, firstOf(t, list))
	// Neither another title nor taking the number out makes it an event of everybody.
	owner.PatchJSON(event, map[string]any{"title": "Renamed", "widget": nil}).AssertOK()
	editor := w.client.WithToken(w.eva.Token)
	for who, by := range map[string]*laraveltest.Client{"a viewer": reader, "an editor": editor} {
		hidden(who, by.Get(timelinesURL+"/events").AssertOK().Body)
		contains(t, by.Get(timelinesURL+"/events").Body, `"total":1`)
		contains(t, by.Get(timelinesURL+"/events?search=Renamed").AssertOK().Body, `"data":[]`)
		contains(t, by.Get(address).AssertOK().Body, `"eventsCount":1`)
	}
	hidden("the chart of a viewer", drawn(inside(w.client, leo)))
	refused(t, editor.PatchJSON(event, map[string]any{"title": "Mine"}), http.StatusNotFound, "resource.not_found")
	refused(t, editor.Delete(event), http.StatusNotFound, "resource.not_found")
	refused(t, editor.PostJSON(address+"/links/public", nil), http.StatusForbidden, "auth.forbidden") // it goes on with numbers

	hidden("the files of the content", asFiles(t, w.client, w.ana)["timelines/results.yaml"])

	// Without the goal nobody can say who may know it.
	contains(t, owner.Get(timelinesURL+"/events").AssertOK().Body, "Renamed")
	owner.Delete(goal).AssertNoContent()
	hidden("the owner, without the goal,", owner.Get(timelinesURL+"/events").AssertOK().Body)
	hidden("a link, without the goal,", w.client.Get(publicTimelines+token).AssertOK().Body)
}
