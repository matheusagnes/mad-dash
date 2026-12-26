package slack

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/lang"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"app/api"
	"app/conversations"
	"app/factors"
	"app/models"
	"app/services"
	"app/tenant"
)

// Envelope is what Slack sends.
type Envelope struct {
	Type      string `json:"type"`
	Challenge string `json:"challenge"`
	TeamID    string `json:"team_id"`
	EventID   string `json:"event_id"`
	// Shared is for a channel where people of other companies are too.
	Shared bool  `json:"is_ext_shared_channel"`
	Event  Event `json:"event"`
}

type Event struct {
	Type        string `json:"type"`
	Subtype     string `json:"subtype"`
	User        string `json:"user"`
	BotID       string `json:"bot_id"`
	Text        string `json:"text"`
	Channel     string `json:"channel"`
	ChannelType string `json:"channel_type"`
	At          string `json:"ts"`
	Thread      string `json:"thread_ts"`
}

// Take puts a message in the queue: Slack waits for three seconds, and sends again what it thinks
// that did not arrive.
func Take(ctx context.Context, app *models.SlackApp, sent *Envelope) error {
	event := sent.Event
	direct := event.Type == "message" && event.ChannelType == "im"
	if sent.Type != "event_callback" || sent.TeamID != app.TeamID || sent.Shared || event.Subtype != "" || event.BotID != "" ||
		event.User == "" || event.User == app.BotID || !direct && event.Type != "app_mention" {
		return nil
	}
	first, err := cache.Add(ctx, "slack-event:"+strconv.FormatInt(app.ID, 10)+":"+sent.EventID, true, time.Hour)
	if err != nil || !first {
		return err
	}
	if _, err := rate.Attempt(ctx, "slack:"+strconv.FormatInt(app.ID, 10)+":"+event.User, rate.PerMinute(20)); err != nil {
		if _, tooMany := errors.AsType[*rate.TooManyAttemptsError](err); tooMany {
			return nil
		}

		return err
	}
	_, err = queue.Dispatch(ctx, Answer{
		AppID: app.ID, Member: event.User, Channel: event.Channel, At: event.At, Thread: cmp.Or(event.Thread, event.At), Text: event.Text, Direct: direct,
	})

	return err
}

// Answer answers one message.
type Answer struct {
	AppID                             int64
	Member, Channel, At, Thread, Text string
	Direct                            bool
}

func (Answer) JobName() string           { return "slack.answer" }
func (Answer) JobOptions() queue.Options { return queue.Options{Timeout: services.StudyJob, Tries: 1} }

// mention is how the message names the app, or anybody.
var mention = regexp.MustCompile(`<@[A-Z0-9]+(\|[^>]*)?>`)

func (j Answer) Handle(ctx context.Context) error {
	app, err := tenant.Unscoped[models.SlackApp]("a job only knows the id, and works in the organization of the row").WhereEq("id", j.AppID).First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	organization, err := model.Query[models.Organization]().WhereEq("id", app.OrganizationID).WhereNull("deleted_at").First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	language := "en"
	if chosen := organization.Locale(); chosen != nil {
		language = *chosen
	}
	ctx = in(ctx, language)
	question := strings.TrimSpace(plain(mention.ReplaceAllString(j.Text, "")))

	if j.Direct && isCode.MatchString(question) {
		joined, err := join(ctx, &app, j.Member, question)
		if err != nil {
			return err
		}
		if joined {
			return j.say(ctx, &app, lang.Get(ctx, "Done. Now ask me about your data."))
		}
	}
	person, err := one(people(&app).WhereEq("member", j.Member).First(ctx))
	if err != nil {
		return err
	}
	if person == nil {
		return j.whisper(ctx, &app, lang.Get(ctx, "I do not know who you are yet. Open :address, get a code, and send it to me in a direct message.", "address",
			services.From(ctx).Settings.StudioURL+"/settings/account"))
	}
	if !j.Direct && !app.InChannels {
		return j.whisper(ctx, &app, lang.Get(ctx, "I only answer in direct messages here."))
	}
	if question == "" {
		return j.whisper(ctx, &app, lang.Get(ctx, "Write your question after my name."))
	}

	as, membership, err := conversations.As(ctx, app.OrganizationID, person.UserID)
	if err == nil {
		err = enters(as, membership)
	}
	if db.IsNotFound(err) || errors.Is(err, conversations.ErrLeft) {
		return j.whisper(ctx, &app, lang.Get(ctx, "You have no access to the assistant now. Talk to an administrator."))
	}
	if err != nil {
		return err
	}

	return j.answer(in(as, membership.User.Locale), &app, person, question)
}

func in(ctx context.Context, language string) context.Context {
	return lang.WithLocale(ctx, strings.ReplaceAll(language, "-", "_"))
}

// enters has the rules of the organization that make sense here. Nobody knows from which network a
// message was written, so one that only opens from its own networks does not open.
func enters(ctx context.Context, m *models.Membership) error {
	if m.Organization.AllowedIPs != nil && len(m.Organization.AllowedIPs.V) > 0 {
		return conversations.ErrLeft
	}
	open, err := m.Organization.OpenAt(date.Now(ctx))
	if err != nil {
		return err
	}
	missing, err := factors.Missing(ctx, m.User, m.Organization)
	if err != nil {
		return err
	}
	if missing || !open && m.Role != models.Owner {
		return conversations.ErrLeft
	}

	return nil
}

func (j Answer) answer(ctx context.Context, app *models.SlackApp, person *models.SlackPerson, question string) error {
	known, err := open(ctx, app)
	if err != nil {
		return err
	}
	var waiting struct {
		At string `json:"ts"`
	}
	if err := call(ctx, known.Token, "chat.postMessage", j.message(lang.Get(ctx, "Looking at the data…")), &waiting); err != nil {
		return err
	}
	text, err := j.ask(ctx, person, question)
	if err != nil {
		slog.WarnContext(ctx, "A question of Slack was not answered.", "error", err)
		text = lang.Get(ctx, "I could not answer. Try again in a while.")
		if said, ok := errors.AsType[*api.Error](err); ok {
			switch said.Code {
			case api.AIKeyRequired:
				text = lang.Get(ctx, "There is no AI account for you to ask with. Add one in the assistant of the studio, or talk to an administrator.")
			case api.AILimitReached:
				text = lang.Get(ctx, "The questions of this month are over.")
			}
		}
	}
	body := j.message(text)
	delete(body, "thread_ts")
	body["ts"] = waiting.At
	if !j.Direct {
		note := lang.Get(ctx, "Answered with what :person may see.", "person", "<@"+j.Member+">")
		body["blocks"] = append(body["blocks"].([]any), map[string]any{"type": "context", "elements": []any{map[string]string{"type": "mrkdwn", "text": note}}})
	}

	return call(ctx, known.Token, "chat.update", body, nil)
}

func (j Answer) ask(ctx context.Context, person *models.SlackPerson, question string) (string, error) {
	thread, err := one(model.Query[models.SlackThread]().
		WhereEq("slack_person_id", person.ID).WhereEq("channel", j.Channel).WhereEq("thread", j.Thread).First(ctx))
	if err != nil {
		return "", err
	}
	conversation := ""
	if thread != nil {
		conversation = thread.ConversationID
	}
	sent, err := http.NewRequestWithContext(ctx, http.MethodPost, "/api/slack", nil)
	if err != nil {
		return "", err
	}
	reply, err := conversations.Answer(web.NewRequest(sent).WithContext(ctx), question, conversation)
	if reply != nil && thread == nil {
		if err := model.Create(ctx, &models.SlackThread{
			SlackPersonID: person.ID, Channel: j.Channel, Thread: j.Thread, ConversationID: reply.Conversation.ID, CreatedAt: date.Now(ctx),
		}); err != nil { // of two questions at once, the thread goes on with one
			slog.WarnContext(ctx, "A thread of Slack was not kept.", "error", err)
		}
	}
	if err != nil {
		return "", err
	}

	return cmp.Or(reply.Text, lang.Get(ctx, "I could not answer. Try again in a while.")), nil
}

// most is what Slack takes in one message, with room for the escapes.
const most = 11000

func (j Answer) message(text string) map[string]any {
	text = safe(text)
	shown := []rune(text)
	if len(shown) > most {
		text = string(shown[:most]) + "…"
	}

	return map[string]any{
		"channel": j.Channel, "thread_ts": j.Thread, "text": string(shown[:min(len(shown), 300)]), "unfurl_links": false, "unfurl_media": false,
		"blocks": []any{map[string]string{"type": "markdown", "text": text}},
	}
}

func (j Answer) say(ctx context.Context, app *models.SlackApp, text string) error {
	known, err := open(ctx, app)
	if err != nil {
		return err
	}

	return call(ctx, known.Token, "chat.postMessage", j.message(text), nil)
}

// whisper is only for who asked, also in a channel.
func (j Answer) whisper(ctx context.Context, app *models.SlackApp, text string) error {
	if j.Direct {
		return j.say(ctx, app, text)
	}
	known, err := open(ctx, app)
	if err != nil {
		return err
	}
	body := j.message(text)
	body["user"] = j.Member

	return call(ctx, known.Token, "chat.postEphemeral", body, nil)
}

// safe keeps what comes from the data from calling everybody in a channel, or bringing a picture of
// another site.
func safe(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", "![", "[").Replace(text)
}

// plain undoes how Slack writes what a person typed.
func plain(text string) string {
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(text)
}
