package accounts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"net/http"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/engine/ordered"
	"app/factors"
	"app/input"
	"app/mails"
	"app/models"
	"app/services"
	"app/signins"
	"app/tokens"
)

// answerWithin is how long after the password the code may come.
const answerWithin = 10 * time.Minute

// halfway says that somebody knew the password of a person. It holds the hash, so another
// password ends it.
type halfway struct {
	Person   int64         `json:"halfway"`
	Password string        `json:"password"`
	Method   models.Method `json:"method"`
	Until    time.Time     `json:"until"`
}

func fingerprint(user *models.User) string {
	sum := sha256.Sum256([]byte(user.Password))

	return hex.EncodeToString(sum[:])
}

// Challenge is what whoever has a second factor gets in place of a session, to bring back
// with a code. It is empty for who has none.
func Challenge(r *web.Request, user *models.User, method models.Method) (string, error) {
	factor, err := factors.Of(r, user.ID)
	if factor == nil || err != nil {
		return "", err
	}
	content, err := json.Marshal(halfway{user.ID, fingerprint(user), method, date.Now(r).Add(answerWithin)})
	if err != nil {
		return "", err
	}

	return crypt.EncryptString(r, string(content))
}

// LoginCode is the second step of Login.
func LoginCode(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("challenge", "required|string|max:2048"), input.F("code", "required|string|max:40"))
	if err != nil {
		return web.Fail(err)
	}
	user, factor, method, err := answering(r, data.String("challenge"))
	if err != nil {
		return web.Fail(err)
	}
	guard := signins.NewGuard(r, user.Email).Codes(*factor.ConfirmedAt)
	if err := guard.Attempt(); err != nil {
		if err := signins.Record(r, &user.ID, method, models.TooMany, nil); err != nil {
			return web.Fail(err)
		}

		return web.Fail(err)
	}
	ok, err := factors.Check(r, factor, data.String("code"))
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		if err := signins.Record(r, &user.ID, method, models.WrongCode, nil); err != nil {
			return web.Fail(err)
		}

		return web.Fail(wrongCode())
	}

	return enter(r, guard, user, method)
}

func answering(r *web.Request, challenge string) (*models.User, *models.SecondFactor, models.Method, error) {
	late := api.Fail(http.StatusUnauthorized, api.AuthUnauthenticated, "Sign in again.")
	content, err := crypt.DecryptString(r, challenge)
	if err != nil {
		return nil, nil, "", late
	}
	var half halfway
	if json.Unmarshal([]byte(content), &half) != nil || half.Person == 0 || !date.Now(r).Before(half.Until) {
		return nil, nil, "", late
	}
	user, err := model.Find[models.User](r, half.Person)
	if db.IsNotFound(err) {
		return nil, nil, "", late
	}
	if err != nil {
		return nil, nil, "", err
	}
	if user.DeactivatedAt != nil || fingerprint(&user) != half.Password {
		return nil, nil, "", late
	}
	factor, err := factors.Of(r, user.ID)
	if err == nil && factor == nil {
		err = late
	}

	return &user, factor, half.Method, err
}

func wrongCode() error {
	wrong := &ordered.Map{}
	wrong.Set("code", []any{"second_factor"})

	return api.Invalid(wrong)
}

// OwnFactor refuses a session where the second factor is up to somebody else.
func OwnFactor(user *models.User) error {
	if !hasFactor(user) {
		return api.Fail(http.StatusForbidden, api.AuthForbidden, "This session cannot change the second factor.")
	}

	return nil
}

// mayDecide is about what opens the account in every organization. A provider that answers
// for one of them does not decide who enters the others.
func mayDecide(user *models.User) bool { return user.HasPassword() && user.OnlyIn == 0 }

// hasFactor is also for who has no password here, and signs in in a way that asks nothing
// else of them.
func hasFactor(user *models.User) bool {
	return mayDecide(user) || user.OnlyIn == 0 && (user.Method.Checked() || user.Method == models.ByPasskey)
}

// again asks a person who is in to prove it: with the password, or by having just signed in
// when there is none.
func again(r *web.Request, user *models.User, password string) error {
	if user.HasPassword() {
		return confirm(r, user, "currentPassword", password)
	}
	session, err := model.Find[models.AccessToken](r, user.SessionID)
	if err != nil {
		return err
	}
	if date.Now(r).Sub(session.CreatedAt) > answerWithin {
		return api.Fail(http.StatusForbidden, api.AuthSignInAgain, "Sign out and in again to do this.")
	}

	return nil
}

func passwordOf(user *models.User) input.Field {
	if user.HasPassword() {
		return input.F("currentPassword", "required|string")
	}

	return input.F("currentPassword", "sometimes|nullable|string")
}

// BeginFactor asks for the password: whoever finds a session open could keep the person out.
func BeginFactor(r *web.Request) *web.Response {
	user := r.User[models.User]()
	if err := OwnFactor(user); err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, passwordOf(user))
	if err != nil {
		return web.Fail(err)
	}
	if err := again(r, user, data.String("currentPassword")); err != nil {
		return web.Fail(err)
	}
	secret, uri, err := factors.Begin(r, user)
	if errors.Is(err, factors.ErrOn) {
		err = api.Fail(http.StatusConflict, api.AuthForbidden, "The second factor is already on.")
	}
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(map[string]string{"secret": secret, "uri": uri})
}

// ConfirmFactor ends the other sessions, which entered without a code.
func ConfirmFactor(r *web.Request) *web.Response {
	user := r.User[models.User]()
	if err := OwnFactor(user); err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("code", "required|string|max:40"))
	if err != nil {
		return web.Fail(err)
	}
	codes, err := db.TransactionValue(r, func(ctx context.Context) ([]string, error) {
		codes, err := factors.Confirm(ctx, user.ID, data.String("code"))
		if codes == nil || err != nil {
			return nil, err
		}

		return codes, tokens.RevokeOthers(ctx, user.ID, user.SessionID)
	})
	if err != nil {
		return web.Fail(err)
	}
	if codes == nil {
		return web.Fail(wrongCode())
	}
	if err := factorChanged(r, user, models.FactorOn); err != nil {
		return web.Fail(err)
	}

	return api.OK(map[string][]string{"recoveryCodes": codes})
}

func RemoveFactor(r *web.Request) *web.Response {
	user := r.User[models.User]()
	if _, err := prove(r, user); err != nil {
		return web.Fail(err)
	}
	if _, err := factors.Remove(r, user.ID); err != nil {
		return web.Fail(err)
	}
	if err := factorChanged(r, user, models.FactorOff); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func RenewRecoveryCodes(r *web.Request) *web.Response {
	factor, err := prove(r, r.User[models.User]())
	if err != nil {
		return web.Fail(err)
	}
	codes, err := factors.Renew(r, factor)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(map[string][]string{"recoveryCodes": codes})
}

// prove asks a person who is in for both steps again.
func prove(r *web.Request, user *models.User) (*models.SecondFactor, error) {
	if err := OwnFactor(user); err != nil {
		return nil, err
	}
	data, err := input.Read(r)
	if err != nil {
		return nil, err
	}
	data, err = data.Validate(r, passwordOf(user), input.F("code", "required|string|max:40"))
	if err != nil {
		return nil, err
	}
	factor, err := factors.Of(r, user.ID)
	if err != nil {
		return nil, err
	}
	if factor == nil {
		return nil, api.NotFound()
	}
	if err := again(r, user, data.String("currentPassword")); err != nil {
		return nil, err
	}
	guard := signins.NewGuard(r, user.Email).Codes(*factor.ConfirmedAt)
	if err := guard.Attempt(); err != nil {
		return nil, err
	}
	ok, err := factors.Check(r, factor, data.String("code"))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, wrongCode()
	}

	return factor, guard.Forget()
}

func factorChanged(r *web.Request, user *models.User, what models.Outcome) error {
	if err := signins.Record(r, &user.ID, user.Method, what, nil); err != nil {
		return err
	}
	if settings := services.From(r).Settings; settings.SendsEmail {
		from, err := appearance.DoorstepMail(r)
		if err != nil {
			return err
		}

		return mails.SecondFactor(r, from, user, what, settings.StudioURL)
	}

	return nil
}
