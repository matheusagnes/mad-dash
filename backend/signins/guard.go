package signins

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"app/api"
	"app/services"
)

// Guard counts the attempts at the password of one address. They are counted for each
// place they come from, never for the address alone: that would let anybody lock somebody
// else out. A browser where the person signed in before is a place of its own, so not even
// who shares their network does.
type Guard struct {
	r     *web.Request
	login string
	key   string
	place string
	since time.Time
	// Known is true in a browser where the person signed in before.
	Known bool
}

// The first ones come quickly, and then each one takes longer.
var (
	first = rate.Per(5, 5*time.Minute)
	then  = []rate.Limit{rate.PerHour(10), rate.PerDay(30)}
)

const (
	deviceCookie = "md_device"
	deviceLasts  = 180 * 24 * time.Hour
)

type device struct {
	Login string    `json:"login"`
	Name  string    `json:"name"`
	Until time.Time `json:"until"`
}

func NewGuard(r *web.Request, email string) Guard {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	guard := Guard{r: r, login: hex.EncodeToString(sum[:])}
	place := "network:" + r.IPNetwork()
	if content, err := crypt.DecryptString(r, r.CookieValue(deviceCookie)); err == nil {
		var known device
		if json.Unmarshal([]byte(content), &known) == nil && known.Login == guard.login && date.Now(r).Before(known.Until) {
			guard.Known, place = true, "device:"+known.Name
			guard.since = known.Until.Add(-deviceLasts)
		}
	}
	guard.place = place
	guard.key = "md-password:" + guard.login + ":" + place

	return guard
}

// Codes counts the attempts at the second factor, which only come after the right password.
// Six digits would not last if each network had a count of its own, so every browser that did
// not pass one since it was turned on shares the same.
func (g Guard) Codes(on time.Time) Guard {
	// The database keeps whole seconds.
	g.Known = g.Known && g.since.After(on.Add(time.Second))
	if !g.Known {
		g.place = "elsewhere"
	}
	g.key = "md-code:" + g.login + ":" + g.place

	return g
}

// Attempt has to come before looking at the password, or many at once would pass together.
func (g Guard) Attempt() error {
	_, err := rate.Attempt(g.r, g.key, first, then...)
	if refused, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
		return api.Fail(http.StatusTooManyRequests, api.AuthTooManyAttempts, "Too many attempts. Try again later.",
			map[string]int{"retryAfterSeconds": int(math.Ceil(refused.RetryAfter.Seconds()))})
	}

	return err
}

// Forget starts the count over, once the person proved who they are.
func (g Guard) Forget() error { return rate.Clear(g.r, g.key) }

// Remember marks this browser as one of the person.
func (g Guard) Remember() (*http.Cookie, error) {
	content, err := json.Marshal(device{g.login, rand.Text(), date.Now(g.r).Add(deviceLasts)})
	if err != nil {
		return nil, err
	}
	sealed, err := crypt.EncryptString(g.r, string(content))
	if err != nil {
		return nil, err
	}

	return &http.Cookie{
		Name: deviceCookie, Value: sealed, MaxAge: int(deviceLasts.Seconds()), Path: "/api/v1/", HttpOnly: true,
		Secure: strings.HasPrefix(services.From(g.r).Settings.URL, "https:"), SameSite: http.SameSiteStrictMode,
	}, nil
}
