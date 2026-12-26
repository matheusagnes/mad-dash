package signins

import (
	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/appearance"
	"app/mails"
	"app/models"
	"app/services"
	"app/tokens"
)

// Unusual tells whether a person signs in where they never did: in another browser, and
// not one with the same name in the same address. The first sign-in of all is not unusual.
func Unusual(r *web.Request, guard Guard, user *models.User) (bool, error) {
	if guard.Known || !services.From(r).Settings.SendsEmail {
		return false, nil
	}
	before := func() *model.Builder[models.SignIn] {
		return model.Query[models.SignIn]().WhereEq("user_id", user.ID).WhereEq("outcome", models.SignedIn)
	}
	some, err := before().Exists(r)
	if err != nil || !some {
		return false, err
	}
	same, err := before().WhereEq("ip_address", r.IP()).WhereEq("device", tokens.Device(r)).Exists(r)

	return !same, err
}

// Tell sends the person an email about a sign-in, so that they notice one that is not theirs.
func Tell(r *web.Request, user *models.User) error {
	from, err := appearance.DoorstepMail(r)
	if err != nil {
		return err
	}

	return mails.NewSignIn(r, from, user, tokens.Device(r), r.IP(), date.Now(r), services.From(r).Settings.StudioURL)
}
