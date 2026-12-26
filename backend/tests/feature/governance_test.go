package feature_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/tests"
)

const governance = "/api/v1/governance/"

// filed creates a collection through the API and returns its ULID.
func filed(t *testing.T, client *laraveltest.Client, as tests.Person, name string) string {
	t.Helper()

	return ulidOf(t, client.WithToken(as.Token).PostJSON("/api/v1/collections", map[string]any{"name": name}).
		AssertStatus(http.StatusCreated).Body)
}

func ulidOf(t *testing.T, body string) string {
	t.Helper()
	var answer struct {
		Data struct {
			ULID string `json:"ulid"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &answer); err != nil {
		t.Fatal(err)
	}

	return answer.Data.ULID
}

// listed are the names of what a list answers, in order.
func listed(t *testing.T, client *laraveltest.Client, as tests.Person, url string) []string {
	t.Helper()
	var answer struct {
		Data []struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(client.WithToken(as.Token).Get(url).AssertOK().Body), &answer); err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, item := range answer.Data {
		names = append(names, item.Name)
	}

	return names
}

func same(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestStarsPinsAndRecentsShowOnlyWhatOneMayKnowOf(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	open, secret := filed(t, client, ana, "Open"), filed(t, client, ana, "Secret")
	for _, collection := range []string{open, secret} {
		client.WithToken(leo.Token).PutJSON(governance+"favorites/collection/"+collection, nil).AssertOK()
		client.WithToken(ana.Token).PutJSON(governance+"pins/collection/"+collection, nil).AssertOK()
	}
	for id := range int64(2) {
		used := models.UsageEvent{
			OrganizationID: ana.Organization.ID, UserID: &leo.User.ID, Channel: models.StudioChannel, Kind: "dashboard_view",
			SubjectType: models.CollectionKind, SubjectID: id + 1, OccurredAt: time.Now().Add(time.Duration(id) * time.Minute),
		}
		if err := model.Create(client.Context(), &used); err != nil {
			t.Fatal(err)
		}
	}
	same(t, listed(t, client, leo, governance+"favorites"), "Secret", "Open")
	same(t, listed(t, client, leo, governance+"pins"), "Open", "Secret")
	same(t, listed(t, client, leo, governance+"recents"), "Secret", "Open")

	client.WithToken(ana.Token).PutJSON("/api/v1/collections/"+secret+"/access", map[string]any{"restricted": true}).AssertOK()
	for _, list := range []string{"favorites", "pins", "recents"} {
		same(t, listed(t, client, leo, governance+list), "Open")
		same(t, listed(t, client, bia, governance+list))
	}
	same(t, listed(t, client, leo, governance+"favorites?limit=1"), "Open") // the hidden one takes no place
	for _, person := range []tests.Person{leo, bia} {
		refused(t, client.WithToken(person.Token).PutJSON(governance+"favorites/collection/"+secret, nil), http.StatusNotFound, "resource.not_found")
	}
	refused(t, client.WithToken(leo.Token).PutJSON(governance+"pins/collection/"+open, nil), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(leo.Token).PutJSON(governance+"favorites/user/"+open, nil), http.StatusNotFound, "resource.not_found")
}

func TestAPageOfPins(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	var ulids []string
	for i := range 13 {
		ulids = append(ulids, filed(t, client, ana, fmt.Sprint("n", i)))
	}
	pin := func(i int) string { return governance + "pins/collection/" + ulids[i] }
	order := func(named ...int) {
		t.Helper()
		items := []any{}
		for _, i := range named {
			items = append(items, map[string]string{"type": "collection", "ulid": ulids[i]})
		}
		owner.PostJSON(governance+"pins/order", map[string]any{"items": items}).AssertOK()
	}
	for i := range 3 {
		owner.PutJSON(pin(i), nil).AssertOK()
	}

	order(2) // the others keep their order after it
	same(t, listed(t, client, ana, governance+"pins"), "n2", "n0", "n1")
	owner.PutJSON(pin(0), nil).AssertOK() // it is already here
	same(t, listed(t, client, ana, governance+"pins"), "n2", "n0", "n1")
	owner.Delete(pin(0)).AssertOK()
	owner.PutJSON(pin(0), nil).AssertOK()
	same(t, listed(t, client, ana, governance+"pins"), "n2", "n1", "n0")

	// Something is on one page at a time.
	inside := map[string]any{"collectionUlid": ulids[12]}
	owner.PutJSON(pin(2), inside).AssertOK()
	same(t, listed(t, client, ana, governance+"pins"), "n1", "n0")
	same(t, listed(t, client, ana, governance+"pins?collection="+ulids[12]), "n2")
	owner.PutJSON(pin(2), nil).AssertOK()
	same(t, listed(t, client, ana, governance+"pins"), "n1", "n0", "n2")

	for i := 3; i < 12; i++ {
		owner.PutJSON(pin(i), nil).AssertOK()
	}
	contains(t, owner.PutJSON(pin(12), nil).AssertStatus(http.StatusUnprocessableEntity).Body, "too_many_pins")
	owner.Delete("/api/v1/collections/" + ulids[5]).AssertNoContent()
	owner.PutJSON(pin(12), nil).AssertOK() // what is in the trash takes no place
}

func TestThePinsOfACollectionTakeTheRightToEditIt(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	page, item := filed(t, client, ana, "Page"), filed(t, client, ana, "Item")
	client.WithToken(ana.Token).PutJSON("/api/v1/collections/"+page+"/access", map[string]any{
		"restricted": true, "userIds": []string{eva.User.ULID}, "userPermissions": map[string]string{eva.User.ULID: "view"},
	}).AssertOK()
	pin, inside := governance+"pins/collection/"+item, map[string]any{"collectionUlid": page}
	client.WithToken(ana.Token).PutJSON(pin, inside).AssertOK()

	editor := client.WithToken(eva.Token)
	order := map[string]any{"collectionUlid": page, "items": []any{map[string]string{"type": "collection", "ulid": item}}}
	refused(t, editor.PutJSON(governance+"pins/collection/"+page, inside), http.StatusForbidden, "auth.forbidden")
	refused(t, editor.PostJSON(governance+"pins/order", order), http.StatusForbidden, "auth.forbidden")
	refused(t, editor.PutJSON(pin, nil), http.StatusForbidden, "auth.forbidden") // it would leave the page
	refused(t, editor.Delete(pin), http.StatusForbidden, "auth.forbidden")
	same(t, listed(t, client, eva, governance+"pins?collection="+page), "Item")
}

func TestABadgeIsNotAChangeOfTheContent(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	url, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	long := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	if _, err := model.Query[models.Dataset]().WhereEq("id", dataset.ID).Update(client.Context(), map[string]any{"updated_at": long}); err != nil {
		t.Fatal(err)
	}
	owner, badge := client.WithToken(ana.Token), governance+"verifications/dataset/"+dataset.ULID
	contains(t, owner.PutJSON(badge, map[string]any{"note": "Checked"}).AssertOK().Body, `"state":"verified"`)
	contains(t, owner.Get(url).AssertOK().Body, `"updatedAt":"`+long.Format("2006-01-02T15:04:05")+`+00:00"`)

	definition := sales()
	definition["metrics"] = append(definition["metrics"].([]any), map[string]any{"name": "orders", "agg": "count", "field": "*"})
	contains(t, owner.PatchJSON(url, map[string]any{"definition": definition}).AssertOK().Body, `"state":"stale"`)
	contains(t, owner.PutJSON(badge, nil).AssertOK().Body, `"state":"verified"`)
	owner.Delete(badge).AssertOK()
	owner.Delete(badge).AssertOK() // nothing more to write in the history
	var answer struct {
		Data struct {
			Events []struct {
				Action string `json:"action"`
			} `json:"events"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(owner.Get(badge).AssertOK().Body), &answer); err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, event := range answer.Data.Events {
		actions = append(actions, event.Action)
	}
	same(t, actions, "unverified", "verified", "expired", "verified")
}

func TestDeletingACollectionDoesNotOpenWhatWasInIt(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	owner := client.WithToken(ana.Token)
	url, _ := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	for _, restricted := range []bool{true, false} {
		collection := filed(t, client, ana, "Finance")
		if restricted {
			owner.PutJSON("/api/v1/collections/"+collection+"/access", map[string]any{"restricted": true}).AssertOK()
		}
		// The second one opens what the first left closed, so it has to be confirmed.
		owner.PatchJSON(url, map[string]any{"collectionUlid": collection, "confirmAccess": !restricted}).AssertOK()
		contains(t, owner.Get("/api/v1/collections/"+collection).AssertOK().Body, `"datasets":1`)
		owner.Delete("/api/v1/collections/" + collection).AssertNoContent()

		contains(t, owner.Get(url).AssertOK().Body, `"collection":null`)
		if restricted {
			refused(t, client.WithToken(leo.Token).Get(url), http.StatusNotFound, "resource.not_found")
		} else {
			client.WithToken(leo.Token).Get(url).AssertOK()
		}
	}
}
