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
	Person   int64     `json:"halfway"`
	Password string    `json:"password"`
	Until    time.Time `json:"until"`
}

func fingerprint(user *models.User) string {
	sum := sha256.Sum256([]byte(user.Password))

	return hex.EncodeToString(sum[:])
}

// askCode answers the right password of whoever has a second factor. There is no session yet.
func askCode(r *web.Request, user *models.User) *web.Response {
	content, err := json.Marshal(halfway{user.ID, fingerprint(user), date.Now(r).Add(answerWithin)})
	if err != nil {
		return web.Fail(err)
	}
	challenge, err := crypt.EncryptString(r, string(content))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(map[string]string{"challenge": challenge})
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
	user, factor, err := answering(r, data.String("challenge"))
	if err != nil {
		return web.Fail(err)
	}
	guard := signins.NewGuard(r, user.Email).Codes(*factor.ConfirmedAt)
	if err := guard.Attempt(); err != nil {
		if err := signins.Record(r, &user.ID, models.ByPassword, models.TooMany, nil); err != nil {
			return web.Fail(err)
		}

		return web.Fail(err)
	}
	ok, err := factors.Check(r, factor, data.String("code"))
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		if err := signins.Record(r, &user.ID, models.ByPassword, models.WrongCode, nil); err != nil {
			return web.Fail(err)
		}

		return web.Fail(wrongCode())
	}

	return enter(r, guard, user)
}

func answering(r *web.Request, challenge string) (*models.User, *models.SecondFactor, error) {
	late := api.Fail(http.StatusUnauthorized, api.AuthUnauthenticated, "Sign in again.")
	content, err := crypt.DecryptString(r, challenge)
	if err != nil {
		return nil, nil, late
	}
	var half halfway
	if json.Unmarshal([]byte(content), &half) != nil || half.Person == 0 || !date.Now(r).Before(half.Until) {
		return nil, nil, late
	}
	user, err := model.Find[models.User](r, half.Person)
	if db.IsNotFound(err) {
		return nil, nil, late
	}
	if err != nil {
		return nil, nil, err
	}
	if user.DeactivatedAt != nil || fingerprint(&user) != half.Password {
		return nil, nil, late
	}
	factor, err := factors.Of(r, user.ID)
	if err == nil && factor == nil {
		err = late
	}

	return &user, factor, err
}

func wrongCode() error {
	wrong := &ordered.Map{}
	wrong.Set("code", []any{"second_factor"})

	return api.Invalid(wrong)
}

// ownFactor refuses a session where the second factor is up to somebody else.
func ownFactor(user *models.User) error {
	if !mayDecide(user) {
		return api.Fail(http.StatusForbidden, api.AuthForbidden, "This session cannot change the second factor.")
	}

	return nil
}

// mayDecide is about what opens the account in every organization. A provider that answers
// for one of them does not decide who enters the others.
func mayDecide(user *models.User) bool { return user.HasPassword() && user.OnlyIn == 0 }

// BeginFactor asks for the password: whoever finds a session open could keep the person out.
func BeginFactor(r *web.Request) *web.Response {
	user := r.User[models.User]()
	if err := ownFactor(user); err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("currentPassword", "required|string"))
	if err != nil {
		return web.Fail(err)
	}
	if err := confirm(r, user, "currentPassword", data.String("currentPassword")); err != nil {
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
	if err := ownFactor(user); err != nil {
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
	if err := ownFactor(user); err != nil {
		return nil, err
	}
	data, err := input.Read(r)
	if err != nil {
		return nil, err
	}
	data, err = data.Validate(r, input.F("currentPassword", "required|string"), input.F("code", "required|string|max:40"))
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
	if err := confirm(r, user, "currentPassword", data.String("currentPassword")); err != nil {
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
		return mails.SecondFactor(r, user, what, settings.StudioURL)
	}

	return nil
}
