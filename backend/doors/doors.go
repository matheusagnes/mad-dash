// Package doors is what the links that open something without an account have in common: the secret in
// their address, their last day and their password.
package doors

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/hash"
	"go.laravel.com/rate"

	"app/api"
	"app/services"
	"app/tenant"
)

// unlockLasts is how long a browser does not ask for the password of a link again.
const unlockLasts = 12 * time.Hour

// Many people come through the same network, and one link may be guessed from many networks.
var (
	guesses     = rate.PerMinute(5)
	moreGuesses = rate.PerHour(30)
	allGuesses  = rate.PerHour(200)
)

var linkToken = regexp.MustCompile(`\A[0-9a-f]{64}\z`)

// NewToken is the secret in the address of a link.
func NewToken() string {
	secret := make([]byte, 32)
	_, _ = rand.Read(secret) // never fails

	return hex.EncodeToString(secret)
}

// LinkToken is one as it is kept, or nothing when it cannot be of a link.
func LinkToken(typed string) string {
	if typed = strings.ToLower(typed); !linkToken.MatchString(typed) {
		return ""
	}

	return typed
}

// Day is today, as the last day of a link is written.
func Day(ctx context.Context) (string, error) {
	today, err := tenant.Today(ctx)

	return today.Format(time.DateOnly), err
}

// Locked asks for the password of a link. The page that does it speaks as the organization.
func Locked(ctx context.Context) error {
	return api.Fail(http.StatusUnauthorized, api.LinkPasswordRequired, "This link has a password.", map[string]any{"locale": tenant.Organization(ctx).Locale()})
}

// Door is what a password closes: a link of a kind, which is kept in the table of that kind.
type Door struct {
	Kind     string
	ID       int64
	Password *string // hashed, or nil for none
}

func (d Door) Unlock(ctx context.Context, password, network string) (string, error) {
	if d.Password == nil {
		return "", nil
	}
	everybody := fmt.Sprintf("md-%s:%d", d.Kind, d.ID)
	// Before looking at the password, or many at once would pass together.
	if _, err := rate.Attempt(ctx, everybody+":"+network, guesses, moreGuesses); err != nil {
		return "", tooMany(err)
	}
	if _, err := rate.Check(ctx, everybody, allGuesses); err != nil {
		return "", tooMany(err)
	}
	if !hash.Check(password, *d.Password) {
		if err := rate.Hit(ctx, everybody, allGuesses); err != nil {
			return "", err
		}

		return "", api.Fail(http.StatusUnprocessableEntity, api.LinkPasswordWrong, "This is not the password of the link.")
	}
	until := date.Now(ctx).Add(unlockLasts).Unix()

	return strconv.FormatInt(until, 10) + "." + d.seal(ctx, until), rate.Clear(ctx, everybody+":"+network)
}

func tooMany(err error) error {
	refused, ok := errors.AsType[*rate.TooManyAttemptsError](err)
	if !ok {
		return err
	}

	return api.Fail(http.StatusTooManyRequests, api.AuthTooManyAttempts, "Too many attempts. Try again later.",
		map[string]int{"retryAfterSeconds": int(math.Ceil(refused.RetryAfter.Seconds()))})
}

func (d Door) seal(ctx context.Context, until int64) string {
	sum := hmac.New(sha256.New, []byte(services.From(ctx).Settings.Key))
	fmt.Fprintf(sum, "mad-dash %s %d %d %s", d.Kind, d.ID, until, *d.Password)

	return hex.EncodeToString(sum.Sum(nil))
}

// Opens tells whether a key that Unlock gave still opens it.
func (d Door) Opens(ctx context.Context, key string) bool {
	if d.Password == nil {
		return true
	}
	end, sum, _ := strings.Cut(key, ".")
	until, err := strconv.ParseInt(end, 10, 64)

	return err == nil && until > date.Now(ctx).Unix() && hmac.Equal([]byte(sum), []byte(d.seal(ctx, until)))
}
