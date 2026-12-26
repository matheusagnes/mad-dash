package outside

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/boards"
	"app/customers"
	"app/models"
	"app/permissions"
	"app/tenant"
	"app/usage"
)

var linkToken = regexp.MustCompile(`\A[0-9a-f]{64}\z`)

// NewToken is the secret in the address of a link.
func NewToken() string {
	secret := make([]byte, 32)
	_, _ = rand.Read(secret) // never fails

	return hex.EncodeToString(secret)
}

// LinkToken is one as it is kept, or nothing when it cannot be of a link.
func LinkToken(typed string) string {
	if typed = strings.ToLower(typed); !linkToken.MatchString(typed) {
		return ""
	}

	return typed
}

// Terms of a link are what somebody decides about it. Nil leaves one as it is, or as a new
// link is born.
type LinkTerms struct {
	AI        *bool   // off in a new one
	Downloads *bool   // in a new one, what who makes it may do
	Goals     *bool   // off in a new one
	Numbers   *bool   // the ones of the events of a timeline, off in a new one
	Password  *string // empty for none
	For       Audience
	LastDay   *string // empty for no end
}

// Audience is who a link is for. Each customer has its own, to the same dashboard.
type Audience struct {
	Customer *models.Customer // nil for anybody
	owned    bool             // what it opens is of the customer, and so is a link that says nothing
}

// AudienceOf is for the customer that somebody chose, or for the one that something in the
// collection is of.
func AudienceOf(ctx context.Context, collection *int64, ulid string) (Audience, error) {
	owner, err := customers.Of(ctx, collection)
	if err != nil {
		return Audience{}, err
	}
	customer, err := customers.Reader(ctx, ulid, collection)

	return Audience{customer, owner != nil}, err
}

func (a Audience) id() *int64 {
	if a.Customer == nil {
		return nil
	}

	return &a.Customer.ID
}

func (a Audience) of(links *model.Builder[models.PublicLink]) *model.Builder[models.PublicLink] {
	if a.Customer == nil {
		return links.WhereNull("customer_id")
	}
	if !a.owned {
		return links.WhereEq("customer_id", a.Customer.ID)
	}

	return links.WhereGroup(func(links *model.Builder[models.PublicLink]) *model.Builder[models.PublicLink] {
		return links.WhereEq("customer_id", a.Customer.ID).
			OrWhereGroup(func(links *model.Builder[models.PublicLink]) *model.Builder[models.PublicLink] {
				return links.WhereNull("customer_id")
			})
	})
}

// Links are the ones of a dashboard and of its cards, also when their last day is over: that
// can still be changed.
func Links(ctx context.Context, board *models.Dashboard) ([]models.PublicLink, error) {
	return customers.Known(ctx, standing(tenant.Query[models.PublicLink](ctx))).WhereEq("dashboard_id", board.ID).OrderBy("id").Get(ctx)
}

// Link is the one of a dashboard, or of the card of it that has the ULID, or nil.
func Link(ctx context.Context, board *models.Dashboard, card string, to Audience) (*models.PublicLink, error) {
	return shown{board: board, card: card}.link(ctx, to)
}

// shown is what a link opens: a dashboard, a card of it, or a timeline.
type shown struct {
	board    *models.Dashboard
	card     string
	timeline *models.Timeline
}

func (s shown) of(links *model.Builder[models.PublicLink], to Audience) *model.Builder[models.PublicLink] {
	if s.timeline != nil {
		return to.of(links.WhereEq("timeline_id", s.timeline.ID))
	}
	links = to.of(links.WhereEq("dashboard_id", s.board.ID))
	if s.card == "" {
		return links.WhereNull("widget_ulid")
	}

	return links.WhereEq("widget_ulid", s.card)
}

func (s shown) link(ctx context.Context, to Audience) (*models.PublicLink, error) {
	link, err := s.of(standing(tenant.Query[models.PublicLink](ctx)), to).OrderByDesc("id").First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &link, err
}

// alone makes the changes of the links of one thing wait for each other.
func (s shown) alone(ctx context.Context, change func(context.Context) error) error {
	if s.timeline == nil {
		return boards.Alone(ctx, s.board, change)
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := tenant.Query[models.Timeline](ctx).WhereEq("id", s.timeline.ID).LockForUpdate().First(ctx); err != nil {
			return err
		}

		return change(ctx)
	})
}

// record says which card it is about, when it is not the whole dashboard.
func (s shown) record(ctx context.Context, action models.AuditAction, details audit.Details) error {
	if s.timeline != nil {
		return audit.Record(ctx, action, audit.OfTimeline(s.timeline), details)
	}
	if s.card != "" {
		names, err := tenant.WithTrash[models.Widget](ctx).WhereEq("ulid", s.card).Pluck[string](ctx, "name")
		if err != nil {
			return err
		}
		if len(names) > 0 {
			details["card"] = names[0]
		}
	}

	return audit.Record(ctx, action, audit.OfDashboard(s.board), details)
}

func standing(links *model.Builder[models.PublicLink]) *model.Builder[models.PublicLink] {
	return links.WhereEq("enabled", true).WhereNull("revoked_at")
}

// Lasting are the rows of public_links that still have a day to work, in SQL with the day of
// today in the organization as its value.
const Lasting = "(last_day IS NULL OR last_day >= ?)"

// Day is today, as the last day of a link is written.
func Day(ctx context.Context) (string, error) {
	today, err := tenant.Today(ctx)

	return today.Format(time.DateOnly), err
}

// Publicize returns the link of what was already offered, which is a dashboard or a card of
// it, and whether it is new. There is only one for each: another address would break the
// copies that people have.
func Publicize(ctx context.Context, document *boards.Document, terms LinkTerms) (link *models.PublicLink, created bool, err error) {
	theirs, err := whose(ctx, document)
	if err != nil {
		return nil, false, err
	}

	return shown{board: document.Dashboard, card: document.Single()}.publicize(ctx, theirs, terms)
}

// publicize makes the link, or changes the one there is. Theirs are the customers that it has
// something of now, which somebody agrees with by saving it.
func (s shown) publicize(ctx context.Context, theirs []int64, terms LinkTerms) (link *models.PublicLink, created bool, err error) {
	var password *string
	if terms.Password != nil && *terms.Password != "" {
		hashed, err := hash.Make(ctx, *terms.Password)
		if err != nil {
			return nil, false, err
		}
		password = &hashed
	}
	err = s.alone(ctx, func(ctx context.Context) error {
		if link, err = s.link(ctx, terms.For); err != nil {
			return err
		}
		if link == nil {
			downloads := terms.Downloads
			if downloads == nil {
				may, err := permissions.MayDownload(ctx)
				if err != nil {
					return err
				}
				downloads = &may
			}
			link = &models.PublicLink{
				Token: NewToken(), Enabled: true, WidgetULID: optional(s.card),
				AIEnabled: terms.AI != nil && *terms.AI, DownloadsEnabled: *downloads,
				GoalsShown: terms.Goals != nil && *terms.Goals, NumbersShown: terms.Numbers != nil && *terms.Numbers,
				Password: password, CustomerID: terms.For.id(), CreatedBy: tenant.Author(ctx), Customers: db.JSON[[]int64]{V: theirs},
			}
			if s.timeline != nil {
				link.TimelineID = &s.timeline.ID
			} else {
				link.DashboardID = &s.board.ID
			}
			if terms.LastDay != nil {
				link.LastDay = optional(*terms.LastDay)
			}
			created = true
			if err := tenant.Create(ctx, link); err != nil {
				return err
			}

			return s.tell(ctx, models.LinkOpened, link)
		}

		changes := db.Values{}
		if id := terms.For.id(); id != nil && link.CustomerID == nil {
			changes["customer_id"] = *id
		}
		if terms.AI != nil && *terms.AI != link.AIEnabled {
			changes["ai_enabled"] = *terms.AI
		}
		if terms.Downloads != nil && *terms.Downloads != link.DownloadsEnabled {
			changes["downloads_enabled"] = *terms.Downloads
		}
		if terms.Goals != nil && *terms.Goals != link.GoalsShown {
			changes["goals_shown"] = *terms.Goals
		}
		if terms.Numbers != nil && *terms.Numbers != link.NumbersShown {
			changes["numbers_shown"] = *terms.Numbers
		}
		if terms.Password != nil && (password != nil || link.Password != nil) {
			changes["password"] = password
		}
		if terms.LastDay != nil && *terms.LastDay != text(link.LastDay) {
			changes["last_day"] = optional(*terms.LastDay)
		}
		if !slices.Equal(theirs, link.Customers.V) || link.StoppedAt != nil {
			changes["customers_json"], changes["stopped_at"] = db.JSON[[]int64]{V: theirs}, nil
		}
		if len(changes) == 0 {
			return nil
		}
		if err := model.Update(ctx, link, changes); err != nil {
			return err
		}

		return s.tell(ctx, models.LinkChanged, link)
	})

	return link, created, err
}

func optional(text string) *string {
	if text == "" {
		return nil
	}

	return &text
}

func text(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func (s shown) tell(ctx context.Context, action models.AuditAction, link *models.PublicLink) error {
	details := audit.Details{"password": link.Password != nil}
	if s.timeline != nil {
		details["numbers"] = link.NumbersShown
	} else {
		details["ai"], details["downloads"], details["goals"] = link.AIEnabled, link.DownloadsEnabled, link.GoalsShown
	}
	if link.LastDay != nil {
		details["until"] = *link.LastDay
	}

	customer, err := customers.ByID(ctx, link.CustomerID)
	if err != nil {
		return err
	}
	if customer != nil {
		details["customer"] = customer.Name
	}

	return s.record(ctx, action, details)
}

// Withdraw makes the link of a dashboard, or of a card of it, stop working for good.
func Withdraw(ctx context.Context, board *models.Dashboard, card string, to Audience) error {
	return shown{board: board, card: card}.withdraw(ctx, to)
}

func (s shown) withdraw(ctx context.Context, to Audience) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		closed, err := s.of(tenant.Query[models.PublicLink](ctx), to).WhereNull("revoked_at").
			Update(ctx, db.Values{"enabled": false, "revoked_at": date.Now(ctx)})
		if err != nil || closed == 0 {
			return err
		}

		return s.record(ctx, models.LinkClosed, audit.Details{})
	})
}

// EnterWithLink returns the context of the visit that a link to a dashboard allows. Whatever is
// wrong with it, it does not exist. The key is what Unlock gave for the password, when it has one.
func EnterWithLink(ctx context.Context, token, key string) (context.Context, error) {
	return enter(ctx, token, key, false)
}

func enter(ctx context.Context, token, key string, isTimeline bool) (context.Context, error) {
	ctx, link, err := byToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if isTimeline != (link.TimelineID != nil) {
		return nil, api.NotFound()
	}
	if !door(link).Opens(ctx, key) {
		return nil, Locked(ctx)
	}

	return ctx, nil
}

// Locked asks for the password of a link. The page that does it speaks as the organization.
func Locked(ctx context.Context) error {
	return api.Fail(http.StatusUnauthorized, api.LinkPasswordRequired, "This link has a password.", map[string]any{"locale": tenant.Organization(ctx).Locale()})
}

// AgainWithLink enters with a link that somebody used before, and whose password they had, if it
// still works.
func AgainWithLink(ctx context.Context, id int64) (context.Context, error) {
	ctx, _, err := follow(ctx, "id", id)

	return ctx, err
}

func byToken(ctx context.Context, token string) (context.Context, *models.PublicLink, error) {
	if token = LinkToken(token); token == "" {
		return nil, nil, api.NotFound()
	}

	return follow(ctx, "token", token)
}

func follow(ctx context.Context, column string, value any) (context.Context, *models.PublicLink, error) {
	link, err := standing(tenant.Unscoped[models.PublicLink]("the link says which organization it is of")).WhereEq(column, value).First(ctx)
	if err != nil {
		return nil, nil, err
	}
	organization, err := home(ctx, "id", link.OrganizationID)
	if err != nil {
		return nil, nil, err
	}
	visit := &Visit{
		Reader: usage.Reader{Channel: models.PublicChannel, LinkID: link.ID},
		AI:     link.AIEnabled, Downloads: link.DownloadsEnabled, Goals: link.GoalsShown, Numbers: link.NumbersShown, card: text(link.WidgetULID),
		CustomerID: link.CustomerID, agreed: link.Customers.V, told: link.StoppedAt != nil,
	}
	if link.TimelineID != nil {
		visit.Timeline, err = timelineOf(tenant.WithOrganization(ctx, organization), *link.TimelineID)
	} else {
		visit.Dashboard, err = boardOf(tenant.WithOrganization(ctx, organization), "id", *link.DashboardID)
	}
	if err != nil {
		return nil, nil, err
	}
	ctx, err = Enter(ctx, organization, visit)
	if err != nil {
		return nil, nil, err
	}
	today, err := Day(ctx)
	if err != nil {
		return nil, nil, err
	}
	if link.LastDay != nil && *link.LastDay < today {
		return nil, nil, api.NotFound()
	}

	return ctx, &link, nil
}
