package feature_test

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/notify"
	"app/services"
	"app/tests"
	"app/tokens"
)

const myDevices = "/api/v1/me/devices"

// phones is the service that carries the notices, and the browsers that open them.
type phones struct {
	t      *testing.T
	client *laraveltest.Client

	lock   sync.Mutex
	status int
	keys   map[string]*ecdh.PrivateKey // by endpoint
	shown  map[string][]notify.Notice
}

type carrier func(*http.Request) (*http.Response, error)

func (c carrier) RoundTrip(r *http.Request) (*http.Response, error) { return c(r) }

func openPhones(t *testing.T, client *laraveltest.Client) *phones {
	p := &phones{t: t, client: client, status: http.StatusCreated, keys: map[string]*ecdh.PrivateKey{}, shown: map[string][]notify.Notice{}}
	in := services.From(client.Context())
	in.Sender = in.Sender.Through(func(next http.RoundTripper) http.RoundTripper {
		return carrier(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "web.push.apple.com" {
				return next.RoundTrip(r)
			}

			return p.carry(r)
		})
	})

	return p
}

var secretOfPhone = base64.RawURLEncoding.EncodeToString([]byte("sixteen bytes ok"))

// ask is what a browser sends to have notices.
func (p *phones) ask(name string) map[string]any {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		p.t.Fatal(err)
	}
	endpoint := "https://web.push.apple.com/" + name
	p.lock.Lock()
	defer p.lock.Unlock()
	p.keys[endpoint] = key

	return map[string]any{"endpoint": endpoint, "p256dh": base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), "auth": secretOfPhone}
}

func (p *phones) add(token, name string) string {
	p.t.Helper()
	body := p.client.WithToken(token).PostJSON(myDevices, p.ask(name)).AssertStatus(http.StatusCreated).Body
	var added struct{ Data struct{ ID int64 } }
	if err := json.Unmarshal([]byte(body), &added, json.MatchCaseInsensitiveNames(true)); err != nil {
		p.t.Fatal(err)
	}

	return myDevices + "/" + strconv.FormatInt(added.Data.ID, 10)
}

func (p *phones) carry(r *http.Request) (*http.Response, error) {
	p.lock.Lock()
	defer p.lock.Unlock()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	if p.status == http.StatusCreated {
		var notice notify.Notice
		if err := json.Unmarshal(p.open(r.URL.String(), body), &notice); err != nil {
			p.t.Error(err)
		}
		p.proven(r)
		p.shown[r.URL.Path[1:]] = append(p.shown[r.URL.Path[1:]], notice)
	}

	return &http.Response{StatusCode: p.status, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
}

// open is what the browser does with RFC 8291.
func (p *phones) open(endpoint string, body []byte) []byte {
	derive := func(secret, salt []byte, info string, size int) []byte {
		key, err := hkdf.Key(sha256.New, secret, salt, info, size)
		if err != nil {
			p.t.Error(err)
		}

		return key
	}
	key, salt, theirs := p.keys[endpoint], body[:16], body[21:86]
	sender, err := ecdh.P256().NewPublicKey(theirs)
	if err != nil {
		p.t.Error(err)

		return nil
	}
	shared, err := key.ECDH(sender)
	if err != nil {
		p.t.Error(err)
	}
	secret := derive(shared, []byte("sixteen bytes ok"), "WebPush: info\x00"+string(key.PublicKey().Bytes())+string(theirs), 32)
	block, err := aes.NewCipher(derive(secret, salt, "Content-Encoding: aes128gcm\x00", 16))
	if err != nil {
		p.t.Error(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		p.t.Error(err)
	}
	plain, err := gcm.Open(nil, derive(secret, salt, "Content-Encoding: nonce\x00", 12), body[86:], nil)
	if err != nil {
		p.t.Error(err)

		return nil
	}

	return plain[:len(plain)-1]
}

// proven checks who sends with the key that the browser asked with.
func (p *phones) proven(r *http.Request) {
	proof, key, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Authorization"), "vapid t="), ", k=")
	parts := strings.Split(proof, ".")
	point, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil || len(parts) != 3 {
		p.t.Errorf("proof %q", r.Header.Get("Authorization"))

		return
	}
	public, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
	if err != nil {
		p.t.Error(err)

		return
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		p.t.Error(err)
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(public, sum[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		p.t.Error("the signature is of somebody else")
	}
	claims, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		p.t.Error(err)
	}
	contains(p.t, string(claims), `"aud":"https://web.push.apple.com"`)
}

func (p *phones) expect(name string, count int) []notify.Notice {
	p.t.Helper()
	p.lock.Lock()
	defer p.lock.Unlock()
	if got := p.shown[name]; len(got) != count {
		p.t.Errorf("%s showed %+v, and not %d notices", name, got, count)
	}

	return p.shown[name]
}

func (p *phones) listed(token string) string {
	return p.client.WithToken(token).Get(myDevices).AssertOK().Body
}

func TestAPhoneShowsWhatItsPersonReceivesByEmail(t *testing.T) {
	w := tell(t, map[string]string{"MD_STUDIO_URL": "https://bi.example.com"})
	p := openPhones(t, w.client)
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	bob := tests.Join(t, w.client, "bob@example.com", models.Owner, nil)
	p.add(w.eva.Token, "eva")
	p.add(w.ana.Token, "ana")
	p.add(leo.Token, "leo")
	p.add(bob.Token, "bob")
	email := ulidOf(t, w.client.WithToken(w.ana.Token).PostJSON(channels, map[string]any{
		"type": "email", "name": "Readers", "config": map[string]any{"recipients": []string{"leo@example.com"}},
	}).AssertStatus(http.StatusCreated).Body)
	// Bob is of another organization: the email is his to read, and his phone is not of here.
	w.alert(map[string]any{"recipients": []string{"EVA@example.com", "bob@example.com"}, "channels": []string{email}})
	w.subscription(map[string]any{"recipients": []string{"eva@example.com"}, "channels": []string{}})
	w.run()
	for _, name := range []string{"eva", "leo"} {
		for _, notice := range p.expect(name, 1) {
			if notice.Title != "Revenue" || notice.Body != "35 > 30" || notice.Path != "/widgets/"+w.widget {
				t.Errorf("%s sees %+v", name, notice)
			}
		}
	}
	p.expect("ana", 0)
	p.expect("bob", 0)
	w.expect(3, 0)
	contains(t, p.listed(w.eva.Token), `"failed":false`)

	w.client.Travel(30 * time.Minute)
	w.run()
	if notices := p.expect("eva", 2); len(notices) == 2 && (notices[1].Title != "Sales" || !strings.Contains(notices[1].Body, "south: 30")) {
		t.Errorf("a dashboard comes as %+v", notices[1])
	}

	// Whoever is not of the organization any more hears nothing.
	w.client.WithToken(w.ana.Token).Delete("/api/v1/organizations/members/" + leo.User.ULID).AssertNoContent()
	w.client.Travel(time.Hour)
	w.run()
	p.expect("leo", 1)
}

func TestTheNoticesOfADeviceEndWithItsSession(t *testing.T) {
	client := tests.New(t, nil)
	p := openPhones(t, client)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	enter := func() string {
		token, err := tokens.Issue(client.Context(), &ana.User, tokens.Session{Method: models.ByPassword})
		if err != nil {
			t.Fatal(err)
		}

		return token
	}
	left := func(after string, count int) {
		t.Helper()
		if got, err := model.Query[models.PushDevice]().Count(client.Context()); err != nil || int(got) != count {
			t.Errorf("after %s there are %d devices, and not %d %v", after, got, count, err)
		}
	}
	first := enter()
	p.add(first, "phone")
	client.WithToken(first).Post("/api/v1/auth/logout", nil).AssertNoContent()
	left("signing out", 0)

	p.add(enter(), "phone")
	client.WithToken(ana.Token).Delete("/api/v1/me/sessions").AssertNoContent()
	left("ending the other sessions", 0)

	// One that is only over leaves them, until the password changes.
	p.add(enter(), "phone")
	client.Travel(60 * 24 * time.Hour)
	if err := tokens.Prune(client.Context()); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseCount("personal_access_tokens", 0)
	left("some time", 1)
	again := enter()
	device := myDevices + "/" + strconv.FormatInt(data[struct{ Devices []struct{ ID int64 } }](t, client.WithToken(again).Get(myDevices)).Devices[0].ID, 10)
	client.WithToken(again).PutJSON(device, p.ask("phone")).AssertOK()
	client.WithToken(again).Post("/api/v1/auth/logout", nil).AssertNoContent()
	left("signing out of the session that it was tied to", 0)

	p.add(enter(), "phone")
	if _, err := model.Query[models.PushDevice]().Update(client.Context(), db.Values{"token_id": nil}); err != nil {
		t.Fatal(err)
	}
	if err := tokens.RevokeAll(client.Context(), ana.User.ID); err != nil {
		t.Fatal(err)
	}
	left("a new password", 0)
}

func TestADeviceIsOnlyOfItsPerson(t *testing.T) {
	client := tests.New(t, nil)
	p := openPhones(t, client)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, &ana.Organization)
	device := p.add(ana.Token, "phone")
	other := client.WithToken(bia.Token)
	refused(t, other.PostJSON(device+"/test", nil), http.StatusNotFound, "resource.not_found")
	refused(t, other.PutJSON(device, p.ask("phone")), http.StatusNotFound, "resource.not_found")
	refused(t, other.Delete(device), http.StatusNotFound, "resource.not_found")
	contains(t, p.listed(bia.Token), `"devices":[]`)

	mine := client.WithToken(ana.Token)
	mine.PutJSON(device, p.ask("phone")).AssertOK()
	mine.PostJSON(device+"/test", nil).AssertNoContent()
	p.expect("phone", 1)

	// The same browser with somebody else in it shows nothing of who was there.
	p.add(bia.Token, "phone")
	contains(t, p.listed(ana.Token), `"devices":[]`)

	refused(t, mine.PostJSON(myDevices, map[string]any{"endpoint": "https://169.254.169.254/", "p256dh": "AA", "auth": "AA"}), http.StatusUnprocessableEntity, "account.device_unknown")
	for i := range 10 {
		p.add(ana.Token, "many"+strconv.Itoa(i))
	}
	refused(t, mine.PostJSON(myDevices, p.ask("one more")), http.StatusConflict, "account.devices_full")
}

func TestADeviceThatDoesNotWantNoticesIsForgotten(t *testing.T) {
	client := tests.New(t, nil)
	p := openPhones(t, client)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	device, mine := p.add(ana.Token, "phone"), client.WithToken(ana.Token)
	p.status = http.StatusInternalServerError
	refused(t, mine.PostJSON(device+"/test", nil), http.StatusBadGateway, "account.device_silent")
	contains(t, p.listed(ana.Token), `"failed":true`)
	p.status = http.StatusGone
	refused(t, mine.PostJSON(device+"/test", nil), http.StatusBadGateway, "account.device_silent")
	contains(t, p.listed(ana.Token), `"devices":[]`)
	client.AssertDatabaseCount("push_devices", 0)
}
