package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/comments"
	"app/models"
	"app/tenant"
	"app/tests"
)

// conversation is what the studio reads of one.
type conversation struct {
	ULID, Text, About  string
	Gone, Shared, Team bool
	Mine, Deletable    bool
	Resolvable         bool
	ResolvedAt         *string
	Author             *struct{ ULID, Name string }
	Mentions           []struct{ ULID, Name string }
	Replies            []conversation
}

// created is data for what was made.
func created[T any](t *testing.T, answer *webtest.Response) T {
	t.Helper()
	var body struct{ Data T }
	if err := json.Unmarshal([]byte(answer.AssertStatus(http.StatusCreated).Body), &body, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}

	return body.Data
}

// said writes a comment that is accepted.
func said(t *testing.T, by *laraveltest.Client, board string, sent map[string]any) conversation {
	t.Helper()

	return created[conversation](t, by.PostJSON(board+"/comments", sent))
}

// heard are the texts of the conversations that somebody reads, the newest first.
func heard(t *testing.T, by *laraveltest.Client, address string) []string {
	t.Helper()
	texts := []string{}
	for _, one := range data[[]conversation](t, by.Get(address).AssertOK()) {
		texts = append(texts, one.Text)
	}

	return texts
}

func TestPeopleTalkAboutADashboard(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	mia := tests.Join(t, client, "mia@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	widget := drawn(t, client, ana, dataset)
	board := arranged(t, client, ana, "Sales", widget)
	owner, reader, other, stranger := client.WithToken(ana.Token), client.WithToken(leo.Token), client.WithToken(mia.Token), client.WithToken(bia.Token)
	owner.PostJSON(board+"/publish", nil).AssertOK()
	before := owner.Get(board + "?mode=draft").AssertOK().Body

	first := said(t, reader, board, map[string]any{"text": "Is this right?\n<b>Now</b>", "about": widget})
	if first.Text != "Is this right?\n<b>Now</b>" || first.About != widget || !first.Mine || first.Shared || first.Author == nil || first.Author.ULID != leo.User.ULID {
		t.Errorf("it is %+v", first)
	}
	said(t, owner, board, map[string]any{"text": "About all of it"})
	answered := said(t, owner, board, map[string]any{"text": "It is", "replyTo": first.ULID})
	if len(answered.Replies) != 1 || answered.Replies[0].Text != "It is" || answered.ULID != first.ULID {
		t.Errorf("the answer is not in the conversation: %+v", answered)
	}
	// An answer to an answer is in the same conversation.
	reply := answered.Replies[0].ULID
	if again := said(t, other, board, map[string]any{"text": "Thank you", "replyTo": reply}); len(again.Replies) != 2 {
		t.Errorf("an answer to an answer: %+v", again)
	}
	same(t, heard(t, other, board+"/comments"), "About all of it", first.Text)
	same(t, heard(t, other, board+"/comments?about="+widget), first.Text)
	same(t, heard(t, other, board+"/comments?about="), "About all of it")
	same(t, heard(t, other, board+"/comments?comment="+reply), first.Text)
	contains(t, reader.Get(board+"/comments").Body, `"open":{"":1,"`+widget+`":1}`)

	one := board + "/comments/" + first.ULID
	// Only who wrote it changes it, and only who began it or edits the dashboard closes it.
	refused(t, owner.PatchJSON(one, map[string]any{"text": "Mine"}), http.StatusForbidden, "auth.forbidden")
	refused(t, other.PatchJSON(one, map[string]any{"resolved": true}), http.StatusForbidden, "auth.forbidden")
	refused(t, other.Delete(one), http.StatusForbidden, "auth.forbidden")
	refused(t, reader.PatchJSON(board+"/comments/"+reply, map[string]any{"resolved": true}), http.StatusForbidden, "auth.forbidden")
	refused(t, owner.PatchJSON(one, map[string]any{"shared": true}), http.StatusForbidden, "auth.forbidden") // of no customer
	contains(t, reader.PatchJSON(one, map[string]any{"text": "Is it?"}).AssertOK().Body, `"text":"Is it?"`)
	reader.PatchJSON(one, map[string]any{"resolved": true}).AssertOK()
	same(t, heard(t, other, board+"/comments"), "About all of it")
	same(t, heard(t, other, board+"/comments?resolved=1"), "Is it?")
	owner.PatchJSON(one, map[string]any{"resolved": false}).AssertOK()
	same(t, heard(t, other, board+"/comments"), "About all of it", "Is it?")

	// What it is about has to be there.
	refused(t, reader.PostJSON(board+"/comments", map[string]any{"text": "?", "about": "nothing"}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, reader.PostJSON(board+"/comments", map[string]any{"text": "  "}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, reader.PostJSON(board+"/comments", map[string]any{"text": strings.Repeat("a", 4001)}), http.StatusUnprocessableEntity, "validation.failed")
	elsewhere := arranged(t, client, ana, "Another")
	refused(t, owner.PostJSON(elsewhere+"/comments", map[string]any{"text": "?", "replyTo": first.ULID}), http.StatusNotFound, "resource.not_found")

	// Another organization knows of none of it.
	theirs := arranged(t, client, bia, "Theirs")
	for _, at := range []string{board, theirs} {
		for _, answer := range []*webtest.Response{
			stranger.PatchJSON(at+"/comments/"+first.ULID, map[string]any{"resolved": true}), stranger.Delete(at + "/comments/" + first.ULID),
			stranger.PostJSON(at+"/comments", map[string]any{"text": "?", "replyTo": first.ULID}),
			stranger.Get(at + "/comments?comment=" + first.ULID),
		} {
			refused(t, answer, http.StatusNotFound, "resource.not_found")
		}
	}
	refused(t, stranger.Get(board+"/comments"), http.StatusNotFound, "resource.not_found")
	refused(t, stranger.Get(board+"/comments/people"), http.StatusNotFound, "resource.not_found")
	lacks(t, stranger.Get(theirs+"/comments/people").AssertOK().Body, "example.com")

	// It is no part of the dashboard.
	if after := owner.Get(board + "?mode=draft").AssertOK().Body; after != before {
		t.Errorf("the dashboard changed from %s to %s", before, after)
	}
	link := created[struct{ Token string }](t, owner.PostJSON(board+"/public-link", nil)).Token
	for name, body := range map[string]string{
		"the link": client.Get(public + link).AssertOK().Body, "the files": owner.Get(contentCode + "export").AssertOK().Body,
		"a copy": owner.Get(dashboards + "/" + ulidOf(t, owner.PostJSON(board+"/copies", nil).AssertStatus(http.StatusCreated).Body) + "/comments").AssertOK().Body,
	} {
		if strings.Contains(body, "Is it?") || strings.Contains(body, "About all of it") {
			t.Errorf("%s has a comment: %s", name, body)
		}
	}

	// With the first one go its answers.
	owner.Delete(one).AssertNoContent()
	same(t, heard(t, reader, board+"/comments"), "About all of it")
	left(t, client, "comments", 1)
}

func TestACommentIsAsHiddenAsItsCard(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	source := connect(t, client, ana, nil)
	_, dataset := modeled(t, client, ana, source, sales())
	widget := drawn(t, client, ana, dataset)
	board := arranged(t, client, ana, "Sales", widget)
	owner, reader, editor := client.WithToken(ana.Token), client.WithToken(leo.Token), client.WithToken(eva.Token)
	owner.PostJSON(board+"/publish", nil).AssertOK()
	secret := said(t, owner, board, map[string]any{"text": "Margin is bad", "about": widget})
	said(t, owner, board, map[string]any{"text": "Good morning"})
	same(t, heard(t, reader, board+"/comments"), "Good morning", "Margin is bad")

	owner.PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	for who, person := range map[string]*laraveltest.Client{"a reader": reader, "an editor": editor} {
		for _, path := range []string{"/comments", "/comments?about=" + widget} {
			body := person.Get(board + path).AssertOK().Body
			if strings.Contains(body, "Margin") || strings.Contains(body, `"open":{"":1,`) {
				t.Errorf("%s reads %s", who, body)
			}
		}
		refused(t, person.Get(board+"/comments?comment="+secret.ULID), http.StatusNotFound, "resource.not_found")
		refused(t, person.PostJSON(board+"/comments", map[string]any{"text": "?", "replyTo": secret.ULID}), http.StatusNotFound, "resource.not_found")
		refused(t, person.PostJSON(board+"/comments", map[string]any{"text": "?", "about": widget}), http.StatusUnprocessableEntity, "validation.failed")
	}
	// Nor can they be called to it.
	lacks(t, owner.Get(board+"/comments/people?about="+widget).AssertOK().Body, leo.User.ULID)
	contains(t, owner.Get(board+"/comments/people").AssertOK().Body, leo.User.ULID)

	// Off the dashboard, only who writes it still reads what was said of the card, and only when
	// the card was theirs to see.
	owner.PatchJSON(board, map[string]any{"layout": showing()}).AssertOK()
	owner.PostJSON(board+"/publish", nil).AssertOK()
	same(t, heard(t, editor, board+"/comments"), "Good morning")
	contains(t, owner.Get(board+"/comments").AssertOK().Body, `"gone":true`)
	owner.PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": false}).AssertOK()
	same(t, heard(t, reader, board+"/comments"), "Good morning")
	same(t, heard(t, editor, board+"/comments"), "Good morning", "Margin is bad")

	// Without the card nobody knows who may read them.
	owner.Delete(widgets + "/" + widget).AssertNoContent()
	owner.Delete(binned("widget", widgets+"/"+widget)).AssertNoContent()
	left(t, client, "comments", 1)
}

func TestWhoIsMentionedIsTold(t *testing.T) {
	client := tests.New(t, withEmail)
	emails := mailtest.New(client)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	mia := tests.Join(t, client, "mia@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	collection := filed(t, client, ana, "Finance")
	allow := func(people ...string) {
		t.Helper()
		owner.PutJSON("/api/v1/collections/"+collection+"/access", map[string]any{"restricted": true, "userIds": append([]string{}, people...)}).AssertOK()
	}
	allow(leo.User.ULID)
	board := dashboards + "/" + ulidOf(t, owner.PostJSON(dashboards, map[string]any{"name": "Sales", "collectionUlid": collection}).AssertStatus(http.StatusCreated).Body)
	owner.PostJSON(board+"/publish", nil).AssertOK()

	found := owner.Get(board + "/comments/people").AssertOK().Body
	contains(t, found, leo.User.ULID)
	lacks(t, found, mia.User.ULID)
	lacks(t, found, bia.User.ULID)
	lacks(t, found, ana.User.ULID) // who asks
	lacks(t, owner.Get(board+"/comments/people?search="+url.QueryEscape("nobody")).AssertOK().Body, leo.User.ULID)
	for _, person := range []tests.Person{mia, bia} {
		answer := owner.PostJSON(board+"/comments", map[string]any{"text": "Look", "mentions": []string{leo.User.ULID, person.User.ULID}})
		refused(t, answer, http.StatusUnprocessableEntity, "validation.failed")
		contains(t, answer.Body, `"mentions":["`+person.User.ULID+`"]`)
	}
	if sent := emails.Emails(); len(sent) != 0 {
		t.Fatalf("%d emails about comments that were refused", len(sent))
	}

	made := said(t, owner, board, map[string]any{"text": "Look at <i>this</i>", "mentions": []string{leo.User.ULID}})
	if len(made.Mentions) != 1 || made.Mentions[0].Name != leo.User.Name {
		t.Errorf("the mentions are %+v", made.Mentions)
	}
	owner.PatchJSON(board+"/comments/"+made.ULID, map[string]any{"text": "Look again", "mentions": []string{leo.User.ULID}}).AssertOK()
	sent := emails.Emails()
	if len(sent) != 1 || !sent[0].HasTo(leo.User.Email) {
		t.Fatalf("the emails are %+v", sent)
	}
	contains(t, sent[0].HTML, "&lt;i&gt;this&lt;/i&gt;")
	contains(t, sent[0].HTML, "https://bi.example.com"+strings.TrimPrefix(board, "/api/v1")+"?comment="+made.ULID)

	// It waits in the queue, and looks again.
	allow()
	row, err := tenant.Unscoped[models.Comment]("a test").WhereEq("ulid", made.ULID).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, job := range []comments.Tell{{CommentID: row.ID, Person: leo.User.ULID}, {CommentID: row.ID, Person: mia.User.ULID}, {CommentID: row.ID + 1, Person: leo.User.ULID}} {
		if err := job.Handle(client.Context()); err != nil {
			t.Fatal(err)
		}
	}
	allow(leo.User.ULID)
	if err := model.Delete(client.Context(), &row); err != nil {
		t.Fatal(err)
	}
	if err := (comments.Tell{CommentID: row.ID, Person: leo.User.ULID}).Handle(client.Context()); err != nil {
		t.Fatal(err)
	}
	if sent := emails.Emails(); len(sent) != 1 {
		t.Errorf("%d emails, one of them to somebody who may not read it", len(sent))
	}
}

// TestACustomerReadsOnlyWhatIsSharedWithThem: the rest of what the team says of their dashboard
// does not exist for them.
func TestACustomerReadsOnlyWhatIsSharedWithThem(t *testing.T) {
	a := openClientele(t, nil)
	pia, quin, eva := a.as(a.pia), a.as(a.quin), a.as(a.eva)
	board := a.kilo.board
	inside := said(t, eva, board, map[string]any{"text": "They pay late", "about": a.kilo.card})
	shared := said(t, eva, board, map[string]any{"text": "What do you think?", "shared": true})
	theirs := said(t, pia, board, map[string]any{"text": "Can we have it by day?", "about": a.kilo.card})
	if !shared.Shared || !theirs.Shared || inside.Shared {
		t.Errorf("shared: %t, %t and %t", shared.Shared, theirs.Shared, inside.Shared)
	}
	said(t, eva, board, map[string]any{"text": "Of course", "replyTo": theirs.ULID})
	same(t, heard(t, eva, board+"/comments"), "Can we have it by day?", "What do you think?", "They pay late")

	body := pia.Get(board + "/comments").AssertOK().Body
	same(t, heard(t, pia, board+"/comments"), "Can we have it by day?", "What do you think?")
	contains(t, body, "Of course")
	contains(t, body, `"open":{"":1,"`+a.kilo.card+`":1}`)
	contains(t, body, `"customer":null`)
	a.silentAbout("a comment", body, append(a.ofTheHouse(), a.eva.User.ULID, "pay late")...)
	for _, sent := range []map[string]any{{"text": "?", "replyTo": inside.ULID}, {"text": "?", "about": a.zulu.card}} {
		if answer := pia.PostJSON(board+"/comments", sent); answer.Status < http.StatusBadRequest {
			t.Errorf("a customer writes %v: %s", sent, answer.Body)
		}
	}
	refused(t, pia.Get(board+"/comments?comment="+inside.ULID), http.StatusNotFound, "resource.not_found")
	refused(t, pia.PatchJSON(board+"/comments/"+shared.ULID, map[string]any{"shared": false}), http.StatusForbidden, "auth.forbidden")
	refused(t, pia.PatchJSON(board+"/comments/"+shared.ULID, map[string]any{"resolved": true}), http.StatusForbidden, "auth.forbidden")
	refused(t, pia.PostJSON(board+"/comments", map[string]any{"text": "?", "mentions": []string{a.eva.User.ULID}}), http.StatusForbidden, "auth.forbidden")
	refused(t, pia.Get(board+"/comments/people"), http.StatusNotFound, "resource.not_found")
	pia.PatchJSON(board+"/comments/"+theirs.ULID, map[string]any{"resolved": true}).AssertOK()

	// The people of another customer, and who does not work for this one, know of none.
	for _, person := range []*laraveltest.Client{quin, a.as(a.bob), a.as(a.carl)} {
		refused(t, person.Get(board+"/comments"), http.StatusNotFound, "resource.not_found")
	}
	// Somebody of the customer is called only to what they read.
	before := len(a.mails.Emails())
	refused(t, eva.PostJSON(board+"/comments", map[string]any{"text": "?", "mentions": []string{a.pia.User.ULID}}), http.StatusUnprocessableEntity, "validation.failed")
	said(t, eva, board, map[string]any{"text": "See", "shared": true, "mentions": []string{a.pia.User.ULID}})
	told := a.mails.Emails()[before:]
	if len(told) != 1 || !told[0].HasTo(a.pia.User.Email) {
		t.Fatalf("the emails are %+v", told)
	}
	a.silentAbout("the email", told[0].Subject+told[0].HTML+told[0].Text, a.ofTheHouse()...)

	// To take it back is written down, as sharing it was.
	eva.PatchJSON(board+"/comments/"+shared.ULID, map[string]any{"shared": false}).AssertOK()
	lacks(t, pia.Get(board+"/comments").AssertOK().Body, "What do you think?")
	contains(t, a.owner.Get("/api/v1/organizations/current/audit?action=comment_shared").AssertOK().Body, `"shared":false`)

	// A dashboard that goes to another customer does not take there what was told to the first.
	a.owner.PatchJSON(board, map[string]any{"collectionUlid": a.zulu.collection, "confirmAccess": true}).AssertOK()
	same(t, heard(t, quin, board+"/comments?resolved=1"))
	same(t, heard(t, quin, board+"/comments"))
}
