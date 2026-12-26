package notify

import (
	"bytes"
	"cmp"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/lang"
)

// Device is a browser that somebody lets show notices, by what the browser gave. It is a secret:
// whoever has the address can write there.
type Device struct {
	Endpoint string `json:"endpoint"`
	Key      string `json:"p256dh"`
	Auth     string `json:"auth"`
}

// pushers are the services that the browsers use. The address comes from the browser of a person,
// and the server calls nothing else because of it.
var pushers = []string{
	"fcm.googleapis.com", ".push.services.mozilla.com", ".push.apple.com", ".notify.windows.com",
}

var ErrNotADevice = errors.New("this is not what a browser gives for notices")

// Validate refuses what no browser gives.
func (d Device) Validate() error {
	address, err := url.Parse(d.Endpoint)
	if err != nil || address.Scheme != "https" || address.User != nil || address.Port() != "" || len(d.Endpoint) > 2048 {
		return ErrNotADevice
	}
	known := false
	for _, host := range pushers {
		known = known || address.Host == host || host[0] == '.' && strings.HasSuffix(address.Host, host)
	}
	if !known {
		return ErrNotADevice
	}
	_, _, err = d.keys()

	return err
}

func (d Device) keys() (*ecdh.PublicKey, []byte, error) {
	point, err := base64.RawURLEncoding.DecodeString(d.Key)
	if err != nil {
		return nil, nil, ErrNotADevice
	}
	key, err := ecdh.P256().NewPublicKey(point)
	if err != nil {
		return nil, nil, ErrNotADevice
	}
	auth, err := base64.RawURLEncoding.DecodeString(d.Auth)
	if err != nil || len(auth) != 16 {
		return nil, nil, ErrNotADevice
	}

	return key, auth, nil
}

// Pusher is who the services know this installation by.
type Pusher struct {
	Key *ecdsa.PrivateKey
	// Site is the address of the studio, for whoever runs a service to know whom to look for.
	Site string
}

// PublicKey is what a browser asks for before it lets us write.
func (p Pusher) PublicKey() (string, error) {
	key, err := p.Key.PublicKey.Bytes()

	return base64.RawURLEncoding.EncodeToString(key), err
}

// authorization proves to one service that the message is ours (RFC 8292).
func (p Pusher) authorization(endpoint *url.URL, now time.Time) (string, error) {
	claims, err := json.Marshal(map[string]any{
		"aud": endpoint.Scheme + "://" + endpoint.Host, "exp": now.Add(12 * time.Hour).Unix(), "sub": p.Site,
	})
	if err != nil {
		return "", err
	}
	text := base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + base64.RawURLEncoding.EncodeToString(claims)
	sum := sha256.Sum256([]byte(text))
	r, s, err := ecdsa.Sign(rand.Reader, p.Key, sum[:])
	if err != nil {
		return "", err
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	key, err := p.PublicKey()

	return "vapid t=" + text + "." + base64.RawURLEncoding.EncodeToString(signature) + ", k=" + key, err
}

// seal encrypts for the device alone (RFC 8291): the service that carries it cannot read it. The
// key and the salt are used once.
func (d Device) seal(plain []byte, once *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	theirs, auth, err := d.keys()
	if err != nil {
		return nil, err
	}
	shared, err := once.ECDH(theirs)
	if err != nil {
		return nil, err
	}
	ours := once.PublicKey().Bytes()
	secret, err := hkdf.Key(sha256.New, shared, auth, "WebPush: info\x00"+string(theirs.Bytes())+string(ours), 32)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	const record = 4096 // the most that every service takes
	body := binary.BigEndian.AppendUint32(bytes.Clone(salt), record)
	body = append(append(body, byte(len(ours))), ours...)

	// The 2 says that there is no other record.
	return gcm.Seal(body, nonce, append(bytes.Clone(plain), 2), nil), nil
}

// Notice is what a device shows.
type Notice struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	// Path is of the page of the studio that it opens.
	Path string `json:"path"`
}

// NoticeOf writes a message in the few words that fit in a phone.
func NoticeOf(ctx context.Context, m Message) Notice {
	if m.Kind == Check { // which a person asks for, of no organization
		return Notice{Title: m.Brand.Title(), Body: lang.Get(ctx, "The notices of this device work."), Path: m.URL}
	}
	w := write(ctx)
	notice := Notice{Title: line(m.Title)}
	switch m.Kind {
	case Alert:
		notice.Body = w.condition(*m.Condition)
	case Insights:
		notice.Body = w.summary(m.Report)
	case Digest:
		var numbers []string
		for _, metric := range w.metrics(m) {
			if len(numbers) < 3 {
				numbers = append(numbers, line(metric.Label)+": "+metric.Display)
			}
		}
		notice.Body = cmp.Or(strings.Join(numbers, " · "), w.text("dashboard digest"))
	case Stopped, LinkClosed:
		notice.Body = w.subject(m)
	}
	notice.Title, notice.Body = clip(notice.Title, 120), clip(notice.Body, 300)
	if address, err := url.Parse(m.URL); err == nil {
		notice.Path = address.RequestURI()
	}

	return notice
}

func clip(text string, most int) string {
	if runes := []rune(text); len(runes) > most {
		return string(runes[:most-1]) + "…"
	}

	return text
}

// Push shows a notice in a device, trying once. Gone is for one that does not want any more. The
// error can be shown and stored.
func (s *Sender) Push(ctx context.Context, from Pusher, to Device, notice Notice, isUrgent bool) (gone bool, err error) {
	if err := to.Validate(); err != nil {
		return true, err
	}
	plain, err := json.Marshal(notice)
	if err != nil {
		return false, err
	}
	once, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return false, err
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	body, err := to.seal(plain, once, salt)
	if err != nil {
		return false, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, to.Endpoint, bytes.NewReader(body))
	if err != nil {
		return true, ErrNotADevice
	}
	proof, err := from.authorization(request.URL, time.Now())
	if err != nil {
		return false, err
	}
	urgency := "normal"
	if isUrgent {
		urgency = "high"
	}
	for name, value := range map[string]string{
		"Authorization": proof, "Content-Encoding": "aes128gcm", "Content-Type": "application/octet-stream",
		// For a phone that is off: what is older than a day tells nothing.
		"TTL": "86400", "Urgency": urgency,
	} {
		request.Header.Set(name, value)
	}
	response, err := s.client.Do(request)
	if err != nil {
		return false, errors.New(explain(err))
	}
	response.Body.Close()
	switch {
	case response.StatusCode >= 200 && response.StatusCode < 300:
		return false, nil
	case response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone:
		return true, errors.New("the device does not want notices any more")
	}

	return false, errors.New("HTTP " + strconv.Itoa(response.StatusCode))
}
