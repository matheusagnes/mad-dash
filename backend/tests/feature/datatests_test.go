package feature_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"

	"app/mails"
	"app/models"
	"app/tests"
)

// expected is sales() with a segment, and a metric that is worked out from another.
func expected() map[string]any {
	definition := sales()
	definition["segments"] = []any{map[string]any{"name": "south", "filter": []any{map[string]any{"field": "region", "op": "=", "value": "south"}}}}
	definition["metrics"] = append(definition["metrics"].([]any), map[string]any{"name": "double", "expression": "revenue * 2"})

	return definition
}

// The database has 10 and 20 in the south, and 5 in the north.
func TestATestExpectsANumberOfAModel(t *testing.T) {
	w := tell(t, nil)
	url, _ := modeled(t, w.client, w.ana, w.source, expected())
	editor := w.client.WithToken(w.eva.Token)
	for name, test := range map[string]struct {
		about  map[string]any
		status string
		value  float64
	}{
		"a metric":                        {map[string]any{"metric": "revenue", "least": 35, "most": 35}, "passed", 35},
		"a metric over":                   {map[string]any{"metric": "revenue", "most": 34.5}, "broken", 35},
		"a metric under":                  {map[string]any{"metric": "revenue", "least": 35.5}, "broken", 35},
		"a metric that is worked out":     {map[string]any{"metric": "double", "least": 70}, "passed", 70},
		"a metric in a segment":           {map[string]any{"metric": "revenue", "segment": "south", "most": 30}, "passed", 30},
		"the rows":                        {map[string]any{"least": 3, "most": 3}, "passed", 3},
		"the rows of a segment":           {map[string]any{"segment": "south", "most": 0}, "broken", 2},
		"the rows of a segment, at least": {map[string]any{"segment": "south", "least": 1}, "passed", 2},
	} {
		test.about["name"] = name
		added := created[models.DataTestSummary](t, editor.PostJSON(url+"/tests", test.about))
		if added.Status != nil {
			t.Errorf("%s: nobody looked, and it is %s", name, *added.Status)
		}
		found := data[models.DataTestSummary](t, editor.PostJSON(url+"/tests/"+added.ULID+"/runs", nil).AssertOK())
		if found.Status == nil || *found.Status != test.status || found.Value == nil || *found.Value != test.value {
			t.Errorf("%s: %+v", name, found)
		}
	}
	if all := data[[]models.DataTestSummary](t, editor.Get(url+"/tests").AssertOK()); len(all) != 8 {
		t.Errorf("%d tests", len(all))
	}

	for _, wrong := range []map[string]any{
		{"metric": "nothing", "least": 1}, {"segment": "nothing", "least": 1}, {"metric": "revenue"}, {"least": 2, "most": 1},
		{"least": 1, "schedule": map[string]any{"kind": "daily", "hour": 25}},
	} {
		wrong["name"] = "Wrong"
		refused(t, editor.PostJSON(url+"/tests", wrong), http.StatusUnprocessableEntity, "data_test.invalid")
	}
}

func TestATestOfAModelIsForWhoMayEditIt(t *testing.T) {
	w := tell(t, nil)
	url, _ := modeled(t, w.client, w.ana, w.source, expected())
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	wish := map[string]any{"name": "Rows", "least": 1}
	owner := w.client.WithToken(w.ana.Token)
	added := ulidOf(t, owner.PostJSON(url+"/tests", wish).AssertStatus(http.StatusCreated).Body)
	tries := func(token string) []int {
		as, one := w.client.WithToken(token), url+"/tests/"+added

		return []int{
			as.Get(url + "/tests").Status, as.PostJSON(url+"/tests", wish).Status, as.PutJSON(one, wish).Status, as.PostJSON(one+"/runs", nil).Status, as.Delete(one).Status,
		}
	}
	for _, status := range tries(bia.Token) {
		if status != http.StatusNotFound {
			t.Errorf("another organization got %d", status)
		}
	}
	for _, status := range tries(leo.Token) {
		if status != http.StatusForbidden {
			t.Errorf("who only reads got %d", status)
		}
	}
	// The test of one model is not there for another.
	other, _ := modeled(t, w.client, w.ana, w.source, sales())
	owner.PostJSON(other+"/tests/"+added+"/runs", nil).AssertNotFound()

	// With rules for the rows there is not one number, and the one from before is not shown.
	if err := model.Update(w.client.Context(), &w.source, db.Values{"row_security_enabled": true}); err != nil {
		t.Fatal(err)
	}
	for _, status := range tries(w.eva.Token) {
		if status != http.StatusForbidden {
			t.Errorf("an editor got %d of a connection with rules", status)
		}
	}
	watch(t, w)
	contains(t, owner.Get(diagnosed+"tests").AssertOK().Body, `"data":[]`)
}

// watch lets the owner see how the things of the organization are.
func watch(t *testing.T, w *told) {
	t.Helper()
	w.client.WithToken(w.ana.Token).PutJSON("/api/v1/organizations/members/"+w.ana.User.ULID+"/operational-monitoring", map[string]any{"enabled": true}).AssertOK()
}

func TestATestThatBeginsToFailIsToldOnce(t *testing.T) {
	w := tell(t, nil)
	url, dataset := modeled(t, w.client, w.ana, w.source, expected())
	editor := w.client.WithToken(w.eva.Token)
	hourly := map[string]any{"kind": "interval", "minutes": 60}
	add := func(name string, change map[string]any) string {
		t.Helper()
		change["name"], change["schedule"] = name, hourly

		return ulidOf(t, editor.PostJSON(url+"/tests", change).AssertStatus(http.StatusCreated).Body)
	}
	add("Enough money", map[string]any{"metric": "revenue", "least": 30})
	add("Few orders", map[string]any{"most": 3})
	status := func() string {
		t.Helper()
		all := data[[]models.DataTestSummary](t, editor.Get(url+"/tests").AssertOK())
		found := []string{}
		for _, one := range all {
			if one.Status == nil {
				found = append(found, "nothing")
			} else {
				found = append(found, *one.Status)
			}
		}

		return strings.Join(found, " ")
	}
	look := func() {
		t.Helper()
		w.client.Travel(61 * time.Minute)
		w.client.Command("mad-dash:check-models").AssertSuccessful()
	}
	w.client.Command("mad-dash:check-models").AssertSuccessful()
	if got := status(); got != "nothing nothing" {
		t.Fatalf("before their time they are %s", got)
	}
	look()
	if got := status(); got != "passed passed" {
		t.Fatalf("they are %s", got)
	}
	w.sent.AssertQueuedTimes[mails.Account](0)

	// Both begin to fail at once: one email to each of the two people, with the names and no number.
	w.exec("DELETE FROM orders; INSERT INTO orders (region, total) VALUES ('south', 1), ('south', 1), ('south', 1), ('north', 1)")
	look()
	if got := status(); got != "broken broken" {
		t.Fatalf("they are %s", got)
	}
	w.sent.AssertQueuedTimes[mails.Account](2)
	for _, to := range []string{"ana@example.com", "eva@example.com"} {
		w.sent.AssertQueued(func(m mails.Account, email mail.QueuedEmail) bool {
			return email.HasTo(to) && m.Text[1] == "Enough money, Few orders" && strings.HasSuffix(m.URL, "/models/"+dataset.ULID+"/tests")
		})
	}
	watch(t, w)
	contains(t, w.client.WithToken(w.ana.Token).Get(diagnosed+"tests").AssertOK().Body, `"code":"test_broken"`)
	look()
	w.sent.AssertQueuedTimes[mails.Account](2)

	// It passes and fails again.
	w.exec("UPDATE orders SET total = 100")
	look()
	if got := status(); got != "passed broken" {
		t.Fatalf("they are %s", got)
	}
	w.exec("UPDATE orders SET total = 1")
	look()
	w.sent.AssertQueuedTimes[mails.Account](4)

	// What cannot be read is told too, and a model in the trash is left alone.
	w.exec("DELETE FROM orders WHERE region = 'north'; UPDATE orders SET total = 100")
	look()
	w.exec("ALTER TABLE orders RENAME TO gone")
	look()
	if got := status(); got != "failed failed" {
		t.Fatalf("they are %s", got)
	}
	w.sent.AssertQueuedTimes[mails.Account](6)
	w.exec("ALTER TABLE gone RENAME TO orders")
	owner := w.client.WithToken(w.ana.Token)
	owner.Delete(url).AssertNoContent()
	look()
	found, err := model.Query[models.DataTest]().Get(w.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range found {
		if *one.Status != models.TestFailed {
			t.Errorf("somebody looked at %s", one.Name)
		}
	}
}

// Whoever asks sees it on the screen, and at the hour of the test it is not news any more.
func TestATestThatFailsWhenSomebodyAsksIsToldToo(t *testing.T) {
	w := tell(t, nil)
	url, _ := modeled(t, w.client, w.ana, w.source, expected())
	editor := w.client.WithToken(w.eva.Token)
	wish := map[string]any{"name": "Few orders", "most": 1, "schedule": map[string]any{"kind": "interval", "minutes": 60}}
	one := url + "/tests/" + ulidOf(t, editor.PostJSON(url+"/tests", wish).AssertStatus(http.StatusCreated).Body)
	for range 2 {
		editor.PostJSON(one+"/runs", nil).AssertOK()
	}
	w.client.Travel(61 * time.Minute)
	w.client.Command("mad-dash:check-models").AssertSuccessful()
	w.sent.AssertQueuedTimes[mails.Account](2) // one to each of the two people
}

func TestAnotherExpectationForgetsWhatWasFound(t *testing.T) {
	w := tell(t, nil)
	url, _ := modeled(t, w.client, w.ana, w.source, expected())
	editor := w.client.WithToken(w.eva.Token)
	one := url + "/tests/" + ulidOf(t, editor.PostJSON(url+"/tests", map[string]any{"name": "Rows", "least": 4}).AssertStatus(http.StatusCreated).Body)
	editor.PostJSON(one+"/runs", nil).AssertOK()
	if named := data[models.DataTestSummary](t, editor.PutJSON(one, map[string]any{"name": "Orders", "least": 4}).AssertOK()); named.Status == nil || named.Name != "Orders" {
		t.Errorf("%+v", named)
	}
	if other := data[models.DataTestSummary](t, editor.PutJSON(one, map[string]any{"name": "Orders", "least": 3}).AssertOK()); other.Status != nil || other.Value != nil {
		t.Errorf("%+v", other)
	}

	// The metric that it was about is gone.
	editor.PutJSON(one, map[string]any{"name": "Orders", "metric": "double", "least": 3}).AssertOK()
	editor.PatchJSON(url, map[string]any{"definition": sales()}).AssertOK()
	if gone := data[models.DataTestSummary](t, editor.PostJSON(one+"/runs", nil).AssertOK()); gone.Status == nil || *gone.Status != "failed" || gone.Error == nil {
		t.Errorf("%+v", gone)
	}
	editor.Delete(one).AssertNoContent()
	contains(t, editor.Get(url+"/tests").AssertOK().Body, `"data":[]`)
}
