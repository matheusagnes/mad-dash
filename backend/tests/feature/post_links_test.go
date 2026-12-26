package feature_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/mails"
	"app/models"
	"app/tests"
)

const (
	postLinks = posts + "/links"
	reviews   = "/api/public/v1/post-links/"
)

type postLink struct {
	ULID        string   `json:"ulid"`
	Name        string   `json:"name"`
	URL         string   `json:"url"`
	Posts       []string `json:"posts"`
	HasPassword bool     `json:"hasPassword"`
	Ended       bool     `json:"ended"`
	Closed      bool     `json:"closed"`
}

func (l postLink) token() string { return l.URL[strings.LastIndex(l.URL, "/")+1:] }

// agenda is what who has a link reads.
type agenda struct {
	Name  string `json:"name"`
	Posts []struct {
		ULID   string `json:"ulid"`
		Text   string `json:"text"`
		State  string `json:"state"`
		Digest string `json:"digest"`
		Places []struct {
			Network string `json:"network"`
			Name    string `json:"name"`
			Text    string `json:"text"`
		} `json:"places"`
		Media []struct {
			Address string `json:"address"`
		} `json:"media"`
		Notes []struct {
			Author  string `json:"author"`
			Kind    string `json:"kind"`
			Text    string `json:"text"`
			Mine    bool   `json:"mine"`
			Current bool   `json:"current"`
		} `json:"notes"`
	} `json:"posts"`
}

func (n *newsroom) link(more map[string]any, of ...article) postLink {
	n.t.Helper()
	ulids := []string{}
	for _, a := range of {
		ulids = append(ulids, a.ULID)
	}
	body := map[string]any{"name": "January", "posts": ulids}
	for name, value := range more {
		body[name] = value
	}
	answer := n.as(n.eva).PostJSON(postLinks, body).AssertStatus(http.StatusCreated)
	answer.Status = http.StatusOK

	return data[postLink](n.t, answer)
}

func (n *newsroom) visit(l postLink) *webtest.Response {
	n.client.Travel(time.Second)

	return n.client.WithToken("").Get(reviews + l.token())
}

func (n *newsroom) answer(l postLink, a string, body map[string]any) *webtest.Response {
	n.client.Travel(3 * time.Second)

	return n.client.WithToken("").PostJSON(reviews+l.token()+"/posts/"+a+"/notes", body)
}

func TestACustomerApprovesWithoutAnAccount(t *testing.T) {
	n := openNewsroom(t, nil)
	made := n.write(map[string]any{"title": "Only for the team", "publishAt": postMorning})
	other := n.write(map[string]any{"text": "Not in the link"})
	n.as(n.eva).PostJSON(posts+"/"+made.ULID+"/notes", map[string]any{"kind": "comment", "text": "They pay late"}).AssertOK()
	n.as(n.eva).PostJSON(posts+"/"+made.ULID+"/notes", map[string]any{"kind": "comment", "text": "Is seven right?", "shared": true}).AssertOK()
	link := n.link(nil, made)
	if n.audited(models.PostLinkOpened) != 1 || n.show(made.ULID).Review != "asked" {
		t.Error("nobody was asked for a review:", n.show(made.ULID).Review)
	}

	page := n.visit(link).AssertOK()
	if page.Header.Get("X-Robots-Tag") != "noindex" || !strings.Contains(page.Header.Get("Cache-Control"), "no-store") {
		t.Error(page.Header)
	}
	for _, hidden := range []string{"Only for the team", "They pay late", "Not in the link", n.profile, "eva@example.com"} {
		if strings.Contains(page.Body, hidden) {
			t.Errorf("%q is in %s", hidden, page.Body)
		}
	}
	shown := data[agenda](t, page).Posts[0]
	if shown.State != "waiting" || shown.Places[0].Text != "Fresh bread at seven" || len(shown.Notes) != 1 || shown.Notes[0].Text != "Is seven right?" || shown.Notes[0].Mine {
		t.Errorf("%+v", shown)
	}

	refused(t, n.answer(link, other.ULID, map[string]any{"kind": "approved", "name": "Zoe", "digest": other.Digest}), http.StatusNotFound, "resource.not_found")
	refused(t, n.answer(link, made.ULID, map[string]any{"kind": "approved", "digest": shown.Digest}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, n.answer(link, made.ULID, map[string]any{"kind": "asked", "name": "Zoe"}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, n.answer(link, made.ULID, map[string]any{"kind": "changes", "name": "Zoe"}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, n.answer(link, made.ULID, map[string]any{"kind": "approved", "name": "Zoe", "digest": strings.Repeat("0", 64)}), http.StatusConflict, "post.changed")

	written := `<img src=x onerror=alert(1)>`
	n.answer(link, made.ULID, map[string]any{"kind": "comment", "name": "Zoe", "text": written}).AssertOK()
	after := data[agenda](t, n.answer(link, made.ULID, map[string]any{"kind": "approved", "name": "Zoe", "digest": shown.Digest}).AssertOK()).Posts[0]
	if after.State != "approved" || len(after.Notes) != 3 || after.Notes[1].Text != written || !after.Notes[2].Mine {
		t.Errorf("%+v", after)
	}
	if a := n.is(made.ULID, "approved draft"); a.Review != "approved" {
		t.Error(a.Review)
	}
	studio := n.as(n.eva).Get(posts + "/" + made.ULID).AssertOK().Body
	if strings.Count(studio, `"viaLink":true`) != 2 || strings.Count(studio, `"shared":true`) != 1 {
		t.Error(studio)
	}
	n.tick(24 * time.Hour)
	n.out() // an approval is not a confirmation

	// The answers come together, to who made the link, and once.
	queued := 0
	for _, one := range n.mails.QueuedEmails() {
		if account, ok := one.Mailable.(mails.Account); ok && strings.Contains(account.Subject, "January") {
			queued++
			if len(account.Text) != 2 || one.To[0] != (mail.Address{Name: n.eva.User.Name, Email: n.eva.User.Email}) {
				t.Errorf("%+v to %+v", account, one.To)
			}
		}
	}
	if n.tick(time.Hour); queued != 1 {
		t.Errorf("%d emails", queued)
	}

	// What they approved was that text, and no other.
	n.as(n.eva).PatchJSON(posts+"/"+made.ULID, map[string]any{"text": "Fresh bread at eight"}).AssertOK()
	changed := data[agenda](t, n.visit(link).AssertOK()).Posts[0]
	if changed.State != "waiting" || changed.Notes[2].Current || changed.Digest == shown.Digest {
		t.Errorf("%+v", changed)
	}
}

func TestADraftThatGoesNowhereIsApprovedAsItIs(t *testing.T) {
	n := openNewsroom(t, nil)
	made := n.write(map[string]any{"places": []any{}})
	link := n.link(nil, made)
	shown := data[agenda](t, n.visit(link).AssertOK()).Posts[0]
	if shown.Text != "Fresh bread at seven" {
		t.Errorf("%+v", shown)
	}
	n.answer(link, made.ULID, map[string]any{"kind": "approved", "name": "Zoe", "digest": shown.Digest}).AssertOK()
	n.as(n.eva).PatchJSON(posts+"/"+made.ULID, map[string]any{"text": "Something else"}).AssertOK()
	if review := n.show(made.ULID).Review; review == "approved" {
		t.Error("another text is approved")
	}
}

func TestWhatClosesALinkToPosts(t *testing.T) {
	n := openNewsroom(t, nil)
	made := n.write(nil)
	link := n.link(map[string]any{"lastDay": "2027-01-14", "password": "sourdough"}, made)
	locked := n.visit(link)
	refused(t, locked, http.StatusUnauthorized, "link.password_required")
	if strings.Contains(locked.Body, "bread") || strings.Contains(locked.Body, "January") {
		t.Error(locked.Body)
	}
	refused(t, n.answer(link, made.ULID, map[string]any{"kind": "comment", "name": "Zoe", "text": "Hi"}), http.StatusUnauthorized, "link.password_required")
	visitor := n.client.WithToken("")
	if answer := visitor.PostJSON(reviews+link.token()+"/unlock", map[string]any{"password": "wrong"}); answer.Status < 400 {
		t.Error(answer.Body)
	}
	key := data[struct {
		Key string `json:"key"`
	}](t, visitor.PostJSON(reviews+link.token()+"/unlock", map[string]any{"password": "sourdough"}).AssertOK()).Key
	open := func(l postLink) *webtest.Response {
		n.client.Travel(time.Second)

		return n.client.WithToken("").WithHeader("X-Link-Key", key).Get(reviews + l.token())
	}
	open(link).AssertOK()
	another := n.link(map[string]any{"password": "sourdough"}, made)
	refused(t, open(another), http.StatusUnauthorized, "link.password_required")

	n.as(n.eva).PatchJSON(postLinks+"/"+link.ULID, map[string]any{"password": "ciabatta"}).AssertOK()
	refused(t, open(link), http.StatusUnauthorized, "link.password_required")
	n.as(n.eva).PatchJSON(postLinks+"/"+link.ULID, map[string]any{"password": nil}).AssertOK()
	n.visit(link).AssertOK()
	refused(t, n.as(n.eva).PatchJSON(postLinks+"/"+link.ULID, map[string]any{"lastDay": "2027-01-12"}), http.StatusUnprocessableEntity, "validation.failed")

	n.client.Travel(48 * time.Hour)
	refused(t, n.visit(link), http.StatusNotFound, "resource.not_found")
	if listed := data[[]postLink](t, n.as(n.eva).Get(postLinks).AssertOK()); len(listed) != 2 || !listed[1].Ended || listed[0].Ended {
		t.Errorf("%+v", listed)
	}
	n.as(n.eva).PatchJSON(postLinks+"/"+link.ULID, map[string]any{"lastDay": nil}).AssertOK()
	n.visit(link).AssertOK()
	n.as(n.eva).Delete(postLinks + "/" + link.ULID).AssertStatus(http.StatusNoContent)
	refused(t, n.visit(link), http.StatusNotFound, "resource.not_found")
	refused(t, n.answer(link, made.ULID, map[string]any{"kind": "comment", "name": "Zoe", "text": "Hi"}), http.StatusNotFound, "resource.not_found")
	if n.audited(models.PostLinkClosed) != 1 {
		t.Error("the trail does not say that it was closed")
	}
	refused(t, n.client.WithToken("").Get(reviews+strings.Repeat("a", 64)), http.StatusNotFound, "resource.not_found")
}

func TestWhoMakesLinksToPosts(t *testing.T) {
	a := openClientele(t, map[string]string{"MD_CONNECTORS_PRIVATE_NETWORKS": "true"})
	n := &newsroom{t: t, client: a.client, mails: a.mails, page: openPage(t), ana: a.ana, eva: a.eva}
	leo := tests.Join(t, a.client, "leo@staff.example.com", models.Viewer, &a.ana.Organization)
	bia := tests.Join(t, a.client, "bia@elsewhere.example.com", models.Owner, nil)
	with := func(text string, customer any) article {
		return n.write(map[string]any{"text": text, "customerUlid": customer, "places": []any{}})
	}
	kilo, second := with("Of kilo", a.kilo.ulid), with("Also of kilo", a.kilo.ulid)
	link := n.link(nil, kilo, second)

	body := map[string]any{"name": "Mine", "posts": []string{kilo.ULID}}
	key := keyOf(t, a.client, a.ana, "Automation", models.Admin, nil).Key
	for who, token := range map[string]string{"another organization": bia.Token, "who works for another customer": a.bob.Token, "a reader": leo.Token, "the customer": a.pia.Token, "a key": key} {
		as := a.client.WithToken(token)
		for _, answer := range []*webtest.Response{as.PostJSON(postLinks, body), as.PatchJSON(postLinks+"/"+link.ULID, map[string]any{"name": "Mine"}), as.Delete(postLinks + "/" + link.ULID)} {
			if answer.Status != http.StatusNotFound && answer.Status != http.StatusForbidden && answer.Status != http.StatusUnprocessableEntity {
				t.Errorf("%s gets %d %s", who, answer.Status, answer.Body)
			}
		}
		if listed := as.Get(postLinks); strings.Contains(listed.Body, link.token()) {
			t.Errorf("%s sees the address: %s", who, listed.Body)
		}
	}
	house := func() article {
		answer := a.owner.PostJSON(posts, map[string]any{"text": "Of the house", "places": []any{}}).AssertStatus(http.StatusCreated)
		answer.Status = http.StatusOK

		return data[article](t, answer)
	}()
	refused(t, a.owner.PostJSON(postLinks, map[string]any{"name": "Both", "posts": []string{kilo.ULID, house.ULID}}), http.StatusUnprocessableEntity, "validation.failed")

	// One of them becomes of another customer, and the link opens nothing until a person looks at it.
	n.visit(link).AssertOK()
	a.owner.PatchJSON(posts+"/"+second.ULID, map[string]any{"customerUlid": a.zulu.ulid}).AssertOK()
	refused(t, n.visit(link), http.StatusNotFound, "resource.not_found")
	refused(t, n.answer(link, kilo.ULID, map[string]any{"kind": "comment", "name": "Zoe", "text": "Hi"}), http.StatusNotFound, "resource.not_found")
	if listed := data[[]postLink](t, a.owner.Get(postLinks).AssertOK()); len(listed) != 1 || !listed[0].Closed {
		t.Errorf("%+v", listed)
	}
	told := 0
	for _, one := range a.mails.QueuedEmails() {
		if account, ok := one.Mailable.(mails.Account); ok && strings.Contains(account.Subject, "closed: January") {
			told++
		}
	}
	if told != 1 {
		t.Errorf("%d emails say that it is closed", told)
	}
	n.as(a.eva).PatchJSON(postLinks+"/"+link.ULID, map[string]any{"posts": []string{kilo.ULID}}).AssertOK()
	if opened := data[agenda](t, n.visit(link).AssertOK()); len(opened.Posts) != 1 {
		t.Errorf("%+v", opened)
	}
	a.owner.PostJSON("/api/v1/customers/"+a.kilo.ulid+"/archive", nil).AssertOK()
	refused(t, n.visit(link), http.StatusNotFound, "resource.not_found")
}

func TestTheAnswersOfOneLinkAreNotInAnother(t *testing.T) {
	n := openNewsroom(t, nil)
	made := n.write(nil)
	first, second := n.link(nil, made), n.link(nil, made)
	n.answer(first, made.ULID, map[string]any{"kind": "comment", "name": "Zoe", "text": "Between us"}).AssertOK()
	if page := n.visit(second).AssertOK(); strings.Contains(page.Body, "Between us") {
		t.Error(page.Body)
	}
	if _, err := model.Query[models.PostTarget]().WhereEq("ulid", made.Places[0].ULID).Update(n.client.Context(), map[string]any{"status": models.PostPublished}); err != nil {
		t.Fatal(err)
	}
	n.as(n.eva).PatchJSON(posts+"/"+made.ULID, map[string]any{"title": "Bread again"})
	if _, err := model.Query[models.Post]().WhereEq("ulid", made.ULID).Update(n.client.Context(), map[string]any{"status": models.PostPublished}); err != nil {
		t.Fatal(err)
	}
	refused(t, n.answer(first, made.ULID, map[string]any{"kind": "changes", "name": "Zoe", "text": "Stop"}), http.StatusConflict, "post.is_out")
	n.answer(first, made.ULID, map[string]any{"kind": "comment", "name": "Zoe", "text": "It is lovely"}).AssertOK()
}
