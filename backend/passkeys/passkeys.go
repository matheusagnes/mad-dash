// Package passkeys lets people sign in with what unlocks their phone or computer. The device
// keeps a key that never leaves it, and here is only what checks its signature.
package passkeys

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"net"
	"net/url"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"go.laravel.com/cache"
	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
)

const (
	// lasts is how long the browser may wait for the person.
	lasts = 5 * time.Minute
	// Most is how many a person may have.
	Most = 20
)

var (
	// ErrRefused is for whatever does not prove who somebody is.
	ErrRefused = errors.New("the passkey was refused")
	// ErrMost means that the person has too many.
	ErrMost = errors.New("this person has too many passkeys")
	// ErrNoName means that the studio is at an address without a name, which browsers refuse.
	ErrNoName = errors.New("passkeys need the studio to have a name, not an IP address")
)

// person is a user as the library sees them.
type person struct {
	*models.User
	credentials []webauthn.Credential
}

func (p person) WebAuthnID() []byte                         { return []byte(p.ULID) }
func (p person) WebAuthnName() string                       { return p.Email }
func (p person) WebAuthnDisplayName() string                { return p.Name }
func (p person) WebAuthnCredentials() []webauthn.Credential { return p.credentials }

func site(ctx context.Context) (*webauthn.WebAuthn, error) {
	studio, err := url.Parse(services.From(ctx).Settings.StudioURL)
	if err != nil {
		return nil, err
	}
	if studio.Hostname() == "" || net.ParseIP(studio.Hostname()) != nil {
		return nil, ErrNoName
	}

	return webauthn.New(&webauthn.Config{
		RPID: studio.Hostname(), RPDisplayName: "mad-dash", RPOrigins: []string{studio.Scheme + "://" + studio.Host},
		// The device asks for the fingerprint, the face or its code, so that having it is not
		// enough. That is what lets a passkey stand for both steps.
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationRequired,
		},
	})
}

// Offered tells whether the sign-in page has anybody to show the button to.
func Offered(ctx context.Context) (bool, error) {
	if _, err := site(ctx); err != nil {
		return false, nil
	}

	return model.Query[models.Passkey]().Exists(ctx)
}

// question is what was asked of a device. It goes to the browser sealed, and comes back.
type question struct {
	Session webauthn.SessionData `json:"passkey"`
	Until   time.Time            `json:"until"`
}

func seal(ctx context.Context, session *webauthn.SessionData) (string, error) {
	content, err := json.Marshal(question{*session, date.Now(ctx).Add(lasts)})
	if err != nil {
		return "", err
	}

	return crypt.EncryptString(ctx, string(content))
}

// open takes a question back, only once.
func open(ctx context.Context, sealed string) (webauthn.SessionData, error) {
	content, err := crypt.DecryptString(ctx, sealed)
	if err != nil {
		return webauthn.SessionData{}, ErrRefused
	}
	var asked question
	if json.Unmarshal([]byte(content), &asked) != nil || asked.Session.Challenge == "" || !date.Now(ctx).Before(asked.Until) {
		return webauthn.SessionData{}, ErrRefused
	}
	first, err := cache.Add(ctx, "passkey:"+asked.Session.Challenge, true, lasts)
	if err == nil && !first {
		err = ErrRefused
	}

	return asked.Session, err
}

// Of are the ones of a person, the oldest first.
func Of(ctx context.Context, user int64) ([]models.Passkey, error) {
	return model.Query[models.Passkey]().WhereEq("user_id", user).OrderBy("id").Get(ctx)
}

func with(user *models.User, keys []models.Passkey) (person, error) {
	known := person{User: user}
	for _, key := range keys {
		var credential webauthn.Credential
		if err := json.Unmarshal([]byte(key.Credential), &credential); err != nil {
			return known, err
		}
		known.credentials = append(known.credentials, credential)
	}

	return known, nil
}

// Begin asks a device of the person for a new key.
func Begin(ctx context.Context, user *models.User) (options *protocol.CredentialCreation, sealed string, err error) {
	site, err := site(ctx)
	if err != nil {
		return nil, "", err
	}
	keys, err := Of(ctx, user.ID)
	if err != nil {
		return nil, "", err
	}
	if len(keys) >= Most {
		return nil, "", ErrMost
	}
	known, err := with(user, keys)
	if err != nil {
		return nil, "", err
	}
	options, session, err := site.BeginRegistration(known,
		webauthn.WithExclusions(webauthn.Credentials(known.credentials).CredentialDescriptors()))
	if err != nil {
		return nil, "", err
	}
	sealed, err = seal(ctx, session)

	return options, sealed, err
}

// Add keeps the key that the device made.
func Add(ctx context.Context, user *models.User, name, sealed, answer string) (*models.Passkey, error) {
	site, err := site(ctx)
	if err != nil {
		return nil, err
	}
	session, err := open(ctx, sealed)
	if err != nil {
		return nil, err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBody(bytes.NewReader([]byte(answer)))
	if err != nil {
		return nil, ErrRefused
	}
	credential, err := site.CreateCredential(person{User: user}, session, parsed)
	if err != nil {
		return nil, ErrRefused
	}
	content, err := json.Marshal(credential)
	if err != nil {
		return nil, err
	}
	key := models.Passkey{UserID: user.ID, Name: name, CredentialID: digest(credential.ID), Credential: string(content)}
	err = model.Create(ctx, &key)
	if db.IsUniqueViolation(err) {
		err = ErrRefused
	}

	return &key, err
}

// Ask asks any device for a key of here. Nobody says who they are: the key does.
func Ask(ctx context.Context) (options *protocol.CredentialAssertion, sealed string, err error) {
	site, err := site(ctx)
	if err != nil {
		return nil, "", err
	}
	options, session, err := site.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, "", err
	}
	sealed, err = seal(ctx, session)

	return options, sealed, err
}

// Check finds who signed the answer.
func Check(ctx context.Context, sealed, answer string) (*models.User, error) {
	site, err := site(ctx)
	if err != nil {
		return nil, err
	}
	session, err := open(ctx, sealed)
	if err != nil {
		return nil, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBody(bytes.NewReader([]byte(answer)))
	if err != nil {
		return nil, ErrRefused
	}
	key, err := model.Query[models.Passkey]().WhereEq("credential_id", digest(parsed.RawID)).With("user").First(ctx)
	if db.IsNotFound(err) {
		return nil, ErrRefused
	}
	if err != nil {
		return nil, err
	}
	known, err := with(key.User, []models.Passkey{key})
	if err != nil {
		return nil, err
	}
	_, credential, err := site.ValidatePasskeyLogin(func(_, handle []byte) (webauthn.User, error) {
		return known, nil // the library compares the handle with the one of the owner
	}, session, parsed)
	// The warning means that a copy of the key was used somewhere else.
	if err != nil || credential.Authenticator.CloneWarning {
		return nil, ErrRefused
	}
	content, err := json.Marshal(credential)
	if err != nil {
		return nil, err
	}

	return key.User, model.Update(ctx, &key, db.Values{"credential": string(content), "last_used_at": date.Now(ctx)})
}

// Forget removes every one of a person: they are of who had the account before.
func Forget(ctx context.Context, user int64) error {
	_, err := model.Query[models.Passkey]().WhereEq("user_id", user).Delete(ctx)

	return err
}

// digest is short enough for an index, which the ids of some devices are not.
func digest(id []byte) string {
	sum := sha256.Sum256(id)

	return hex.EncodeToString(sum[:])
}
