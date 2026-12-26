package feature_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"

	"app/models"
	"app/rowaccess"
	"app/studies"
	"app/tests"
)

const studied = "/api/v1/ai/studies"

type study struct {
	ULID, Kind, Title, Status string
	Cut, Error                *string
	Stopping                  bool
	Plan                      []string
	Found                     []*struct {
		Title, Text, Why string
		Score            int
		Block            jsontext.Value
		Source           struct {
			Dataset, Widget, Name string
			Verified              bool
		}
	}
	Report []struct {
		Text  string
		Pages []int
	}
	Queries, Calls int
	Tokens         int64
}

func studyOf(t *testing.T, body string) (got study) {
	t.Helper()
	read := struct{ Data *study }{&got}
	if err := json.Unmarshal([]byte(body), &read, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatalf("%s: %v", body, err)
	}

	return got
}

// analyst has the sales and a language model that says what the test tells it to.
type analyst struct {
	*told
	mind *mind
	as   *laraveltest.Client
}

func analyze(t *testing.T, variables map[string]string) *analyst {
	t.Helper()
	thinks := speaks(t)
	settings := map[string]string{"OPENROUTER_URL": thinks.URL}
	for name, value := range variables {
		settings[name] = value
	}
	w := tell(t, settings)
	keyed(t, w.client, w.ana)

	return &analyst{w, thinks, w.client.WithToken(w.ana.Token)}
}

func planning(questions ...string) http.HandlerFunc {
	return calling(using{"p1", "propose_plan", map[string]any{"title": "Where the money comes from", "questions": questions}})
}

func (a *analyst) drawing() http.HandlerFunc {
	return calling(using{"d1", "draw_chart", map[string]any{"dataset": a.dataset.ULID, "kind": "model", "spec": bars("bar")}})
}

func keeping(chart, text string, score int) http.HandlerFunc {
	return calling(using{"k1", "save_finding", map[string]any{
		"chart": chart, "title": "{{s1.max.at}} leads", "text": text, "score": score, "why": "It has the parts.",
	}})
}

func reporting(text string, findings ...int) http.HandlerFunc {
	return calling(using{"r1", "write_report", map[string]any{"paragraphs": []any{map[string]any{"text": text, "findings": findings}}}})
}

func (a *analyst) asks(question string) study {
	a.t.Helper()

	return worked(a.t, a.as, map[string]any{"question": question, "locale": "en"})
}

// worked begins a study, and reads it again after the queue worked on it.
func worked(t *testing.T, as *laraveltest.Client, body map[string]any) study {
	t.Helper()
	begun := studyOf(t, as.PostJSON(studied, body).AssertStatus(http.StatusAccepted).Body)

	return studyOf(t, as.Get(studied+"/"+begun.ULID).AssertOK().Body)
}

func (a *analyst) starts(of study) study {
	a.t.Helper()

	a.as.PostJSON(studied+"/"+of.ULID+"/start", map[string]any{"plan": of.Plan}).AssertOK()

	return studyOf(a.t, a.as.Get(studied+"/"+of.ULID).AssertOK().Body)
}

func TestAResearchGoesFromAQuestionToAReport(t *testing.T) {
	a := analyze(t, nil)
	a.mind.will(calling(using{"l1", "list_datasets", map[string]any{}}), planning("Which region sells the most?", "What is left?"))
	planned := a.asks("Where does the money come from?")
	if planned.Status != models.StudyPlanned || planned.Title != "Where the money comes from" || len(planned.Plan) != 2 {
		t.Fatalf("got %+v", planned)
	}

	// The person takes a question out. The model types a number, is refused, and then names it.
	planned.Plan = planned.Plan[:1]
	a.mind.will(a.drawing(), keeping("c1", "It made 30 of all.", 9), keeping("c1", "It made {{s1.max}} of {{s1.total}}.", 4), a.drawing(),
		keeping("c2", "Together they made {{s1.total}}.", 8), reporting("The {{f1.s1.max.at}} matters, with {{f2.s1.max}}.", 2, 1, 1))
	done := a.starts(planned)
	if done.Status != models.StudyReady || done.Cut != nil || done.Error != nil || done.Queries != 2 || done.Calls != 3 || len(done.Found) != 2 {
		t.Fatalf("got %+v", done)
	}
	if best := done.Found[0]; best.Title != "south leads" || best.Text != "Together they made 35." || best.Score != 8 || best.Source.Name != "Sales" ||
		best.Source.Dataset != a.dataset.ULID || !strings.Contains(string(best.Block), "south") {
		t.Errorf("got %+v", best)
	}
	if done.Found[1].Text != "It made 30 of 35." {
		t.Errorf("got %q", done.Found[1].Text)
	}
	if len(done.Report) != 1 || done.Report[0].Text != "The south matters, with 30." || len(done.Report[0].Pages) != 2 {
		t.Errorf("got %+v", done.Report)
	}
	contains(t, a.as.Get(studied).AssertOK().Body, `"title":"Where the money comes from"`)
	lacks(t, a.as.Get(studied+"/"+done.ULID).AssertOK().Body, `"scope"`)
	refused(t, a.as.PostJSON(studied+"/"+done.ULID+"/start", map[string]any{"plan": done.Plan}), http.StatusConflict, "ai.study_not_planned")
}

func TestAStudyIsOnlyOfItsAuthor(t *testing.T) {
	a := analyze(t, nil)
	a.mind.will(planning("One?"))
	made := a.asks("What?")
	bia := tests.Join(t, a.client, "bia@example.com", models.Owner, nil)
	for i, other := range []tests.Person{a.eva, bia} { // of the same organization, and of another
		as := a.client.WithToken(other.Token)
		as.Get(studied + "/" + made.ULID).AssertStatus(http.StatusNotFound)
		as.Get(studied + "/" + made.ULID + "/file").AssertStatus(http.StatusNotFound)
		as.PostJSON(studied+"/"+made.ULID+"/start", map[string]any{"plan": []string{"Mine"}}).AssertStatus(http.StatusNotFound)
		as.PostJSON(studied+"/"+made.ULID+"/stop", nil).AssertStatus(http.StatusNotFound)
		as.Delete(studied + "/" + made.ULID).AssertStatus(http.StatusNotFound)
		lacks(t, as.Get(studied).AssertOK().Body, made.ULID)
		as.PostJSON(studied, map[string]any{"dashboard": strings.TrimPrefix(a.board, dashboards+"/")}).
			AssertStatus([]int{http.StatusUnprocessableEntity, http.StatusNotFound}[i])
	}
	leo := a.client.WithToken(tests.Join(t, a.client, "leo@example.com", models.Viewer, &a.ana.Organization).Token)
	refused(t, leo.PostJSON(studied, map[string]any{"question": "What?"}), http.StatusForbidden, "auth.forbidden")
	refused(t, leo.Get(studied), http.StatusForbidden, "auth.forbidden")
	a.as.Delete(studied + "/" + made.ULID).AssertNoContent()
	a.as.Get(studied + "/" + made.ULID).AssertStatus(http.StatusNotFound)
}

func TestAStudyEndsAtItsLimits(t *testing.T) {
	a := analyze(t, map[string]string{"MD_AI_STUDY_MAX_QUERIES": "1", "MD_AI_STUDY_MAX_TOKENS": "1000"})
	a.mind.will(planning("One?", "Two?"))
	planned := a.asks("What?")
	a.mind.will(a.drawing(), a.drawing(), keeping("c1", "It has {{s1.total}}.", 5), saying("Enough."), reporting("It has {{f1.s1.total}}.", 1))
	done := a.starts(planned)
	contains(t, a.mind.asked[3], "There are no charts left")
	if done.Status != models.StudyReady || done.Cut == nil || *done.Cut != "queries" || done.Queries != 1 || len(done.Found) != 1 || len(done.Report) != 1 {
		t.Errorf("got %+v", done)
	}

	// Each answer of the model has 107 tokens.
	a = analyze(t, map[string]string{"MD_AI_STUDY_MAX_TOKENS": "300"})
	a.mind.will(planning("One?", "Two?"))
	planned = a.asks("What?")
	a.mind.will(a.drawing(), keeping("c1", "It has {{s1.total}}.", 5), saying("Enough."))
	if done = a.starts(planned); done.Status != models.StudyReady || done.Cut == nil || *done.Cut != "tokens" || len(done.Found) != 1 || len(done.Report) != 0 {
		t.Errorf("got %+v", done)
	}
}

func TestAStudyStopsWhenThePersonSays(t *testing.T) {
	a := analyze(t, nil)
	queued := queuetest.New(a.client, queuetest.Only(studies.Work{}))
	first, _ := a.asks("What?"), a.asks("What else?")
	if first.Status != models.StudyPlanning {
		t.Fatalf("got %+v", first)
	}
	refused(t, a.as.PostJSON(studied, map[string]any{"question": "And?"}), http.StatusTooManyRequests, "ai.study_too_many")
	if stopping := studyOf(t, a.as.PostJSON(studied+"/"+first.ULID+"/stop", nil).AssertOK().Body); !stopping.Stopping {
		t.Errorf("got %+v", stopping)
	}
	jobs := queued.Pushed[studies.Work]()
	a.client.Attempt(jobs[0].Job).AssertSucceeded() // without asking the model
	if got := studyOf(t, a.as.Get(studied+"/"+first.ULID).AssertOK().Body); got.Status != models.StudyFailed || got.Cut == nil || *got.Cut != "stopped" || got.Stopping {
		t.Errorf("got %+v", got)
	}

	// Who left has nothing made for them.
	if _, err := db.Table("organization_user").WhereEq("user_id", a.ana.User.ID).Update(a.client.Context(), db.Values{"role": models.Viewer}); err != nil {
		t.Fatal(err)
	}
	a.client.Attempt(jobs[1].Job).AssertSucceeded()
	if a.mind.times() != 0 {
		t.Error("the model was asked")
	}
}

func TestAStudyHasOnlyWhatThePersonMayRead(t *testing.T) {
	a := analyze(t, nil)
	keyed(t, a.client, a.eva)
	fingerprint, err := rowaccess.Fingerprint(&a.source)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(a.client.Context(), &a.source, db.Values{"row_security_enabled": true, "row_security_connection_hash": fingerprint}); err != nil {
		t.Fatal(err)
	}
	rules := policy{t, a.as, "/api/v1/datasources/" + a.source.ULID + "/row-policy"}
	rules.save([]map[string]any{{"name": "orders", "mode": "filter", "column": "region", "grants": []map[string]any{to("user", a.eva.User.ULID, "north")}}})

	eva := &analyst{a.told, a.mind, a.client.WithToken(a.eva.Token)}
	a.mind.will(planning("One?"))
	planned := eva.asks("What?")
	a.mind.will(a.drawing(), calling(using{"k1", "save_finding", map[string]any{
		"chart": "c1", "title": "Only one", "text": "It has {{s1.value}}.", "score": 5, "why": "It has the parts.",
	}}), saying("Enough."), reporting("It has {{f1.s1.value}}.", 1))
	done := eva.starts(planned)
	if len(done.Found) != 1 || done.Found[0] == nil || len(done.Report) != 1 {
		t.Fatalf("got %+v, %+v: %s", done, done.Error, a.mind.last())
	}
	lacks(t, strings.Join(a.mind.asked, ""), "south")

	// Two pages: one of the source with rules, and one of a source without them.
	stored, err := model.Query[models.Study]().WhereEq("ulid", done.ULID).First(a.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	pages := []models.StudyPage{stored.Pages.V[0], stored.Pages.V[0]}
	pages[1].Title, pages[1].Scope = "The north leads", "of other rows"
	if err := model.Update(a.client.Context(), &stored, db.Values{"pages": db.NewJSON(pages)}); err != nil {
		t.Fatal(err)
	}
	half := studyOf(t, eva.as.Get(studied+"/"+done.ULID).AssertOK().Body)
	if half.Found[0] == nil || half.Found[0].Title != "Sales" || half.Found[0].Text+half.Found[0].Why != "" || half.Found[1] != nil || len(half.Report) != 0 {
		t.Errorf("got %+v", half)
	}

	// What was found then is not for who may read other rows now.
	rules.save([]map[string]any{{"name": "orders", "mode": "filter", "column": "region", "grants": []map[string]any{to("user", a.eva.User.ULID, "south")}}})
	after := studyOf(t, eva.as.Get(studied+"/"+done.ULID).AssertOK().Body)
	if len(after.Found) != 2 || after.Found[0] != nil || after.Found[1] != nil || len(after.Report) != 0 {
		t.Errorf("got %+v", after)
	}
}

// against is a chart whose goal is the number of another card.
func against(card string) map[string]any {
	spec := bars("bar")
	spec["display"].(map[string]any)["style"] = map[string]any{"goals": []any{map[string]any{"card": card, "label": "Wanted"}}}

	return spec
}

func TestAStudyReadsOtherQuestionsAndKeepsNoNumberOfAnotherCard(t *testing.T) {
	a := analyze(t, nil)
	whole := a.make(map[string]any{"name": "Whole", "kind": "model", "datasetUlid": a.dataset.ULID, "spec": map[string]any{
		"query": map[string]any{"metrics": []string{"revenue"}}, "display": map[string]any{"type": "kpis"},
	}})
	contains(t, a.as.Get(plain(a.make(map[string]any{
		"name": "Against", "kind": "model", "datasetUlid": a.dataset.ULID, "spec": against(whole),
	}))).AssertOK().Body, `"Wanted"`)

	draw := func(spec map[string]any) http.HandlerFunc {
		return calling(using{"d1", "draw_chart", map[string]any{"dataset": a.dataset.ULID, "kind": "model", "spec": spec}})
	}
	keep := func(chart string) http.HandlerFunc {
		return calling(using{"k1", "save_finding", map[string]any{"chart": chart, "title": "The south", "text": "It leads.", "score": 5, "why": "It has the parts."}})
	}
	a.mind.will(planning("One?"))
	planned := a.asks("What?")
	a.mind.will(draw(about(a.widget)), draw(against(whole)), keep("c1"), keep("c2"),
		saying("Enough."), reporting("The south leads.", 1, 2))
	done := a.starts(planned)
	if done.Status != models.StudyReady || len(done.Found) != 2 || done.Found[0] == nil || done.Found[1] == nil {
		t.Fatalf("got %+v", done)
	}
	names := []string{done.Found[0].Source.Name, done.Found[1].Source.Name}
	if slices.Sort(names); !slices.Equal(names, []string{"Revenue", "Sales"}) {
		t.Errorf("the sources are %v", names)
	}
	for _, found := range done.Found {
		lacks(t, string(found.Block), "Wanted")
	}
}

func TestAPresentationHasTheNumbersOfItsDashboard(t *testing.T) {
	settings, seen := printer(t)
	a := analyze(t, settings)
	ulid := a.toPrint()
	slides := func(text string) http.HandlerFunc {
		return calling(using{"s1", "write_slides", map[string]any{"slides": []any{
			map[string]any{"chart": "c1", "title": "All of it <img src=x onerror=alert()>", "text": text},
		}}})
	}
	a.mind.will(slides("It was 5 in all."), slides("{{s1.value}} in all."))
	made := worked(t, a.as, map[string]any{"dashboard": ulid, "filters": map[string]string{"place": "north"}, "locale": "en"})
	if made.Status != models.StudyReady || made.Kind != models.Presentation || len(made.Found) != 1 || made.Found[0].Text != "5 in all." || made.Calls != 1 {
		t.Fatalf("got %+v", made)
	}
	lacks(t, a.mind.last(), "south") // the filter holds, and the empty card is not told

	a.as.PutJSON(current+"/brand", map[string]any{"accent": "#c2410c"}).AssertOK()
	file := a.as.Get(studied + "/" + made.ULID + "/file").AssertOK()
	if file.Header.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(file.Body, "%PDF") {
		t.Errorf("got %s", file.Header.Get("Content-Type"))
	}
	page := seen()
	for _, want := range []string{"5 in all.", "All of it", "Source: Revenue", "<img src=x onerror=alert()>", `"accent":"#c2410c"`} {
		contains(t, page, want)
	}
	if got := lines(t, a.client, a.ana, "action=downloaded"); len(got) != 1 || got[0].Subject.Kind != "study" {
		t.Errorf("the trail has %+v", got)
	}

	// Without the access to the source there is nothing to show.
	if err := model.Update(a.client.Context(), &a.source, db.Values{"deleted_at": a.dataset.CreatedAt}); err != nil {
		t.Fatal(err)
	}
	if after := studyOf(t, a.as.Get(studied+"/"+made.ULID).AssertOK().Body); after.Found[0] != nil {
		t.Errorf("got %+v", after)
	}
	a.as.Get(studied + "/" + made.ULID + "/file").AssertStatus(http.StatusNotFound)
}

func TestTheAssistantMayKeepToWhatIsVerified(t *testing.T) {
	a := analyze(t, nil)
	a.as.PutJSON(assistantSettings, map[string]any{"onlyVerified": true}).AssertOK()
	contains(t, a.as.Get(assistantSettings).AssertOK().Body, `"onlyVerified":true`)
	board := strings.TrimPrefix(a.board, dashboards+"/")
	// What the model is told of a tool, also when it is refused.
	used := func(tool string, arguments map[string]any) string {
		t.Helper()
		a.mind.will(calling(using{"u1", tool, arguments}), saying("Done."))
		heard(t, says(a.client, a.ana, "Look."))
		_, gave, ok := strings.Cut(a.mind.last(), `"role":"tool"`)
		if !ok {
			t.Fatalf("%s gave nothing: %s", tool, a.mind.last())
		}

		return strings.ReplaceAll(gave, `\"`, `"`)
	}
	counts := map[string]map[string]any{
		"render_widget":  {"widgetUlid": a.widget},
		"preview_widget": {"kind": "model", "datasetUlid": a.dataset.ULID, "spec": bars("bar")},
	}
	days := a.dated()
	progress := map[string]any{"goalUlid": a.aimed(days)}
	contains(t, used("get_goal_progress", progress), "ai.not_verified")
	for tool, arguments := range counts {
		contains(t, used(tool, arguments), "ai.not_verified")
	}
	for _, tool := range []string{"list_datasets", "list_dashboards", "list_widgets"} {
		contains(t, used(tool, map[string]any{}), `"total":0`)
	}
	lacks(t, used("search", map[string]any{"q": "Sales"}), a.dataset.ULID)
	refused(t, a.as.PostJSON(studied, map[string]any{"dashboard": board}), http.StatusForbidden, "ai.not_verified")

	a.as.PutJSON(governance+"verifications/dataset/"+a.dataset.ULID, nil).AssertOK()
	for tool, arguments := range counts {
		contains(t, used(tool, arguments), "south")
	}
	contains(t, used("get_goal_progress", progress), "ai.not_verified") // of another model
	a.as.PutJSON(governance+"verifications/dataset/"+days, nil).AssertOK()
	contains(t, used("get_goal_progress", progress), `"now":`)
	// A model that nobody verified does not come in with one that somebody did, nor does another card.
	a.exec("CREATE TABLE regions (name TEXT, boss TEXT); INSERT INTO regions VALUES ('south', 'Rita')")
	_, bosses := modeled(t, a.client, a.ana, a.source, regionModel())
	joined := map[string]any{"kind": "model", "datasetUlid": a.dataset.ULID, "spec": joinedTo(map[string]any{"model": bosses.ULID}, "called", "boss")}
	contains(t, used("preview_widget", joined), "ai.not_verified")
	a.as.PutJSON(governance+"verifications/dataset/"+bosses.ULID, nil).AssertOK()
	contains(t, used("preview_widget", joined), "Rita")
	contains(t, used("preview_widget", map[string]any{"kind": "model", "datasetUlid": a.dataset.ULID, "spec": against(a.widget)}), "ai.not_verified")
	contains(t, used("list_datasets", map[string]any{}), a.dataset.ULID)
	contains(t, used("list_widgets", map[string]any{}), a.widget)
	contains(t, used("search", map[string]any{"q": "Sales"}), a.dataset.ULID)
	// SQL that somebody types has nobody who answers for it.
	contains(t, used("run_sql", map[string]any{"dataSourceUlid": a.source.ULID, "sql": "SELECT total FROM orders"}), "ai.not_verified")
	contains(t, used("preview_widget", map[string]any{
		"kind": "sql", "datasetUlid": a.dataset.ULID, "dataSourceUlid": a.source.ULID,
		"spec": map[string]any{"sql": "SELECT total FROM orders", "display": map[string]any{"type": "table"}},
	}), "ai.not_verified")
}

func TestAConversationIsAboutItsChannel(t *testing.T) {
	a := analyze(t, nil)
	a.mind.will(saying("Hello."))
	_, id := heard(t, a.as.PostJSON(chat, map[string]any{"message": "Hi", "channel": "email"}))
	contains(t, a.mind.last(), "about email marketing")
	contains(t, a.as.Get("/api/v1/ai/conversations").AssertOK().Body, `"channel":"email"`)
	// It goes on being about it, whatever the next message says.
	a.mind.will(saying("Yes."))
	heard(t, a.as.PostJSON(chat, map[string]any{"message": "And?", "channel": "traffic", "conversationId": id}))
	contains(t, a.mind.last(), "about email marketing")
	lacks(t, a.mind.last(), "about paid traffic")
	refused(t, a.as.PostJSON(chat, map[string]any{"message": "Hi", "channel": "../email"}), http.StatusUnprocessableEntity, "validation.failed")
}
