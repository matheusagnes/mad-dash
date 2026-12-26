package feature_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json/v2"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"go.laravel.com/auth/social"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/webtest"

	"app/mails"
	"app/models"
	"app/tests"
	"app/tokens"
)

const (
	myPasskeys = "/api/v1/me/passkeys"
	studioAt   = "https://studio.example.test"
	present    = 1
	verified   = 4
)

// device is a phone that keeps one key.
type device struct {
	key     *ecdsa.PrivateKey
	id      []byte
	handle  string
	origin  string
	site    string
	flags   byte
	counter uint32
	// synced devices share the key, so they count nothing.
	synced bool
}

type question struct {
	Question string
	Options  struct {
		Challenge string
		RPID      string `json:"rpId"`
		User      struct{ ID string }
		Exclude   []struct{ ID string } `json:"excludeCredentials"`
	}
}

func newDevice(t *testing.T) *device {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 32)
	rand.Read(id)

	return &device{key: key, id: id, origin: studioAt, site: "studio.example.test", flags: present | verified}
}

func letters(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (d *device) said(what, challenge string) []byte {
	content, _ := json.Marshal(map[string]any{"type": what, "challenge": challenge, "origin": d.origin, "crossOrigin": false})

	return content
}

func (d *device) data(more byte) []byte {
	site := sha256.Sum256([]byte(d.site))

	return binary.BigEndian.AppendUint32(append(site[:], d.flags|more), d.counter)
}

func (d *device) made(t *testing.T, q question) string {
	t.Helper()
	d.handle = q.Options.User.ID
	point, err := d.key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	public, err := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: point[1:33], -3: point[33:]})
	if err != nil {
		t.Fatal(err)
	}
	about := append(d.data(0x40), make([]byte, 16)...)
	about = append(binary.BigEndian.AppendUint16(about, uint16(len(d.id))), d.id...)
	object, err := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": append(about, public...)})
	if err != nil {
		t.Fatal(err)
	}

	return d.answer(map[string]any{"clientDataJSON": letters(d.said("webauthn.create", q.Options.Challenge)), "attestationObject": letters(object)})
}

func (d *device) signed(t *testing.T, q question) string {
	t.Helper()
	if !d.synced {
		d.counter++
	}
	about, said := d.data(0), d.said("webauthn.get", q.Options.Challenge)
	hash := sha256.Sum256(said)
	sum := sha256.Sum256(append(about, hash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, d.key, sum[:])
	if err != nil {
		t.Fatal(err)
	}

	return d.answer(map[string]any{
		"clientDataJSON": letters(said), "authenticatorData": letters(about), "signature": letters(signature), "userHandle": d.handle,
	})
}

func (d *device) answer(response map[string]any) string {
	content, _ := json.Marshal(map[string]any{"id": letters(d.id), "rawId": letters(d.id), "type": "public-key", "response": response})

	return string(content)
}

func withPasskeys(t *testing.T, more ...string) *laraveltest.Client {
	t.Helper()
	client := tests.New(t, with(withSocial, append([]string{"MD_AUTH_PER_MINUTE", "100"}, more...)...))
	client.Freeze()

	return client
}

// keep adds the device to the account of the client.
func (d *device) keep(t *testing.T, client *laraveltest.Client, proof map[string]any) {
	t.Helper()
	q := data[question](t, client.PostJSON(myPasskeys+"/question", proof))
	client.PostJSON(myPasskeys, map[string]any{"name": "Phone", "question": q.Question, "credential": d.made(t, q)}).AssertCreated()
}

func ask(t *testing.T, client *laraveltest.Client) question {
	t.Helper()

	return data[question](t, client.PostJSON("/api/v1/auth/passkey/question", nil))
}

func (d *device) enter(t *testing.T, client *laraveltest.Client) *webtest.Response {
	t.Helper()
	q := ask(t, client)

	return client.PostJSON("/api/v1/auth/passkey", map[string]any{"question": q.Question, "credential": d.signed(t, q)})
}

func passkeyRefused(t *testing.T, response *webtest.Response) {
	t.Helper()
	refused(t, response, http.StatusUnprocessableEntity, "auth.passkey_refused")
}

var password = map[string]any{"currentPassword": tests.Password}

func TestAPasskeyOpensTheAccount(t *testing.T) {
	client := withPasskeys(t)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	tests.Join(t, client, "eva@example.com", models.Owner, nil)
	signedIn := client.WithToken(ana.Token)
	if body := client.Get("/api/v1/auth/sso-config").Body; strings.Contains(body, "passkeys") {
		t.Errorf("offers what nobody has: %s", body)
	}

	invalid(t, signedIn.PostJSON(myPasskeys+"/question", map[string]any{"currentPassword": "wrong"}), "currentPassword", "current_password")
	phone := newDevice(t)
	phone.keep(t, signedIn, password)
	contains(t, client.Get("/api/v1/auth/sso-config").Body, `"passkeys":true`)

	session := data[struct {
		Token string
		User  struct{ Email string }
	}](t, phone.enter(t, client))
	if session.User.Email != "ana@example.com" {
		t.Errorf("opened %s", session.User.Email)
	}
	again := client.WithToken(session.Token)
	contains(t, again.Get(here).AssertOK().Body, `"ulid"`)
	contains(t, again.Get("/api/v1/me/account").Body, `"method":"passkey"`)
	contains(t, again.Get(myPasskeys).Body, `"name":"Phone"`)

	// The same device is not asked to keep a second one.
	if q := data[question](t, signedIn.PostJSON(myPasskeys+"/question", password)); len(q.Options.Exclude) != 1 {
		t.Errorf("excludes %v", q.Options.Exclude)
	}
}

func TestWhatDoesNotProveWhoSomebodyIs(t *testing.T) {
	client := withPasskeys(t)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Owner, nil)
	phone := newDevice(t)
	phone.keep(t, client.WithToken(ana.Token), password)
	enter := func(q question, credential string) *webtest.Response {
		return client.PostJSON("/api/v1/auth/passkey", map[string]any{"question": q.Question, "credential": credential})
	}

	t.Run("an answer that was used", func(t *testing.T) {
		tablet := newDevice(t)
		tablet.synced = true
		tablet.keep(t, client.WithToken(ana.Token), password)
		q := ask(t, client)
		credential := tablet.signed(t, q)
		enter(q, credential).AssertOK()
		passkeyRefused(t, enter(q, credential))
	})
	t.Run("an answer to something else", func(t *testing.T) {
		passkeyRefused(t, enter(ask(t, client), phone.signed(t, ask(t, client))))
	})
	t.Run("an answer that is late", func(t *testing.T) {
		q := ask(t, client)
		client.Travel(5 * time.Minute)
		passkeyRefused(t, enter(q, phone.signed(t, q)))
	})
	t.Run("a device that did not check the person", func(t *testing.T) {
		careless := *phone
		careless.flags = present
		passkeyRefused(t, careless.enter(t, client))
	})
	t.Run("another page", func(t *testing.T) {
		copied := *phone
		copied.origin = "https://studio.example.evil"
		passkeyRefused(t, copied.enter(t, client))
	})
	t.Run("another key", func(t *testing.T) {
		other := newDevice(t)
		other.id, other.handle, other.counter = phone.id, phone.handle, phone.counter
		passkeyRefused(t, other.enter(t, client))
	})
	t.Run("another person", func(t *testing.T) {
		tablet := newDevice(t)
		tablet.keep(t, client.WithToken(eva.Token), password)
		tablet.handle = phone.handle
		passkeyRefused(t, tablet.enter(t, client))
	})
	t.Run("a copy of the key", func(t *testing.T) {
		phone.enter(t, client).AssertOK()
		phone.counter = 0
		passkeyRefused(t, phone.enter(t, client))
	})
	t.Run("a question for somebody else", func(t *testing.T) {
		q := data[question](t, client.WithToken(ana.Token).PostJSON(myPasskeys+"/question", password))
		passkeyRefused(t, client.WithToken(eva.Token).PostJSON(myPasskeys, map[string]any{"name": "x", "question": q.Question, "credential": newDevice(t).made(t, q)}))
	})
	t.Run("a deactivated account", func(t *testing.T) {
		laptop := newDevice(t)
		laptop.keep(t, client.WithToken(ana.Token), password)
		if _, err := db.Table("users").WhereEq("id", ana.User.ID).Update(client.Context(), db.Values{"deactivated_at": "2026-01-01 00:00:00"}); err != nil {
			t.Fatal(err)
		}
		passkeyRefused(t, laptop.enter(t, client))
	})
}

func TestAPasskeyIsBothSteps(t *testing.T) {
	client := withPasskeys(t)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	signedIn := client.WithToken(ana.Token)
	app, _ := enroll(t, signedIn)
	client.Travel(time.Minute)

	// The new key opens the account alone, so adding it takes everything that signing in does.
	invalid(t, signedIn.PostJSON(myPasskeys+"/question", password), "code", "required")
	phone := newDevice(t)
	phone.keep(t, signedIn, map[string]any{"currentPassword": tests.Password, "code": app.code(t)})
	entered := data[struct{ Token string }](t, phone.enter(t, client))
	client.WithToken(entered.Token).Get(here).AssertOK()
}

func TestAPasskeyEntersWhereASecondFactorIsRequired(t *testing.T) {
	client := withPasskeys(t)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	phone := newDevice(t)
	phone.keep(t, client.WithToken(ana.Token), password)
	if _, err := db.Table("organizations").Update(client.Context(), db.Values{"requires_second_factor": true}); err != nil {
		t.Fatal(err)
	}
	refused(t, client.WithToken(ana.Token).Get(here), http.StatusForbidden, "auth.second_factor_required")
	entered := data[struct{ Token string }](t, phone.enter(t, client))
	client.WithToken(entered.Token).Get(here).AssertOK()

	program := connected(t, client, tests.Person{User: ana.User, Organization: ana.Organization, Token: entered.Token})
	list := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}
	client.WithToken(program.secret).PostJSON("/mcp/v1", list).AssertOK()
	if _, err := db.Table("passkeys").Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
	refused(t, client.WithToken(program.secret).PostJSON("/mcp/v1", list), http.StatusForbidden, "auth.second_factor_required")
}

func TestACompanyDecidesAboutPasskeys(t *testing.T) {
	client := withPasskeys(t)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Viewer, &ana.Organization)
	phone := newDevice(t)
	phone.keep(t, client.WithToken(bia.Token), password)
	if _, err := db.Table("organization_user").WhereEq("user_id", bia.User.ID).Update(client.Context(), db.Values{"provision_source": models.SCIM}); err != nil {
		t.Fatal(err)
	}
	refused(t, phone.enter(t, client), http.StatusForbidden, "sso.use_organization")
	contains(t, client.WithToken(bia.Token).Get(myPasskeys).Body, `"mine":false`)
	refused(t, client.WithToken(bia.Token).PostJSON(myPasskeys+"/question", password), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(bia.Token).PostJSON(myPasskeys, nil), http.StatusForbidden, "auth.forbidden")
}

func TestOnlyTheirOwnPasskeysAreRemoved(t *testing.T) {
	client := withPasskeys(t)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Admin, &ana.Organization)
	phone := newDevice(t)
	phone.keep(t, client.WithToken(ana.Token), password)
	list := data[struct{ Passkeys []struct{ ID int64 } }](t, client.WithToken(ana.Token).Get(myPasskeys))
	one := myPasskeys + "/" + strconv.FormatInt(list.Passkeys[0].ID, 10)

	contains(t, client.WithToken(bia.Token).Get(myPasskeys).Body, `"passkeys":[]`)
	client.WithToken(bia.Token).Delete(one).AssertNotFound()
	// The provider of one organization does not decide about the account in the others.
	narrow, err := tokens.Issue(client.Context(), &ana.User, tokens.Session{Method: models.BySAML, OnlyIn: &ana.Organization.ID})
	if err != nil {
		t.Fatal(err)
	}
	refused(t, client.WithToken(narrow).Delete(one), http.StatusForbidden, "auth.forbidden")
	phone.enter(t, client).AssertOK()
	client.WithToken(ana.Token).Delete(one).AssertNoContent()
	passkeyRefused(t, phone.enter(t, client))
	contains(t, client.WithToken(ana.Token).Get("/api/v1/me/sign-ins").Body, `"passkey_removed"`)
}

// Whoever made an account with the address of somebody else must not keep a way in.
func TestAPasskeyDoesNotOutliveAFalseOwner(t *testing.T) {
	client := withPasskeys(t)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	if _, err := db.Table("users").Update(client.Context(), db.Values{"email_verified_at": nil}); err != nil {
		t.Fatal(err)
	}
	phone := newDevice(t)
	phone.keep(t, client.WithToken(ana.Token), password)
	if what, value := arrive(t, client, social.Google, google("1", "ana@example.com", true)); what != "token" {
		t.Fatalf("%s: %s", what, value)
	}
	client.AssertDatabaseCount("passkeys", 0)
	passkeyRefused(t, phone.enter(t, client))
}

func TestChoosingAPasswordByEmailEndsThePasskeysOfAFalseOwner(t *testing.T) {
	for _, checked := range []bool{false, true} {
		client := tests.New(t, with(withEmail, "MD_STUDIO_URL", "https://bi.example.com"))
		emails := mailtest.New(client)
		ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
		var since any
		if checked {
			since = "2026-01-01 00:00:00"
		}
		if _, err := db.Table("users").Update(client.Context(), db.Values{"email_verified_at": since}); err != nil {
			t.Fatal(err)
		}
		phone := newDevice(t)
		phone.origin, phone.site = "https://bi.example.com", "bi.example.com"
		phone.keep(t, client.WithToken(ana.Token), password)
		emails.AssertQueued(func(m mails.Account, email mail.QueuedEmail) bool {
			return email.HasTo("ana@example.com") && strings.Contains(m.Subject, "passkey") && strings.Contains(email.HTML, "Phone")
		})

		client.PostJSON(forgot, map[string]any{"email": "ana@example.com"}).AssertNoContent()
		client.PostJSON(choose, map[string]any{"token": links(emails)[0], "password": "another horse"}).AssertNoContent()
		if entered := phone.enter(t, client).Status == http.StatusOK; entered != checked {
			t.Errorf("address checked before: %v, and the passkey opens it: %v", checked, entered)
		}
	}
}

// An account that is in no organization goes to the directory that asks for its address.
func TestAnAccountTakenByADirectoryLosesItsPasskeys(t *testing.T) {
	client := withPasskeys(t)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Viewer, &ana.Organization)
	newDevice(t).keep(t, client.WithToken(bia.Token), password)
	if _, err := db.Table("organization_user").WhereEq("user_id", bia.User.ID).Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
	directoryOf(t, client, ana).create("bia@example.com", "")
	client.AssertDatabaseCount("passkeys", 0)
}

func TestPasskeysNeedAName(t *testing.T) {
	client := withPasskeys(t, "MD_STUDIO_URL", "http://192.0.2.7:8080")
	refused(t, client.PostJSON("/api/v1/auth/passkey/question", nil), http.StatusNotFound, "auth.passkey_refused")
}
