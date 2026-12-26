package assistant

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"io"
	"net/http"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/input"
	"app/models"
	"app/slack"
	"app/tenant"
)

type slackApp struct {
	Team       *string `json:"team"` // null without an app
	InChannels bool    `json:"inChannels"`
	// Manifest is what to paste in Slack to make the app.
	Manifest string `json:"manifest"`
}

func ShowSlack(r *web.Request) *web.Response {
	app, err := slack.Mine(r)
	if err != nil {
		return web.Fail(err)
	}

	return shownSlack(r, app)
}

func shownSlack(r *web.Request, app *models.SlackApp) *web.Response {
	organization := tenant.Organization(r)
	manifest, err := slack.Manifest(r, cmp.Or(organization.Assistant().Name, organization.Brand().Name, organization.Name))
	if err != nil {
		return web.Fail(err)
	}
	shown := slackApp{Manifest: manifest}
	if app != nil {
		shown.Team, shown.InChannels = &app.TeamName, app.InChannels
	}

	return api.OK(shown)
}

// UpdateSlack connects the app of the organization, or changes where the one that it has answers.
func UpdateSlack(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("token", "required_with:signingSecret|nullable|string|max:300"),
		input.F("signingSecret", "required_with:token|nullable|string|max:200"),
		input.F("inChannels", "required|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	app, err := slack.Mine(r)
	if err != nil {
		return web.Fail(err)
	}
	token, inChannels := data.String("token"), data.Bool("inChannels")
	if app == nil && token == "" {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The token of the app is missing.", map[string][]string{"token": {"required"}}))
	}
	action := models.KeyChanged
	if app == nil {
		action = models.KeyCreated
	}
	err = audit.Change(r, action, audit.Subject{Kind: audit.Key, Name: "Slack"}, audit.Details{"type": "slack", "enabled": inChannels}, func(ctx context.Context) (err error) {
		if token != "" {
			app, err = slack.Connect(ctx, token, data.String("signingSecret"), inChannels)

			return err
		}
		app.InChannels = inChannels

		return model.Save(ctx, app)
	})
	if err != nil {
		return web.Fail(err)
	}

	return shownSlack(r, app)
}

func DestroySlack(r *web.Request) *web.Response {
	app, err := slack.Mine(r)
	if err == nil && app != nil {
		err = audit.Change(r, models.KeyRevoked, audit.Subject{Kind: audit.Key, Name: "Slack"}, audit.Details{"type": "slack"}, func(ctx context.Context) error {
			return model.Delete(ctx, app)
		})
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// ShowSlackPerson tells a member whether Slack knows who they are.
func ShowSlackPerson(r *web.Request) *web.Response {
	shown := struct {
		Team   *string `json:"team"` // null when the organization has no app
		Linked bool    `json:"linked"`
	}{}
	app, err := slack.Mine(r)
	if err == nil && app != nil {
		shown.Team = &app.TeamName
		var me *models.SlackPerson
		me, err = slack.Me(r)
		shown.Linked = me != nil
	}
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func StoreSlackCode(r *web.Request) *web.Response {
	app, err := slack.Mine(r)
	if err != nil {
		return web.Fail(err)
	}
	if app == nil {
		return web.Fail(api.Fail(http.StatusNotFound, api.ResourceNotFound, "The organization has no app in Slack."))
	}
	code, err := slack.Code(r, app)
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(struct {
		Code    string `json:"code"`
		Minutes int    `json:"minutes"`
	}{code, int(slack.CodeLasts.Minutes())})
}

func DestroySlackPerson(r *web.Request) *web.Response {
	if err := slack.Leave(r); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

const maxSlackBody = 1 << 20

// SlackEvents takes what Slack tells of a workspace.
func SlackEvents(r *web.Request) *web.Response {
	var body []byte
	if r.Body != nil {
		var err error
		if body, err = io.ReadAll(io.LimitReader(r.Body, maxSlackBody)); err != nil {
			return web.Fail(err)
		}
	}
	unknown := web.Fail(api.Fail(http.StatusUnauthorized, api.AuthUnauthenticated, "This is not signed by the app of the organization."))
	var sent slack.Envelope
	if json.Unmarshal(body, &sent) != nil {
		return unknown
	}
	// Slack asks this when the app is made, before anybody here could know its secret. It only
	// gets back what it sent.
	if sent.Type == "url_verification" && len(sent.Challenge) <= 200 {
		return web.JSON(map[string]string{"challenge": sent.Challenge})
	}
	app, err := slack.Of(r, r.PathValue("organization"))
	if err != nil {
		return web.Fail(err)
	}
	if app == nil || !slack.Signed(r, app, r.Header, body) {
		return unknown
	}
	if err := slack.Take(r, app, &sent); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": true})
}
