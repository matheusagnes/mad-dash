package feature_test

import (
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"app/mails"
	"app/models"
	"app/tests"
)

func TestAnInvitationArrivesByEmailAndLetsItsReaderIn(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_STUDIO_URL": "https://bi.example.com/"})
	emails := mailtest.New(client)
	admin := tests.Join(t, client, "admin@example.com", models.Admin, nil)
	if err := model.Update(client.Context(), &admin.User, map[string]any{"name": "Ana <b>"}); err != nil {
		t.Fatal(err)
	}

	answer := client.WithToken(admin.Token).PostJSON("/api/v1/organizations/current/invitations",
		map[string]any{"email": "Bia@Example.com", "role": "editor"}).AssertStatus(http.StatusCreated)

	var link string
	emails.AssertQueued(func(m mails.OrganizationInvitation, email mail.QueuedEmail) bool {
		link = m.AcceptURL

		return email.HasTo("bia@example.com") && email.Subject == "You were invited to "+admin.Organization.Name+" on mad-dash" &&
			strings.Contains(email.HTML, `href="`+link+`"`) && strings.Contains(email.Text, link) &&
			strings.Contains(email.HTML, "Ana &lt;b&gt;") && strings.Contains(email.HTML, "<strong>editor</strong>")
	})
	token, ok := strings.CutPrefix(link, "https://bi.example.com/convite/")
	if !ok || len(token) != 64 {
		t.Fatalf("the link is %q", link)
	}
	if strings.Contains(answer.Body, token) {
		t.Error("whoever invites can read the link")
	}

	accept := "/api/v1/invitations/" + token + "/accept"
	joined := client.PostJSON(accept, map[string]any{"name": "Bia", "password": "secret-password"}).AssertStatus(http.StatusCreated)
	_, session, _ := strings.Cut(joined.Body, `"token":"`)
	session, _, _ = strings.Cut(session, `"`)
	me := client.WithToken(session).Get("/api/v1/auth/me").AssertOK().Body
	if !strings.Contains(me, admin.Organization.ULID) || !strings.Contains(me, `"role":"editor","current":true`) {
		t.Errorf("the reader is not where they were invited to: %s", me)
	}
	refused(t, client.PostJSON(accept, map[string]any{"name": "Eve", "password": "secret-password"}), http.StatusNotFound, "invitation.invalid")
}

func TestInvitationsStayInTheirOrganization(t *testing.T) {
	client := tests.New(t, nil)
	mailtest.New(client)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	invite := map[string]any{"email": "new@example.com", "role": "viewer"}
	client.WithToken(ana.Token).PostJSON("/api/v1/organizations/current/invitations", invite).AssertStatus(http.StatusCreated)
	invitation, err := model.Query[models.OrganizationInvitation]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	other := client.WithToken(bia.Token)
	path := "/api/v1/organizations/current/invitations"
	if body := other.Get(path).AssertOK().Body; body != `{"data":[]}` {
		t.Errorf("another organization sees %s", body)
	}
	refused(t, other.Delete(path+"/"+invitation.ULID), http.StatusNotFound, "resource.not_found")
	refused(t, other.PostJSON(path+"/"+invitation.ULID+"/resend", nil), http.StatusNotFound, "resource.not_found")
	other.PostJSON(path, invite).AssertStatus(http.StatusCreated)
	client.WithToken(ana.Token).Delete(path + "/" + invitation.ULID).AssertStatus(http.StatusNoContent)
}

func TestNobodyFloodsMailboxes(t *testing.T) {
	client := tests.New(t, nil)
	mailtest.New(client)
	admin := client.WithToken(tests.Join(t, client, "ana@example.com", models.Owner, nil).Token)
	for range 10 {
		admin.PostJSON("/api/v1/organizations/current/invitations", nil).AssertStatus(http.StatusUnprocessableEntity)
	}
	refused(t, admin.PostJSON("/api/v1/organizations/current/invitations", nil), http.StatusTooManyRequests, "rate_limit.exceeded")
}

// PHP shares the database and cannot run these jobs.
func TestEmailsWaitInTheTablesOfGo(t *testing.T) {
	client := tests.New(t, map[string]string{"QUEUE_CONNECTION": "database"})
	admin := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	client.WithToken(admin.Token).PostJSON("/api/v1/organizations/current/invitations",
		map[string]any{"email": "new@example.com", "role": "viewer"}).AssertStatus(http.StatusCreated)

	client.AssertDatabaseCount("go_jobs", 1).AssertDatabaseEmpty("jobs")
	client.Command("queue:work --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseEmpty("go_jobs").AssertDatabaseEmpty("go_failed_jobs")
}
