// Package hostlogins lets people in on the word of an own system of the organization: it signs who
// somebody is with a secret that only it and this server have, and each signature works once.
package hostlogins

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	"go.laravel.com/cache"
	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/attributes"
	"app/customers"
	"app/directory"
	"app/models"
	"app/services"
	"app/signins"
	"app/tenant"
	"app/tokens"
)

// Audience is where the person goes in. A signature for a page ends up in a browser, and it may not
// open the studio from there.
type Audience string

const (
	Embed  Audience = "embed"
	Studio Audience = "studio"
)

const (
	// longest is for how long a signature may work, and clocks how far apart the two may be.
	longest = 5 * time.Minute
	clocks  = 30 * time.Second
)

// Refusal is why somebody did not come in. Only the administrators read it: whoever sent the
// signature is told nothing.
type Refusal string

func (r Refusal) Error() string { return "the word of the host was refused: " + string(r) }

const (
	unsigned    Refusal = "unsigned"
	expired     Refusal = "expired"
	tooLong     Refusal = "too_long"
	early       Refusal = "clock"
	used        Refusal = "used"
	incomplete  Refusal = "incomplete"
	notAllowed  Refusal = "not_allowed"
	noCustomer  Refusal = "customer"
	unknown     Refusal = "unknown"
	elsewhere   Refusal = "elsewhere"
	notAdmitted Refusal = "refused"
)

type claims struct {
	Audience   string         `json:"aud"`
	ID         string         `json:"jti"`
	IssuedAt   int64          `json:"iat"`
	Expires    int64          `json:"exp"`
	Email      string         `json:"email"`
	Name       string         `json:"name"`
	Customer   string         `json:"customer"` // its public id, or the code that it has in the other system
	Can        []string       `json:"can"`
	Attributes map[string]any `json:"attributes"`
}

// Session is what was opened.
type Session struct {
	Token string
	Until *time.Time // nil in the studio
	Can   []string
}

// NewSecret gives a secret, and how it is stored.
func NewSecret(ctx context.Context) (secret, sealed string, err error) {
	var random [32]byte
	rand.Read(random[:])
	secret = "mdhl_" + hex.EncodeToString(random[:])
	sealed, err = crypt.EncryptString(ctx, secret)

	return secret, sealed, err
}

// Enter opens a session for whoever the signature says. What is wrong with one that was really
// signed is written down for whoever connects the system.
func Enter(r *web.Request, signature string, into Audience) (*Session, error) {
	host, said, err := read(r, signature)
	if err != nil {
		return nil, err
	}
	ctx := tenant.WithOrganization(r, host.Organization)
	session, err := enter(r.WithContext(ctx), host, said, into)
	if refusal := refusalOf(err); refusal != "" {
		if err := model.Update(ctx, host, db.Values{"last_refusal": string(refusal), "last_refused_at": date.Now(r)}); err != nil {
			return nil, err
		}

		return nil, refusal
	}

	return session, err
}

func refusalOf(err error) Refusal {
	refusal, ok := errors.AsType[Refusal](err)
	switch {
	case ok:
		return refusal
	case errors.Is(err, directory.ErrElsewhere):
		return elsewhere
	case errors.Is(err, directory.ErrUnknown):
		return unknown
	case directory.IsRefusal(err):
		return notAdmitted
	}

	return ""
}

// read gives what a system of any organization signed.
func read(ctx context.Context, signature string) (*models.HostLogin, *claims, error) {
	signed, err := jose.ParseSignedCompact(signature, []jose.SignatureAlgorithm{jose.HS256})
	if err != nil || len(signed.Signatures) != 1 {
		return nil, nil, unsigned
	}
	host, err := tenant.Unscoped[models.HostLogin]("the signature says which one, and the secret of it proves that").
		WhereEq("ulid", strings.ToLower(signed.Signatures[0].Header.KeyID)).WhereEq("enabled", true).
		WhereIn("organization_id", db.Table("organizations").WhereNull("deleted_at").Select("id")).
		With("organization").First(ctx)
	if db.IsNotFound(err) {
		return nil, nil, unsigned
	}
	if err != nil {
		return nil, nil, err
	}
	secret, err := crypt.DecryptString(ctx, host.Secret)
	if err != nil {
		return nil, nil, err
	}
	payload, err := signed.Verify([]byte(secret))
	if err != nil {
		return nil, nil, unsigned
	}
	var said claims
	if json.Unmarshal(payload, &said) != nil {
		said = claims{} // which is refused for having nothing
	}

	return &host, &said, nil
}

func enter(r *web.Request, host *models.HostLogin, said *claims, into Audience) (*Session, error) {
	now := date.Now(r)
	if err := said.check(now, into); err != nil {
		return nil, err
	}
	if into == Studio && !host.OpensStudio ||
		slices.ContainsFunc(said.Can, func(one string) bool { return !slices.Contains(host.Can.V, one) }) {
		return nil, notAllowed
	}
	// Remembered for as long as it would be accepted.
	first, err := cache.Add(r, "md-dash:host-login:"+host.ULID+":"+tokens.Digest(said.ID), true, time.Unix(said.Expires, 0).Sub(now)+clocks+time.Second)
	if err != nil {
		return nil, err
	}
	if !first {
		return nil, used
	}

	return directory.Change(r, func(ctx context.Context) (*Session, error) {
		user, customer, err := person(ctx, host, said)
		if err != nil {
			return nil, err
		}
		if err := attributes.Set(ctx, user.ID, models.Host, given(said.Attributes)); err != nil {
			return nil, err
		}
		if err := model.Update(ctx, host, db.Values{"last_used_at": now}); err != nil {
			return nil, err
		}
		session := tokens.Session{Method: models.ByHost, OnlyIn: &host.OrganizationID, Host: &host.ID}
		opened := &Session{Can: []string{}}
		if into == Embed {
			member, err := tenant.Query[models.Membership](ctx).WhereEq("user_id", user.ID).First(ctx)
			if err != nil {
				return nil, err
			}
			opened.Can = (&models.Inside{Can: said.Can}).Given(&member)
			opened.Until = new(now.Add(services.From(ctx).Settings.HostSession).UTC().Truncate(time.Second))
			// All of it is kept, as what the person is here may change during the session.
			session.Can, session.Until = append([]string{}, said.Can...), opened.Until
			if customer != nil {
				session.Customer = &customer.ID
			}
		}
		opened.Token, err = signins.Open(r.WithContext(ctx), user, session)

		return opened, err
	})
}

func (c *claims) check(now time.Time, into Audience) error {
	issued, expires := time.Unix(c.IssuedAt, 0), time.Unix(c.Expires, 0)
	address, err := mail.ParseAddress(c.Email)
	switch {
	case c.ID == "" || c.IssuedAt == 0 || c.Expires == 0 || err != nil || address.Address != c.Email || len(c.Email) > 255 || len([]rune(c.Name)) > 255:
		return incomplete
	case c.Audience != string(into):
		return notAllowed
	case !expires.Add(clocks).After(now):
		return expired
	case issued.After(now.Add(clocks)):
		return early
	case expires.Sub(issued) > longest:
		return tooLong
	}

	return nil
}

// person gives who the system says it is, and the customer that they came for.
func person(ctx context.Context, host *models.HostLogin, said *claims) (*models.User, *models.Customer, error) {
	who := directory.Person{Email: said.Email, Name: strings.TrimSpace(said.Name)}
	if said.Customer == "" {
		user, err := directory.Vouch(ctx, who, false, host.AddsPeople)

		return user, nil, err
	}
	customer, err := tenant.Query[models.Customer](ctx).WhereNull("archived_at").
		WhereGroup(func(q *model.Builder[models.Customer]) *model.Builder[models.Customer] {
			return q.WhereEq("ulid", said.Customer).OrWhereEq("code", said.Customer)
		}).OrderByRaw("CASE WHEN ulid = ? THEN 0 ELSE 1 END", said.Customer).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil, noCustomer
	}
	if err != nil {
		return nil, nil, err
	}
	user, err := directory.Vouch(ctx, who, true, host.AddsPeople)
	if err != nil {
		return nil, nil, err
	}
	is, err := customers.Has(ctx, customer.ID, user.ID)
	if err == nil && !is {
		if !host.AddsPeople {
			return nil, nil, noCustomer
		}
		err = customers.Admit(ctx, customer.ID, user)
	}

	return user, &customer, err
}

// given leaves out the attributes that cannot be kept, which opens less and never more.
func given(sent map[string]any) attributes.Values {
	values := attributes.Values{}
	for name, value := range sent {
		if attributes.IsName(name) && len(values) < attributes.Most {
			if texts := attributes.Text(value); len(texts) > 0 {
				values[name] = texts
			}
		}
	}

	return values
}
