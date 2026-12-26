package notify

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/api"
	"app/engine/whatsapp"
)

// Person is somebody who agreed to get the messages of a channel.
type Person struct {
	Phone string `json:"phone"` // with the country, as +5511987654321
	Name  string `json:"name,omitzero"`
	// How says how the person agreed, By is the member who wrote it, and At when.
	How string    `json:"how"`
	By  string    `json:"by"`
	At  time.Time `json:"at"`
}

// Ledger knows who asked to stop and how many messages left today. Package phones has the one of the database.
type Ledger interface {
	// Heard tells whether the service has reached this server, without which nobody could ask to stop.
	Heard() bool
	// Take asks for the place of one message, right before it is sent.
	Take(ctx context.Context, phone string) (ticket int64, refused Refusal, err error)
	Sent(ctx context.Context, ticket int64, phone string, sent whatsapp.Sent) error
	Lost(ctx context.Context, ticket int64, phone string, kind whatsapp.Kind) error
}

// Refusal is why a message was not even sent.
type Refusal string

const (
	AskedToStop  Refusal = "Everybody in this channel asked to stop."
	TooManyToday Refusal = "The organization has sent as many WhatsApp messages as it may in one day."
)

// Fills are what may go in a variable of a template.
var Fills = []string{"title", "numbers", "date", "organization", "link"}

func (w writer) fill(what string, m Message) string {
	switch what {
	case "title":
		return line(m.Title)
	case "numbers":
		return w.numbers(m)
	case "date":
		return w.Moment(m.At)
	case "organization":
		if m.About.Organization != nil {
			return line(m.About.Organization.Name)
		}

		return line(m.Brand.Title())
	case "link":
		return m.URL
	}

	return ""
}

// numbers says in one line what the message is about.
func (w writer) numbers(m Message) string {
	switch {
	case m.Condition != nil:
		return w.condition(*m.Condition)
	case m.Summary != "":
		return line(m.Summary)
	case m.Report != nil:
		return line(cmp.Or(m.Report.Narrative, w.summary(m.Report)))
	}
	var all []string
	for _, metric := range w.metrics(m) {
		all = append(all, metric.Label+": "+metric.Display)
	}
	if all == nil {
		return w.subject(m)
	}

	return strings.Join(all, " · ")
}

func (s *Sender) whatsapp() *whatsapp.Client {
	return &whatsapp.Client{HTTP: s.client, Base: whatsapp.Graph}
}

func (c Config) whatsapp() whatsapp.Account {
	return whatsapp.Account{Number: c.Number, Business: c.Business, Token: c.Token}
}

// WhatsAppSays explains a failure of the service without its words.
func WhatsAppSays(failure *whatsapp.Failure) string {
	text := map[whatsapp.Kind]string{
		whatsapp.Later:     "the service has too much to do, or limited this number for now",
		whatsapp.Unsure:    "it did not answer, and the message may have arrived",
		whatsapp.Access:    "the token, the payment or the account needs attention there",
		whatsapp.Template:  "the template is not approved any more, or it changed",
		whatsapp.Recipient: "this person cannot get it now",
		whatsapp.Stopped:   "this person asked to stop",
		whatsapp.Refused:   "it refused the message",
	}[failure.Kind]
	if failure.Code != 0 {
		text += " (error " + strconv.Itoa(failure.Code) + ")"
	}

	return text
}

func says(err error) (string, bool) {
	failure, ok := errors.AsType[*whatsapp.Failure](err)
	if !ok {
		return "it did not answer", true
	}

	return WhatsAppSays(failure), failure.Kind == whatsapp.Later
}

// tell sends the template to each person, one at a time. Trying is for a test, that only the first one gets.
func (s *Sender) tell(ctx context.Context, channel Channel, w writer, m Message, trying bool) func() *failure {
	pending := channel.Config.People
	if trying {
		pending = pending[:min(1, len(pending))]
	}
	all, refused, reason := len(pending), 0, ""
	// arrived is for one message at least, or perhaps: the delivery is not to be made again for the others.
	arrived := false
	var template *whatsapp.Approved

	return func() *failure {
		switch {
		case all == 0:
			return &failure{text: "This channel has nobody to write to."}
		case channel.Ledger == nil:
			return &failure{text: "Unsupported channel type."}
		case !trying && !channel.Ledger.Heard():
			return &failure{text: "WhatsApp has not reached this server yet, so nobody could ask to stop. Finish the steps of the channel and send a test."}
		}
		if template == nil {
			found, err := s.whatsapp().Find(ctx, channel.Config.whatsapp(), channel.Config.Template, channel.Config.Language)
			if err == nil && (found.Problem != "" || len(found.Variables) != len(channel.Config.Values)) {
				err = &whatsapp.Failure{Kind: whatsapp.Template}
			}
			if err != nil {
				text, again := says(err)

				return &failure{text: "WhatsApp: " + text, retry: again}
			}
			template = found
		}
		values := make([]string, len(channel.Config.Values))
		for i, what := range channel.Config.Values {
			values[i] = w.fill(what, m)
		}
		var again []Person
		for i, person := range pending {
			why, retry := s.tellOne(ctx, channel, person.Phone, template, values)
			switch {
			case why == "":
				arrived = true
			case why == string(TooManyToday):
				refused += len(pending) - i
				reason, pending = why, nil

				return missed(refused, all, reason, false, arrived)
			case why == string(AskedToStop):
				all-- // who asked to stop is not somebody who was missed
			case retry:
				reason = why
				again = append(again, person)
			default:
				reason = why
				refused++
				arrived = arrived || why == WhatsAppSays(&whatsapp.Failure{Kind: whatsapp.Unsure})
			}
		}
		pending = again
		if all == 0 {
			return &failure{text: string(AskedToStop)}
		}

		return missed(refused+len(pending), all, reason, len(pending) > 0, arrived)
	}
}

func missed(missing, all int, reason string, again, arrived bool) *failure {
	if missing == 0 {
		return nil
	}

	return &failure{
		text:  strconv.Itoa(missing) + " of " + strconv.Itoa(all) + " people not served: " + reason,
		retry: again, missing: missing, arrived: arrived,
	}
}

// tellOne gives why one person got nothing, or "", and whether to try again.
func (s *Sender) tellOne(ctx context.Context, channel Channel, phone string, template *whatsapp.Approved, values []string) (string, bool) {
	const unwritten = "the message could not be written down, so it was not sent"
	ticket, refusal, err := channel.Ledger.Take(ctx, phone)
	if err != nil {
		return unwritten, true
	}
	if refusal != "" {
		return string(refusal), false
	}
	// From here on what happened is written down even when the server is closing.
	after := context.WithoutCancel(ctx)
	sent, err := s.whatsapp().Send(ctx, channel.Config.whatsapp(), phone, template, values)
	if err == nil {
		if err := channel.Ledger.Sent(after, ticket, phone, sent); err != nil {
			return "", false // it arrived: sending it again would be worse
		}

		return "", false
	}
	kind := whatsapp.Unsure
	if failure, ok := errors.AsType[*whatsapp.Failure](err); ok {
		kind = failure.Kind
	}
	if err := channel.Ledger.Lost(after, ticket, phone, kind); err != nil {
		return unwritten, false
	}
	if kind == whatsapp.Stopped {
		return string(AskedToStop), false
	}

	return says(err)
}

var (
	graphID     = regexp.MustCompile(`^[0-9]{5,30}$`)
	graphToken  = regexp.MustCompile(`^[A-Za-z0-9_|.-]{20,1000}$`)
	appSecret   = regexp.MustCompile(`^[0-9a-f]{32}$`)
	templateOf  = regexp.MustCompile(`^[a-z0-9_]{1,512}$`)
	languageOf  = regexp.MustCompile(`^[a-z]{2,3}(_[A-Z]{2})?$`)
	phoneNumber = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
)

func whatsappConfig(changes Changes, stored Config, settings Settings) (Config, error) {
	config := Config{
		Number: chosen(changes.Number, stored.Number), Business: chosen(changes.Business, stored.Business),
		Token: chosen(changes.Token, stored.Token), Secret: chosen(changes.Secret, stored.Secret),
		Template: chosen(changes.Template, stored.Template), Language: chosen(changes.Language, stored.Language),
		Values: stored.Values, People: stored.People,
	}
	if changes.Values != nil {
		config.Values = changes.Values
	}
	switch {
	case !graphID.MatchString(config.Number):
		return Config{}, invalid("number", "The ID of a phone number of WhatsApp has only digits, and is not the number itself.")
	case !graphID.MatchString(config.Business):
		return Config{}, invalid("business", "The ID of an account of WhatsApp Business has only digits.")
	case !graphToken.MatchString(config.Token):
		return Config{}, invalid("token", "That does not look like the token of a system user.")
	case !appSecret.MatchString(config.Secret):
		return Config{}, invalid("secret", "The secret of a Meta app has 32 characters, from 0 to 9 and from a to f.")
	case !templateOf.MatchString(config.Template) || !languageOf.MatchString(config.Language):
		return Config{}, invalid("template", "Choose one of the approved templates.")
	case slices.ContainsFunc(config.Values, func(one string) bool { return !slices.Contains(Fills, one) }):
		return Config{}, invalid("values", "Choose what goes in each variable of the template.")
	}
	if changes.People != nil {
		people, err := agreed(changes, stored.People, settings.Recipients)
		if err != nil {
			return Config{}, err
		}
		config.People = people
	}
	if len(config.People) == 0 {
		return Config{}, invalid("people", "A WhatsApp channel needs at least one person who agreed.")
	}

	return config, nil
}

// agreed keeps who wrote each consent, and when, until somebody writes another.
func agreed(changes Changes, stored []Person, most int) ([]Person, error) {
	var people []Person
	for _, one := range changes.People {
		one.Phone = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "").Replace(one.Phone)
		one.Name, one.How = line(one.Name), line(one.How)
		if !phoneNumber.MatchString(one.Phone) {
			return nil, invalid("people", "Write each number with + and the code of the country, as +5511987654321.")
		}
		same := func(other Person) bool { return whatsapp.Same(other.Phone) == whatsapp.Same(one.Phone) }
		if slices.ContainsFunc(people, same) {
			return nil, invalid("people", "The same number is there twice.")
		}
		if len(one.How) < 3 {
			return nil, invalid("people", "Write how each person agreed to get these messages.")
		}
		one.By, one.At = changes.By, changes.At
		if i := slices.IndexFunc(stored, same); i >= 0 && stored[i].How == one.How {
			one.By, one.At = stored[i].By, stored[i].At
		}
		people = append(people, one)
	}
	if len(people) > most {
		return nil, invalid("people", "There are too many people.")
	}

	return people, nil
}

// Templates gives the ones of an account, for somebody to choose.
func (s *Sender) Templates(ctx context.Context, config Config) ([]whatsapp.Approved, error) {
	if !graphID.MatchString(config.Business) || !graphToken.MatchString(config.Token) {
		return nil, invalid("business", "The ID of the account and the token are needed to read the templates.")
	}
	found, err := s.whatsapp().Templates(ctx, config.whatsapp())
	if err != nil {
		text, _ := says(err)

		return nil, api.Fail(http.StatusBadGateway, api.NotificationServiceFailed, "WhatsApp: "+text+".")
	}

	return found, nil
}

// CheckTemplate asks the service whether the template of the settings may be used.
func (s *Sender) CheckTemplate(ctx context.Context, config Config) error {
	found, err := s.whatsapp().Find(ctx, config.whatsapp(), config.Template, config.Language)
	switch {
	case whatsapp.Is(err, whatsapp.Template):
		return invalid("template", "Choose one of the approved templates.")
	case err != nil:
		text, _ := says(err)

		return api.Fail(http.StatusBadGateway, api.NotificationServiceFailed, "WhatsApp: "+text+".")
	case found.Problem == whatsapp.NoWayOut:
		return invalid("template", "The text of the template has to tell people how to stop.")
	case found.Problem != "":
		return invalid("template", "Choose one of the approved templates.")
	case len(found.Variables) != len(config.Values):
		return invalid("values", "Choose what goes in each variable of the template.")
	}

	return nil
}
