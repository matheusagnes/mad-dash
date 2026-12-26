package notifications

import (
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/web"

	"app/api"
	"app/deliveries"
	"app/engine/whatsapp"
	"app/input"
	"app/models"
	"app/notify"
	"app/phones"
	"app/services"
	"app/tenant"
)

func peopleOf(data input.Data) []notify.Person {
	sent, _ := data.Get("config.people")
	items, _ := sent.([]any)
	people := make([]notify.Person, len(items))
	for i := range items {
		at := "config.people." + strconv.Itoa(i)
		people[i] = notify.Person{Phone: data.String(at + ".phone"), Name: data.String(at + ".name"), How: data.String(at + ".how")}
	}

	return people
}

type whatsappPerson struct {
	Phone   string    `json:"phone"`
	Name    string    `json:"name"`
	How     string    `json:"how"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
	Stopped bool      `json:"stopped"`
}

// ShowWhatsApp has the numbers of people, so only who looks after the channels sees it.
func ShowWhatsApp(r *web.Request) *web.Response {
	stored, err := findChannel(r)
	if err != nil {
		return web.Fail(err)
	}
	if notify.ChannelType(stored.Type) != notify.WhatsApp {
		return web.Fail(api.Fail(http.StatusNotFound, api.ResourceNotFound, "This is not a WhatsApp channel."))
	}
	config := deliveries.OpenChannel(r, stored).Config
	numbers := make([]string, len(config.People))
	for i, person := range config.People {
		numbers[i] = person.Phone
	}
	stopped, err := phones.Stopped(r, numbers)
	if err != nil {
		return web.Fail(err)
	}
	people := make([]whatsappPerson, len(config.People))
	for i, person := range config.People {
		people[i] = whatsappPerson{person.Phone, person.Name, person.How, person.By, person.At, stopped[person.Phone]}
	}
	sent, err := phones.Today(r)
	if err != nil {
		return web.Fail(err)
	}
	settings := &services.From(r).Settings

	return api.OK(struct {
		Number      string           `json:"number"`
		Business    string           `json:"business"`
		Template    string           `json:"template"`
		Language    string           `json:"language"`
		Values      []string         `json:"values"`
		People      []whatsappPerson `json:"people"`
		CallbackURL string           `json:"callbackUrl"` // for the settings of the app at Meta, with VerifyToken
		VerifyToken string           `json:"verifyToken"`
		Heard       bool             `json:"heard"` // nothing is sent before
		SentToday   int              `json:"sentToday"`
		DailyLimit  int              `json:"dailyLimit"`
	}{
		config.Number, config.Business, config.Template, config.Language, append([]string{}, config.Values...), people,
		settings.URL + phones.Path + stored.ULID, phones.Verify(r, stored.ULID), stored.HeardAt != nil, sent, settings.WhatsAppDaily,
	})
}

// WhatsAppTemplates reads the templates of an account, with a token that was just typed or the one of a channel.
func WhatsAppTemplates(r *web.Request) *web.Response {
	data, err := read(r,
		input.F("channel", "sometimes|nullable|string|size:26"),
		input.F("business", "sometimes|nullable|string|max:30"),
		input.F("token", "sometimes|nullable|string|max:1000"),
	)
	if err != nil {
		return web.Fail(err)
	}
	config := notify.Config{Business: data.String("business"), Token: data.String("token")}
	if ulid := data.String("channel"); ulid != "" {
		stored, err := tenant.Query[models.NotificationChannel](r).WhereEq("ulid", ulid).WhereEq("type", string(notify.WhatsApp)).First(r)
		if err != nil {
			return web.Fail(err)
		}
		kept := deliveries.OpenChannel(r, &stored).Config
		if config.Token == "" {
			config.Token = kept.Token
		}
		if config.Business == "" {
			config.Business = kept.Business
		}
	}
	found, err := services.From(r).Sender.Templates(r, config)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		Templates  []whatsapp.Approved `json:"templates"`
		Fills      []string            `json:"fills"` // what may go in a variable
		DailyLimit int                 `json:"dailyLimit"`
	}{found, notify.Fills, services.From(r).Settings.WhatsAppDaily})
}
