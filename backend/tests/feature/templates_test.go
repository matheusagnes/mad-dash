package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
)

const patterns = "/api/v1/templates"

type copyMade struct {
	Customer  struct{ ULID, Name string }
	Status    string
	Reason    string
	Changed   []string
	Dashboard *struct{ ULID, Name string }
}

// stamp is a dashboard of the organization to copy for the customers.
type stamp struct {
	*clientele
	ulid, source, dataset, card string
}

func pattern(t *testing.T, a *clientele) *stamp {
	t.Helper()
	source := connect(t, a.client, a.ana, func(s *models.DataSource) { s.Name = "Pattern base" })
	run(t, *source.Database, "UPDATE orders SET region = 'house' || region")
	_, dataset := modeled(t, a.client, a.ana, source, sales())
	s := &stamp{clientele: a, source: source.ULID, dataset: dataset.ULID}
	s.card = a.made(widgets, map[string]any{"name": "By region", "kind": "model", "datasetUlid": dataset.ULID, "spec": tableOf("region", "revenue")})
	s.ulid = strings.TrimPrefix(arranged(t, a.client, a.ana, "Monthly", s.card), dashboards+"/")
	a.owner.PutJSON(patterns+"/"+s.ulid, map[string]any{"template": true}).AssertOK()

	return s
}

func outcomes(t *testing.T, answer *webtest.Response) map[string]copyMade {
	t.Helper()
	var shown struct{ Data []copyMade }
	if err := json.Unmarshal([]byte(answer.AssertOK().Body), &shown, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	found := map[string]copyMade{}
	for _, one := range shown.Data {
		found[one.Customer.ULID] = one
	}

	return found
}

func orders(of ...*customer) []any {
	list := []any{}
	for _, c := range of {
		list = append(list, map[string]any{"customerUlid": c.ulid})
	}

	return list
}

func (s *stamp) apply(of ...*customer) map[string]copyMade {
	s.t.Helper()

	return outcomes(s.t, s.owner.PostJSON(patterns+"/"+s.ulid+"/copies", map[string]any{"customers": orders(of...), "publish": true}))
}

// TestTenCustomersGetTheirOwnCopy: each one reads the connection of its customer.
func TestTenCustomersGetTheirOwnCopy(t *testing.T) {
	a := openClientele(t, nil)
	s := pattern(t, a)
	all := []*customer{a.kilo, a.zulu}
	for _, word := range []string{"alfa", "bravo", "charlie", "delta", "golf", "hotel", "india", "juliet"} {
		c := &customer{word: word, name: strings.ToUpper(word)}
		c.ulid = a.made(clients, map[string]any{"name": c.name})
		c.source = connect(t, a.client, a.ana, func(s *models.DataSource) { s.Name = word + " base" })
		run(t, *c.source.Database, "UPDATE orders SET region = '"+word+"' || region")
		a.owner.PatchJSON("/api/v1/datasources/"+c.source.ULID, map[string]any{"customerUlid": c.ulid}).AssertOK()
		all = append(all, c)
	}

	planned := outcomes(t, a.owner.PostJSON(patterns+"/"+s.ulid+"/plan", map[string]any{"customers": orders(all...)}))
	before := a.owner.Get(dashboards + "?perPage=100").AssertOK().Body
	for _, c := range all {
		if planned[c.ulid].Status != "created" || planned[c.ulid].Dashboard != nil {
			t.Errorf("the plan says %+v", planned[c.ulid])
		}
	}
	lacks(t, before, "Monthly\",\"slug\":\"monthly-2")

	copies := s.apply(all...)
	seen := map[string]bool{}
	for _, c := range all {
		a.client.Travel(time.Minute)
		one := copies[c.ulid]
		if one.Status != "created" || one.Dashboard == nil || seen[one.Dashboard.ULID] {
			t.Fatalf("%s got %+v", c.word, one)
		}
		seen[one.Dashboard.ULID] = true
		shown := a.owner.Get(dashboards + "/" + one.Dashboard.ULID).AssertOK().Body
		contains(t, shown, `"customer":{"ulid":"`+c.ulid+`"`)
		card := cardsOf(t, shown)[0]
		drawn := a.owner.Get(widgets + "/" + card + "/render?dash=" + one.Dashboard.ULID).AssertOK().Body
		contains(t, drawn, c.word+"south")
		for _, other := range all {
			if other != c {
				lacks(t, drawn, other.word+"south")
			}
		}
		lacks(t, drawn, "housesouth")
	}
	// It was published, so the people of the customer have it, and the others do not.
	a.as(a.pia).Get(dashboards + "/" + copies[a.kilo.ulid].Dashboard.ULID).AssertOK()
	a.as(a.quin).Get(dashboards + "/" + copies[a.kilo.ulid].Dashboard.ULID).AssertStatus(http.StatusNotFound)

	// Again, nothing changes.
	for word, one := range s.apply(all...) {
		if one.Status != "unchanged" {
			t.Errorf("%s again: %+v", word, one)
		}
	}
}

// TestATemplateChangesTheCopiesThatNobodyTouched keeps the ones that somebody did.
func TestATemplateChangesTheCopiesThatNobodyTouched(t *testing.T) {
	a := openClientele(t, nil)
	s := pattern(t, a)
	first := s.apply(a.kilo, a.zulu)
	kilo, zulu := first[a.kilo.ulid].Dashboard.ULID, first[a.zulu.ulid].Dashboard.ULID
	touched := cardsOf(t, a.owner.Get(dashboards+"/"+zulu).AssertOK().Body)[0]
	a.as(a.bob).PatchJSON(widgets+"/"+touched, map[string]any{"name": "Bob's own"}).AssertOK()

	show := func() string { return a.owner.Get(patterns + "/" + s.ulid).AssertOK().Body }
	lacks(t, show(), `"behind":true`)
	a.owner.PatchJSON(widgets+"/"+s.card, map[string]any{"name": "By place"}).AssertOK()
	if n := strings.Count(show(), `"behind":true`); n != 2 {
		t.Errorf("%d copies are behind: %s", n, show())
	}

	again := s.apply(a.kilo, a.zulu)
	if one := again[a.kilo.ulid]; one.Status != "updated" || !slices.Equal(one.Changed, []string{"By place"}) || one.Dashboard.ULID != kilo {
		t.Errorf("the copy that nobody touched: %+v", one)
	}
	if one := again[a.zulu.ulid]; one.Status != "kept" || one.Reason != "local_changes" || one.Dashboard.ULID != zulu {
		t.Errorf("the copy of Bob: %+v", one)
	}
	contains(t, a.owner.Get(widgets+"/"+touched).AssertOK().Body, "Bob's own")
	card := cardsOf(t, a.owner.Get(dashboards+"/"+kilo).AssertOK().Body)[0]
	contains(t, a.as(a.pia).Get(rendered(card, dashboards+"/"+kilo)).AssertOK().Body, "By place")

	// One that somebody deleted may be made again.
	a.owner.Delete(dashboards + "/" + kilo).AssertStatus(http.StatusNoContent)
	if one := s.apply(a.kilo)[a.kilo.ulid]; one.Status != "created" || one.Dashboard.ULID == kilo {
		t.Errorf("after deleting it: %+v", one)
	}
}

// TestACopyOnlyReadsWhatIsOfItsCustomer also when somebody asks for another connection.
func TestACopyOnlyReadsWhatIsOfItsCustomer(t *testing.T) {
	a := openClientele(t, nil)
	s := pattern(t, a)
	key := sourceKey(t, a.owner.Get(patterns+"/"+s.ulid).AssertOK().Body)
	ask := func(as *webtest.Response) copyMade { return outcomes(t, as)[a.kilo.ulid] }
	order := func(more map[string]any) map[string]any {
		more["customerUlid"] = a.kilo.ulid

		return map[string]any{"customers": []any{more}}
	}
	for reason, more := range map[string]map[string]any{
		"other_source":     {"sources": map[string]string{key: a.zulu.source.ULID}},
		"unknown_source":   {"sources": map[string]string{"invented": a.kilo.source.ULID}},
		"other_collection": {"collectionUlid": a.zulu.collection},
	} {
		if one := ask(a.owner.PostJSON(patterns+"/"+s.ulid+"/copies", order(more))); one.Status != "refused" || one.Reason != reason || one.Dashboard != nil {
			t.Errorf("%s: %+v", reason, one)
		}
	}
	// Two that may answer: somebody has to say which.
	second := connect(t, a.client, a.ana, func(s *models.DataSource) { s.Name = "Second" })
	a.owner.PatchJSON("/api/v1/datasources/"+second.ULID, map[string]any{"customerUlid": a.kilo.ulid}).AssertOK()
	if one := ask(a.owner.PostJSON(patterns+"/"+s.ulid+"/copies", order(map[string]any{}))); one.Status != "refused" || one.Reason != "missing_source" {
		t.Errorf("with two connections: %+v", one)
	}
	if one := ask(a.owner.PostJSON(patterns+"/"+s.ulid+"/copies", order(map[string]any{"sources": map[string]string{key: second.ULID}}))); one.Status != "created" {
		t.Errorf("with the one chosen: %+v", one)
	}
	// And that one stays when the copy is brought up to date.
	if one := ask(a.owner.PostJSON(patterns+"/"+s.ulid+"/copies", order(map[string]any{}))); one.Status != "unchanged" {
		t.Errorf("the next time: %+v", one)
	}
}

// TestWhoMakesTheCopies: who works for a customer makes the one of that customer, and does not
// hear of the others.
func TestWhoMakesTheCopies(t *testing.T) {
	a := openClientele(t, nil)
	s := pattern(t, a)
	s.apply(a.zulu)
	eva := a.as(a.eva)
	shown := eva.Get(patterns + "/" + s.ulid).AssertOK().Body
	contains(t, shown, a.kilo.ulid)
	a.silentAbout("Eva", shown, "zulu")
	contains(t, eva.Get(patterns).AssertOK().Body, `"copies":0`)
	contains(t, a.owner.Get(patterns).AssertOK().Body, `"copies":1`)

	copies := patterns + "/" + s.ulid + "/copies"
	theirs, invented := eva.PostJSON(copies, map[string]any{"customers": orders(a.zulu)}), eva.PostJSON(copies, map[string]any{"customers": orders(&customer{ulid: "01maq91dv3qtzvje5ax84xhv00"})})
	if theirs.Status != http.StatusNotFound || theirs.Body != invented.Body {
		t.Errorf("the customer of somebody else answers %d %s, and one that is not there %s", theirs.Status, theirs.Body, invented.Body)
	}
	if one := outcomes(t, eva.PostJSON(copies, map[string]any{"customers": orders(a.kilo)}))[a.kilo.ulid]; one.Status != "created" {
		t.Errorf("Eva works for it, and gets %+v", one)
	}

	pia := a.as(a.pia)
	for _, answer := range []*webtest.Response{pia.Get(patterns), pia.Get(patterns + "/" + s.ulid), pia.PostJSON(copies, map[string]any{"customers": orders(a.kilo)})} {
		answer.AssertStatus(http.StatusNotFound)
	}
	other := a.as(tests.Join(t, a.client, "out@example.com", models.Owner, nil))
	other.Get(patterns + "/" + s.ulid).AssertStatus(http.StatusNotFound)
	other.PutJSON(patterns+"/"+s.ulid, map[string]any{"template": false}).AssertStatus(http.StatusNotFound)
	other.PostJSON(copies, map[string]any{"customers": orders(a.kilo)}).AssertStatus(http.StatusNotFound)

	// An ordinary dashboard is no template, and neither is one that stopped being it.
	a.owner.Get(patterns + strings.TrimPrefix(a.inside, dashboards)).AssertStatus(http.StatusNotFound)
	a.owner.PutJSON(patterns+"/"+s.ulid, map[string]any{"template": false}).AssertOK()
	a.owner.PostJSON(copies, map[string]any{"customers": orders(a.kilo)}).AssertStatus(http.StatusNotFound)
	contains(t, a.owner.Get("/api/v1/organizations/current/audit").AssertOK().Body, "template_applied")
}

// TestACopyOfAConnectionForEachCustomer reads the database that the customer already has there.
func TestACopyOfAConnectionForEachCustomer(t *testing.T) {
	c := openTemplate(t, nil)
	ulid := strings.TrimPrefix(c.board, dashboards+"/")
	c.owner.PutJSON(patterns+"/"+ulid, map[string]any{"template": true}).AssertOK()
	s := &stamp{clientele: c.clientele, ulid: ulid}
	one := s.apply(c.kilo)[c.kilo.ulid]
	if one.Status != "created" {
		t.Fatalf("got %+v", one)
	}
	card := cardsOf(t, c.owner.Get(dashboards+"/"+one.Dashboard.ULID).AssertOK().Body)[0]
	c.sees("the owner", c.owner.Get(widgets+"/"+card+"/render?dash="+one.Dashboard.ULID), "kilo")
	c.sees("somebody of the customer", c.as(c.pia).Get(widgets+"/"+card+"/render?dash="+one.Dashboard.ULID), "kilo")
}

func cardsOf(t *testing.T, body string) []string {
	t.Helper()
	var shown struct {
		Data struct {
			Layout struct{ Items []struct{ Widget string } }
		}
	}
	if err := json.Unmarshal([]byte(body), &shown, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	var cards []string
	for _, item := range shown.Data.Layout.Items {
		if item.Widget != "" {
			cards = append(cards, item.Widget)
		}
	}
	if len(cards) == 0 {
		t.Fatalf("no card in %s", body)
	}

	return cards
}

func sourceKey(t *testing.T, body string) string {
	t.Helper()
	var shown struct {
		Data struct{ Sources []struct{ Key string } }
	}
	if err := json.Unmarshal([]byte(body), &shown, json.MatchCaseInsensitiveNames(true)); err != nil || len(shown.Data.Sources) != 1 {
		t.Fatal(err, body)
	}

	return shown.Data.Sources[0].Key
}

// TestADashboardThatCannotBeCopiedIsNoTemplate, because a card asks what another one answers.
func TestADashboardThatCannotBeCopiedIsNoTemplate(t *testing.T) {
	a := openClientele(t, nil)
	s := pattern(t, a)
	reads := a.made(widgets, map[string]any{"name": "Over another", "kind": "model", "dataSourceUlid": s.source, "spec": about(s.card)})
	ulid := strings.TrimPrefix(arranged(t, a.client, a.ana, "Joined", reads), dashboards+"/")
	refused(t, a.owner.PutJSON(patterns+"/"+ulid, map[string]any{"template": true}), http.StatusUnprocessableEntity, "validation.failed")
	lacks(t, a.owner.Get(patterns).AssertOK().Body, "Joined")
}
