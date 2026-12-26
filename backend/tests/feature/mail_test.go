package feature_test

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/models"
	"app/tests"
)

const mailURL = "/api/v1/organizations/current/mail"

// postOffice is a server of email that keeps what it is told. It refuses the addresses of refuse.
type postOffice struct {
	port   int
	refuse string
	mutex  sync.Mutex
	heard  strings.Builder
}

func (p *postOffice) said() string {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	return p.heard.String()
}

func openPostOffice(t *testing.T, refuse string) *postOffice {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	p := &postOffice{port: listener.Addr().(*net.TCPAddr).Port, refuse: refuse}
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go p.serve(connection)
		}
	}()

	return p
}

func (p *postOffice) serve(connection net.Conn) {
	defer connection.Close()
	answer := func(text string) { fmt.Fprintf(connection, "%s\r\n", text) }
	answer("220 ready")
	lines, inside := bufio.NewScanner(connection), false
	for lines.Scan() {
		line := lines.Text()
		p.mutex.Lock()
		p.heard.WriteString(line + "\n")
		p.mutex.Unlock()
		switch {
		case inside && line == ".":
			inside = false
			answer("250 queued")
		case inside:
		case strings.HasPrefix(line, "EHLO"):
			answer("250 hello")
		case line == "DATA":
			inside = true
			answer("354 send")
		case p.refuse != "" && line == "RCPT TO:<"+p.refuse+">":
			answer("550 nobody")
		case line == "QUIT":
			answer("221 bye")

			return
		default:
			answer("250 ok")
		}
	}
}

func mailOf(change map[string]any) map[string]any {
	sent := map[string]any{"senderName": nil, "replyTo": nil, "style": "separate", "domains": []string{}, "server": nil}
	for name, value := range change {
		sent[name] = value
	}

	return sent
}

func (p *postOffice) server(change map[string]any) map[string]any {
	server := map[string]any{"host": "127.0.0.1", "port": p.port, "encryption": "none", "senderAddress": "bi@acme.example"}
	for name, value := range change {
		server[name] = value
	}

	return server
}

func TestAnOrganizationSendsThroughItsOwnServer(t *testing.T) {
	w := tell(t, nil)
	owner, office := w.client.WithToken(w.ana.Token), openPostOffice(t, "")
	contains(t, owner.Get(mailURL).AssertOK().Body, `"server":null`)

	// It is tried before it is saved, and only with who asks.
	settings := mailOf(map[string]any{"senderName": "Acme Análises", "replyTo": "help@acme.example", "server": office.server(nil)})
	contains(t, owner.PostJSON(mailURL+"/test", settings).AssertOK().Body, `"ok":true,"error":null,"to":"ana@example.com"`)
	contains(t, office.said(), "RCPT TO:<ana@example.com>")
	contains(t, owner.Get(mailURL).AssertOK().Body, `"server":null`)

	contains(t, owner.PutJSON(mailURL, settings).AssertOK().Body, `"senderAddress":"bi@acme.example"`)
	w.subscription(map[string]any{"channels": []string{}, "recipients": []string{"board@example.com", "cfo@example.com"}})
	w.client.Travel(time.Hour)
	w.run()
	said := office.said()
	for _, want := range []string{"MAIL FROM:<bi@acme.example>", "RCPT TO:<board@example.com>", "RCPT TO:<cfo@example.com>", "Reply-To: help@acme.example", "<bi@acme.example>", "From: =?utf-8?q?Acme_An=C3=A1lises?="} {
		contains(t, said, want)
	}
	if strings.Count(said, "\nDATA") != 3 {
		t.Errorf("there were %d emails", strings.Count(said, "\nDATA"))
	}
	if got := len(w.sent.Emails()); got != 0 {
		t.Errorf("the server of the installation sent %d", got)
	}
	// The emails about accounts still leave by the server of the installation.
	owner.PostJSON("/api/v1/organizations/current/invitations", map[string]any{"email": "new@example.com", "role": "viewer"}).AssertStatus(http.StatusCreated)
	if got := w.sent.QueuedEmails(); len(got) != 1 || got[0].From.Email == "bi@acme.example" {
		t.Errorf("the invitation went %v", got)
	}
	contains(t, owner.Get(trail+"?action=mail_changed").AssertOK().Body, `"server":"127.0.0.1"`)
}

func TestThePeopleOfOneDeliveryMayBeHidden(t *testing.T) {
	for style, want := range map[string]struct {
		emails int
		has    string
		not    string
	}{
		"separate": {2, "To: board@example.com", "Cc:"},
		"cc":       {1, "Cc: cfo@example.com", "nothing"},
		"bcc":      {1, `To: "Laravel" <bi@acme.example>`, "To: board@example.com"},
	} {
		w, office := tell(t, nil), openPostOffice(t, "")
		w.client.WithToken(w.ana.Token).PutJSON(mailURL, mailOf(map[string]any{"style": style, "server": office.server(nil)})).AssertOK()
		w.subscription(map[string]any{"channels": []string{}, "recipients": []string{"board@example.com", "cfo@example.com"}})
		w.client.Travel(time.Hour)
		w.run()
		said := office.said()
		contains(t, said, want.has)
		contains(t, said, "RCPT TO:<cfo@example.com>")
		if strings.Count(said, "\nDATA") != want.emails || strings.Contains(said, "\n"+want.not) {
			t.Errorf("%s: heard\n%s", style, said)
		}
	}

	// One address that does not exist does not leave the others without theirs.
	w, office := tell(t, nil), openPostOffice(t, "gone@example.com")
	w.client.WithToken(w.ana.Token).PutJSON(mailURL, mailOf(map[string]any{"style": "bcc", "server": office.server(nil)})).AssertOK()
	url := w.subscription(map[string]any{"channels": []string{}, "recipients": []string{"board@example.com", "gone@example.com"}})
	w.client.Travel(time.Hour)
	w.run()
	contains(t, office.said(), "To: board@example.com")
	contains(t, w.client.WithToken(w.eva.Token).Get(strings.TrimSuffix(url, "/"+url[strings.LastIndex(url, "/")+1:])).AssertOK().Body, `"accepted":1,"failed":1`)
}

func TestOnlyApprovedDomainsReceive(t *testing.T) {
	w := tell(t, nil)
	owner, eva := w.client.WithToken(w.ana.Token), w.client.WithToken(w.eva.Token)
	old := w.subscription(map[string]any{"channels": []string{}, "recipients": []string{"ex@rival.example", "ana@example.com"}})
	owner.PutJSON(mailURL, mailOf(map[string]any{"domains": []string{"@Acme.example", "acme.example"}})).AssertOK()
	contains(t, owner.Get(mailURL).AssertOK().Body, `"domains":["acme.example"]`)

	alerts := widgets + "/" + w.widget + "/alerts"
	alert := func(to string) map[string]any {
		return map[string]any{"metricPath": "value", "operator": "gt", "threshold": 30, "recipients": []string{to}, "channels": []string{}}
	}
	for _, body := range []string{
		eva.PostJSON(alerts, alert("me@gmail.example")).AssertStatus(http.StatusUnprocessableEntity).Body,
		eva.PostJSON(alerts, alert("me@sub.acme.example")).AssertStatus(http.StatusUnprocessableEntity).Body,
		eva.PostJSON(w.board+"/subscriptions", map[string]any{"scheduleKind": "daily", "hour": 11, "recipients": []string{"me@gmail.example"}, "channels": []string{}}).AssertStatus(http.StatusUnprocessableEntity).Body,
		owner.PostJSON(channels, map[string]any{"type": "email", "name": "Out", "config": map[string]any{"recipients": []string{"me@gmail.example"}}}).AssertStatus(http.StatusUnprocessableEntity).Body,
	} {
		contains(t, body, "domain_not_approved")
	}
	eva.PostJSON(alerts, alert("Someone@ACME.example")).AssertStatus(http.StatusCreated)
	eva.PostJSON(alerts, alert("eva@example.com")).AssertStatus(http.StatusCreated) // a member

	// What was saved before the rule is still there, and sends nothing outside.
	eva.PatchJSON(old, map[string]any{"hour": 12, "recipients": []string{"ex@rival.example", "ana@example.com"}}).AssertOK()
	w.client.Travel(2 * time.Hour)
	w.client.Command("mad-dash:send-subscriptions").AssertSuccessful()
	emails := w.sent.Emails()
	if len(emails) != 1 || !emails[0].HasTo("ana@example.com") {
		t.Errorf("sent %d emails", len(emails))
	}
}

func TestThePasswordOfTheServerOnlyGoesWhereItWasTypedFor(t *testing.T) {
	w := tell(t, nil)
	owner, office := w.client.WithToken(w.ana.Token), openPostOffice(t, "")
	locked := office.server(map[string]any{"encryption": "starttls", "username": "bi", "password": "s3cret-of-mail"})
	saved := owner.PutJSON(mailURL, mailOf(map[string]any{"server": locked})).AssertOK().Body
	contains(t, saved, `"hasPassword":true`)
	if strings.Contains(saved+owner.Get(mailURL).AssertOK().Body, "s3cret") {
		t.Error("the password is shown")
	}
	stored, err := db.Table("mail_settings").Value[string](w.client.Context(), "password")
	if err != nil || stored == "" || strings.Contains(stored, "s3cret") {
		t.Errorf("stored %q, %v", stored, err)
	}
	without := func(change map[string]any) map[string]any {
		server := office.server(map[string]any{"encryption": "starttls", "username": "bi"})
		for name, value := range change {
			server[name] = value
		}

		return mailOf(map[string]any{"server": server})
	}
	owner.PutJSON(mailURL, without(nil)).AssertOK()
	for _, change := range []map[string]any{{"host": "localhost"}, {"port": 2526}, {"username": "other"}, {"encryption": "tls"}} {
		for _, response := range []string{
			owner.PutJSON(mailURL, without(change)).AssertStatus(http.StatusUnprocessableEntity).Body,
			owner.PostJSON(mailURL+"/test", without(change)).AssertStatus(http.StatusUnprocessableEntity).Body,
		} {
			contains(t, response, "password_again")
		}
	}
	contains(t, owner.PutJSON(mailURL, without(map[string]any{"encryption": "none", "password": "x"})).AssertStatus(http.StatusUnprocessableEntity).Body, "open_password")
	// The server speaks in the clear, so it is told nothing.
	contains(t, owner.PostJSON(mailURL+"/test", without(nil)).AssertOK().Body, "offers no encryption")
	if strings.Contains(office.said(), "AUTH") || strings.Contains(office.said(), "MAIL FROM") {
		t.Errorf("heard %s", office.said())
	}
}

func TestWhoSetsHowEmailsLeave(t *testing.T) {
	w := &told{t: t, client: tests.New(t, map[string]string{"MD_BLOCK_PRIVATE_NETWORKS": "true"})}
	w.ana = tests.Join(t, w.client, "ana@example.com", models.Owner, nil)
	w.eva = tests.Join(t, w.client, "eva@example.com", models.Editor, &w.ana.Organization)
	w.lend("Almost", []string{"settings", "monitoring", "deliveries", "data"}, w.eva)
	owner, office := w.client.WithToken(w.ana.Token), openPostOffice(t, "")
	for _, token := range []string{w.eva.Token, tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization).Token} {
		client := w.client.WithToken(token)
		refused(t, client.Get(mailURL), http.StatusForbidden, "auth.forbidden")
		refused(t, client.PutJSON(mailURL, mailOf(nil)), http.StatusForbidden, "auth.forbidden")
		refused(t, client.PostJSON(mailURL+"/test", mailOf(nil)), http.StatusForbidden, "auth.forbidden")
	}
	owner.PutJSON(mailURL, mailOf(map[string]any{"senderName": "Acme"})).AssertOK()
	contains(t, w.client.WithToken(outsider(t, w).Token).Get(mailURL).AssertOK().Body, `"senderName":null`)

	contains(t, owner.PutJSON(mailURL, mailOf(map[string]any{"server": office.server(nil)})).AssertStatus(http.StatusUnprocessableEntity).Body, "private")
	for name, wrong := range map[string]any{
		"senderName": "Acme\r\nBcc: x@evil.example", "replyTo": "not an address", "style": "everybody", "domains": []string{"*"},
		"server": map[string]any{"host": "a b", "port": 25, "encryption": "tls", "senderAddress": "bi@acme.example"},
	} {
		if status := owner.PutJSON(mailURL, mailOf(map[string]any{name: wrong})).Status; status != http.StatusUnprocessableEntity {
			t.Errorf("%s: got %d", name, status)
		}
	}
	contains(t, owner.Get(mailURL).AssertOK().Body, `"senderName":"Acme"`)
}
