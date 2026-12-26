// Package tokens reads and issues the access tokens of people: "<id>|<secret>", with the
// sha256 of the secret in personal_access_tokens.
package tokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
)

// touchEvery is how often the last use of a session is written down.
const touchEvery = time.Minute

// User returns who sent the request, which may be a key, or nil for a session that does not exist, is over
// or belongs to someone who is gone.
func User(r *web.Request) (*models.User, error) {
	if secret := r.BearerToken(); strings.HasPrefix(secret, keyPrefix) {
		return byKey(r, secret)
	}
	token, err := find(r)
	if token == nil || err != nil {
		return nil, err
	}
	now := date.Now(r)
	if over(r, token, now) {
		return nil, nil
	}
	user, err := model.Find[models.User](r, token.UserID)
	if err != nil {
		return auth.Found(&user, err)
	}
	user.SessionID, user.Method = token.ID, token.Method
	if token.OnlyIn != nil {
		user.OnlyIn = *token.OnlyIn
	}
	if token.EndedIn != nil {
		user.EndedIn = token.EndedIn.V
	}
	if token.Can != nil {
		user.Inside = &models.Inside{Can: token.Can.V}
		if token.CustomerID != nil {
			user.Inside.Customer = *token.CustomerID
		}
	}
	if token.LastUsedAt != nil && now.Sub(*token.LastUsedAt) < touchEvery {
		return &user, nil
	}

	return &user, model.Update(r, token, db.Values{"last_used_at": now, "ip_address": r.IP(), "device": Device(r)})
}

// over tells whether a session ended by itself: at its hour, after too long without a
// request, or for being too old.
func over(ctx context.Context, token *models.AccessToken, now time.Time) bool {
	lasts := services.From(ctx).Settings.Sessions

	return token.ExpiresAt != nil && !token.ExpiresAt.After(now) ||
		!token.Used().Add(lasts.Idle).After(now) ||
		!token.CreatedAt.Add(lasts.Age).After(now)
}

// Session is what is known of one when it begins.
type Session struct {
	Method     models.Method
	IP, Device string
	OnlyIn     *int64     // the one organization it works in, or nil for all
	Until      *time.Time // when it ends by itself, if before the others do
	Provider   *models.ProviderSession
	Host       *int64 // the system that vouched for the person
	// Can is what it may do in the page of that system, or nil for a session of the studio.
	Can      []string
	Customer *int64
}

// Issue returns the token to hand over. It cannot be read again later.
func Issue(ctx context.Context, user *models.User, session Session) (string, error) {
	secret := rand.Text() + rand.Text()
	secret = secret[:40]
	secret += fmt.Sprintf("%08x", crc32.ChecksumIEEE([]byte(secret)))

	token := models.AccessToken{
		UserID: user.ID, Method: session.Method, Token: Digest(secret), OnlyIn: session.OnlyIn, ExpiresAt: session.Until,
		HostLoginID: session.Host, CustomerID: session.Customer,
	}
	if session.Can != nil {
		token.Can = &db.JSON[[]string]{V: session.Can}
	}
	if session.IP != "" {
		token.IPAddress = &session.IP
	}
	if session.Device != "" {
		token.Device = &session.Device
	}
	if session.Provider != nil {
		token.Provider = new(db.NewJSON(*session.Provider))
		token.ProviderDigest = new(ofProvider(session.Provider.Connection, session.Provider.NameID))
	}
	if err := model.Create(ctx, &token); err != nil {
		return "", err
	}

	return strconv.FormatInt(token.ID, 10) + "|" + secret, nil
}

// Revoke ends the session the request came with, and returns it, or nil for none.
func Revoke(r *web.Request) (*models.AccessToken, error) {
	token, err := find(r)
	if token == nil || err != nil {
		return nil, err
	}

	return token, model.Delete(r, token)
}

// RevokeProvider ends the sessions that began with the ones of a provider: all of a person, or
// the ones it names. One that the provider gave no name to could be any of them.
func RevokeProvider(ctx context.Context, connection, nameID string, sessions []string) error {
	open, err := model.Query[models.AccessToken]().WhereEq("provider_digest", ofProvider(connection, nameID)).Get(ctx)
	if err != nil {
		return err
	}
	for i := range open {
		if named := open[i].Provider.V.Session; len(sessions) > 0 && named != "" && !slices.Contains(sessions, named) {
			continue
		}
		if err := model.Delete(ctx, &open[i]); err != nil {
			return err
		}
	}

	return nil
}

func ofProvider(connection, nameID string) string { return Digest(connection + "\n" + nameID) }

// RevokeAll ends every session of a person.
func RevokeAll(ctx context.Context, user int64) error { return RevokeOthers(ctx, user, 0) }

// RevokeOthers ends every session of a person but one, and the notices that sessions which are
// over left.
func RevokeOthers(ctx context.Context, user, keep int64) error {
	if _, err := model.Query[models.PushDevice]().WhereEq("user_id", user).WhereNull("token_id").Delete(ctx); err != nil {
		return err
	}
	_, err := model.Query[models.AccessToken]().WhereEq("user_id", user).WhereNe("id", keep).Delete(ctx)

	return err
}

func find(r *web.Request) (*models.AccessToken, error) {
	id, secret, numbered := strings.Cut(r.BearerToken(), "|")
	query := model.Query[models.AccessToken]()
	if numbered {
		key, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return nil, nil
		}
		query = query.WhereEq("id", key)
	} else {
		if id == "" {
			return nil, nil
		}
		secret = id
		query = query.WhereEq("token", Digest(secret))
	}

	token, err := query.First(r)
	if err != nil {
		return auth.Found(&token, err)
	}
	if subtle.ConstantTimeCompare([]byte(token.Token), []byte(Digest(secret))) != 1 {
		return nil, nil
	}

	return &token, nil
}

// Digest is what is stored of a secret that is random enough not to be guessed.
func Digest(secret string) string {
	sum := sha256.Sum256([]byte(secret))

	return hex.EncodeToString(sum[:])
}
