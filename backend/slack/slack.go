// Package slack lets people ask the assistant from Slack. Each one asks as themselves: they say who
// they are with a code of the studio, and the assistant sees only what they see. It only reads.
package slack

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/models"
	"app/services"
	"app/tenant"
)

// Path is where Slack tells of what happens in the workspace of an organization.
func Path(organization *models.Organization) string {
	return "/api/public/v1/slack/" + organization.ULID
}

// Manifest is what makes the app in Slack, with only what this needs.
func Manifest(ctx context.Context, name string) (string, error) {
	type object = map[string]any
	address := services.From(ctx).Settings.URL + Path(tenant.Organization(ctx))
	runes := []rune(name)
	name = string(runes[:min(len(runes), 35)]) // the most that Slack takes
	written, err := json.Marshal(object{
		"display_information": object{"name": name},
		"features": object{
			"app_home": object{"home_tab_enabled": false, "messages_tab_enabled": true, "messages_tab_read_only_enabled": false},
			"bot_user": object{"display_name": name, "always_online": true},
		},
		"oauth_config": object{"scopes": object{"bot": []string{"app_mentions:read", "chat:write", "im:history"}}},
		"settings": object{
			"event_subscriptions": object{"request_url": address, "bot_events": []string{"app_mention", "message.im"}},
			"org_deploy_enabled":  false, "socket_mode_enabled": false, "token_rotation_enabled": false,
		},
	}, json.Deterministic(true))

	return string(written), err
}

type secrets struct {
	Token   string `json:"token"`
	Signing string `json:"signing"`
}

// Mine is the app of the organization, or nil.
func Mine(ctx context.Context) (*models.SlackApp, error) {
	return one(tenant.Query[models.SlackApp](ctx).First(ctx))
}

// Of is the app of the organization with this public ID, or nil.
func Of(ctx context.Context, organization string) (*models.SlackApp, error) {
	return one(tenant.Unscoped[models.SlackApp]("Slack signs what it sends to the app of an organization").
		WhereIn("organization_id", db.Table("organizations").WhereEq("ulid", organization).WhereNull("deleted_at").Select("id")).First(ctx))
}

func one[T any](found T, err error) (*T, error) {
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &found, err
}

// Connect keeps the app that has this token, after asking Slack whose it is. People who had said
// who they are in another workspace have to do it again.
func Connect(ctx context.Context, token, signing string, inChannels bool) (*models.SlackApp, error) {
	var about struct {
		Team   string `json:"team"`
		TeamID string `json:"team_id"`
		UserID string `json:"user_id"`
		BotID  string `json:"bot_id"`
	}
	if err := call(ctx, token, "auth.test", map[string]any{}, &about); err != nil {
		return nil, refused(err)
	}
	if about.BotID == "" {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.SlackRefused, "This is not the token of a bot.", map[string]string{"reason": "not_a_bot"})
	}
	written, err := json.Marshal(secrets{token, signing})
	if err != nil {
		return nil, err
	}
	sealed, err := crypt.EncryptString(ctx, string(written))
	if err != nil {
		return nil, err
	}
	app, err := Mine(ctx)
	if err != nil {
		return nil, err
	}
	if app != nil && app.TeamID != about.TeamID {
		if err := model.Delete(ctx, app); err != nil {
			return nil, err
		}
		app = nil
	}
	if app == nil {
		app = &models.SlackApp{}
	}
	app.TeamID, app.TeamName, app.BotID, app.Secrets, app.InChannels = about.TeamID, about.Team, about.UserID, sealed, inChannels
	if app.ID == 0 {
		return app, tenant.Create(ctx, app)
	}

	return app, model.Save(ctx, app)
}

func refused(err error) error {
	reason := "unavailable"
	if said, ok := errors.AsType[*Error](err); ok {
		reason = said.Code
	}

	return api.Fail(http.StatusUnprocessableEntity, api.SlackRefused, "Slack did not take the token.", map[string]string{"reason": reason})
}

func open(ctx context.Context, app *models.SlackApp) (*secrets, error) {
	text, err := crypt.DecryptString(ctx, app.Secrets)
	if err != nil {
		return nil, err
	}
	var found secrets

	return &found, json.Unmarshal([]byte(text), &found)
}

// tolerance is how old a request of Slack may be, so that nobody sends one again later.
const tolerance = 5 * time.Minute

// Signed tells whether a request is of the Slack of the app.
func Signed(ctx context.Context, app *models.SlackApp, header http.Header, body []byte) bool {
	at := header.Get("X-Slack-Request-Timestamp")
	seconds, err := strconv.ParseInt(at, 10, 64)
	if err != nil || date.Now(ctx).Sub(time.Unix(seconds, 0)).Abs() > tolerance {
		return false
	}
	known, err := open(ctx, app)
	if err != nil || known.Signing == "" {
		return false
	}
	sum := hmac.New(sha256.New, []byte(known.Signing))
	sum.Write([]byte("v0:" + at + ":"))
	sum.Write(body)

	return hmac.Equal([]byte("v0="+hex.EncodeToString(sum.Sum(nil))), []byte(header.Get("X-Slack-Signature")))
}

// Error is why Slack did not do something. It has one of its codes.
type Error struct{ Code string }

func (e *Error) Error() string { return "slack: " + e.Code }

// call uses a method of the API of Slack. An error has neither the token nor what was sent.
func call(ctx context.Context, token, method string, body, into any) error {
	written, err := json.Marshal(body)
	if err != nil {
		return err
	}
	in := services.From(ctx)
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, in.Settings.AI.Slack+"/"+method, bytes.NewReader(written))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	response, err := in.Accounts.Secrets.Do(request)
	if err != nil {
		if wrapped, ok := errors.AsType[*url.Error](err); ok {
			err = wrapped.Err
		}

		return errors.Join(&Error{"unavailable"}, err)
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return errors.Join(&Error{"unavailable"}, err)
	}
	var said struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if json.Unmarshal(answer, &said) != nil {
		return &Error{"http_" + strconv.Itoa(response.StatusCode)}
	}
	if !said.OK {
		return &Error{said.Error}
	}
	if into == nil {
		return nil
	}

	return json.Unmarshal(answer, into)
}
