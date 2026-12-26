package accounts

import (
	"slices"

	"go.laravel.com/web"

	"app/api"
	"app/factors"
	"app/models"
	"app/signins"
	"app/tokens"
)

// ShowAccount says what the person may do to their account in this session.
func ShowAccount(r *web.Request) *web.Response {
	user := r.User[models.User]()
	factor, err := factors.Of(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	var second struct {
		On                bool    `json:"on"`
		Since             *string `json:"since"`
		RecoveryCodesLeft int     `json:"recoveryCodesLeft"`
		// Mine is false when it is up to who vouched for the person.
		Mine bool `json:"mine"`
	}
	second.Mine = hasFactor(user)
	if factor != nil {
		second.On, second.Since = true, api.Time(factor.ConfirmedAt)
		if second.RecoveryCodesLeft, err = factors.Left(r, factor); err != nil {
			return web.Fail(err)
		}
	}

	return api.OK(struct {
		Method            models.Method `json:"method"`
		HasPassword       bool          `json:"hasPassword"`
		CanChangePassword bool          `json:"canChangePassword"`
		SecondFactor      any           `json:"secondFactor"`
	}{user.Method, user.HasPassword(), mayDecide(user), second})
}

func IndexSessions(r *web.Request) *web.Response {
	user := r.User[models.User]()
	open, err := tokens.Mine(r, user)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(signins.Sessions(open, user.SessionID))
}

func DestroySession(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return web.Fail(api.NotFound())
	}
	open, err := tokens.Mine(r, r.User[models.User]())
	if err != nil {
		return web.Fail(err)
	}
	at := slices.IndexFunc(open, func(session models.AccessToken) bool { return session.ID == id })
	if at < 0 {
		return web.Fail(api.NotFound())
	}
	if err := tokens.End(r, open[at:at+1]); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func DestroyOtherSessions(r *web.Request) *web.Response {
	user := r.User[models.User]()
	open, err := tokens.Mine(r, user)
	if err != nil {
		return web.Fail(err)
	}
	others := slices.DeleteFunc(open, func(session models.AccessToken) bool { return session.ID == user.SessionID })
	if err := tokens.End(r, others); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func IndexSignIns(r *web.Request) *web.Response {
	page, err := signins.Mine(r.User[models.User]()).Paginate(r, r.Page(20))
	if err != nil {
		return web.Fail(err)
	}

	return api.Page(page, signins.Shown(page.Items()))
}
