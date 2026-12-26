package outside

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/api"
	"app/audit"
	"app/boards"
	"app/engine/ordered"
	"app/models"
	"app/services"
	"app/tenant"
	"app/usage"
)

const (
	issuer   = "mad-dash"
	audience = "embed"
	subject  = "embed:" // and the dashboard
)

// claims are what a token says. The server signs it, so it is true.
type claims struct {
	Issuer       string         `json:"iss"`
	Audience     string         `json:"aud"`
	Subject      string         `json:"sub"`
	ID           string         `json:"jti"`
	Organization string         `json:"org"`
	Dashboard    string         `json:"dash"`
	Card         string         `json:"card,omitzero"` // the only widget that it opens
	Version      *int64         `json:"ver"`
	Params       jsontext.Value `json:"params"`
	Allow        []string       `json:"allow"`
	AI           bool           `json:"ai"`
	Downloads    bool           `json:"dl"`
	Goals        bool           `json:"goals,omitzero"`
	Writes       []string       `json:"writes,omitzero"`
	Can          []string       `json:"can,omitzero"`
	EndUser      *string        `json:"eu"`
	IssuedAt     int64          `json:"iat"`
	Expires      int64          `json:"exp"`
}

// What a token may be given besides seeing the dashboard. Each one is off until it is asked for.
const (
	// Drill opens the whole menu of a click, whatever the author of each card marked.
	Drill = "drill"
	// Explore lets the visitor ask the model of a card something else.
	Explore = "explore"
	// Hooks tells the page that has the iframe what was clicked.
	Hooks = "hooks"
	// Translations says the texts of the dashboard in the language of the page.
	Translations = "translations"
)

var Abilities = []string{Drill, Explore, Hooks, Translations}

// Terms are what somebody asks a token to allow.
type Terms struct {
	TTL     time.Duration  // none is the usual one
	Subject *string        // who it is for, in the words of the site that embeds
	Params  map[string]any // values that the visitor cannot change
	Allow   []string       // filters and parameters that they can
	Latest  bool           // follow what is published, instead of what is now
	AI      bool
	// Downloads lets the visitor make files of what they see.
	Downloads bool
	Goals     bool             // show the ones of the organization in the charts
	Writes    []string         // what the visitor may write in, of what is on the dashboard
	Can       []string         // of Abilities
	ThemeID   *int64           // before the one of the dashboard
	Customer  *models.Customer // who it is for, and whose databases it reads
}

type Token struct {
	Token     string `json:"token"`
	JTI       string `json:"jti"`
	ExpiresIn int    `json:"expiresIn"`
	ExpiresAt string `json:"expiresAt"`
}

// Issue makes a token for what was already offered, as it is published now.
func Issue(ctx context.Context, document *boards.Document, terms Terms) (*Token, error) {
	loose, err := unheld(document, terms.Params, terms.Writes)
	if err != nil {
		return nil, err
	}
	if len(loose) > 0 {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"No card of the published dashboard uses these parameters, so locking them would protect nothing.",
			map[string][]string{"params": loose})
	}
	open, err := document.Unmatched(terms.Params)
	if err != nil {
		return nil, err
	}
	if len(open) > 0 {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"These cards join another source and keep the rows of it that match nothing, which the locked values would not choose. "+
				"Connect every locked filter to a field of the card, or keep only the rows of the question in the join.",
			map[string][]string{"cards": open})
	}
	for _, ulid := range terms.Writes {
		if err := mayGiveWriting(ctx, document, terms.Params, ulid); err != nil {
			return nil, err
		}
	}
	if err := agree(ctx, document); err != nil {
		return nil, err
	}
	theirs, err := whose(ctx, document)
	if err != nil {
		return nil, err
	}
	board := document.Dashboard
	settings := services.From(ctx).Settings.Embed
	ttl := min(cmp.Or(terms.TTL, settings.TTL), settings.MaxTTL)
	now := date.Now(ctx).UTC().Truncate(time.Second)
	if terms.Params == nil {
		terms.Params = map[string]any{}
	}
	params, err := json.Marshal(terms.Params, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	allow := append([]string{}, terms.Allow...)
	row := &models.EmbedToken{
		JTI: models.NewULID(ctx), DashboardID: board.ID, Subject: terms.Subject, Params: string(params),
		AIEnabled: terms.AI, DownloadsEnabled: terms.Downloads, GoalsShown: terms.Goals, WidgetULID: optional(document.Single()), ThemeID: terms.ThemeID, IssuedBy: tenant.Author(ctx), ExpiresAt: now.Add(ttl),
		Customers: db.JSON[[]int64]{V: theirs}, Writes: db.JSON[[]string]{V: append([]string{}, terms.Writes...)},
	}
	if len(terms.Can) > 0 {
		row.Can = &db.JSON[[]string]{V: terms.Can}
	}
	if terms.Customer != nil {
		row.CustomerID = &terms.Customer.ID
	}
	if !terms.Latest {
		row.DashboardVersionID = board.PublishedVersionID
	}
	allowed, err := json.Marshal(allow)
	if err != nil {
		return nil, err
	}
	row.Allow = string(allowed)

	payload, err := json.Marshal(claims{
		Issuer: issuer, Audience: audience, Subject: subject + board.ULID, ID: row.JTI,
		Organization: tenant.Organization(ctx).ULID, Dashboard: board.ULID, Card: document.Single(), Version: row.DashboardVersionID,
		Params: params, Allow: allow, AI: terms.AI, Downloads: terms.Downloads, Goals: terms.Goals, Writes: terms.Writes, Can: terms.Can, EndUser: terms.Subject,
		IssuedAt: now.Unix(), Expires: row.ExpiresAt.Unix(),
	})
	if err != nil {
		return nil, err
	}
	secret := secrets(ctx)[0]
	options := (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", fingerprint(secret))
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.HS256, Key: secret}, options)
	if err != nil {
		return nil, err
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		return nil, err
	}
	token, err := signed.CompactSerialize()
	if err != nil {
		return nil, err
	}

	// Who it is for and what it locks are of the customer who asks, and stay out of the trail.
	details := audit.Details{"token": row.JTI, "ai": terms.AI, "downloads": terms.Downloads, "goals": terms.Goals, "writes": len(terms.Writes)}
	if len(terms.Can) > 0 {
		details["can"] = terms.Can
	}
	if terms.Customer != nil {
		details["customer"] = terms.Customer.Name
	}
	err = audit.Change(ctx, models.TokenIssued, audit.OfDashboard(board), details, func(ctx context.Context) error {
		return tenant.Create(ctx, row)
	})

	return &Token{token, row.JTI, int(ttl.Seconds()), *api.Time(&row.ExpiresAt)}, err
}

// secrets are the ones that a token may be signed with, the one in use first. Without one
// of its own, it comes from the key of the application.
func secrets(ctx context.Context) [][]byte {
	settings := services.From(ctx).Settings
	if settings.Embed.Secret == "" {
		derived := hmac.New(sha256.New, []byte(settings.Key))
		derived.Write([]byte("mad-dash embed tokens"))

		return [][]byte{derived.Sum(nil)}
	}
	all := [][]byte{[]byte(settings.Embed.Secret)}
	if settings.Embed.PreviousSecret != "" {
		all = append(all, []byte(settings.Embed.PreviousSecret))
	}

	return all
}

func fingerprint(secret []byte) string {
	sum := sha1.Sum(secret)

	return hex.EncodeToString(sum[:])[:8]
}

// InvalidToken is all that is said of a token that does not work.
func InvalidToken() error {
	return api.Fail(http.StatusUnauthorized, api.EmbedInvalidToken, "Invalid embed token.")
}

var errInvalid = errors.New("the token was not made here, or is over")

// EnterWithToken returns the context of the visit that a token allows.
func EnterWithToken(ctx context.Context, token string) (context.Context, error) {
	c, err := read(ctx, token)
	if err != nil {
		return nil, InvalidToken()
	}
	organization, board, err := find(ctx, c.Organization, "ulid", c.Dashboard, "ulid")
	if db.IsNotFound(err) {
		return nil, InvalidToken()
	}
	if err != nil {
		return nil, err
	}
	visit, err := c.visit(board)
	if err != nil {
		return nil, InvalidToken()
	}
	now, inside := date.Now(ctx), tenant.WithOrganization(ctx, organization)
	row, err := tenant.Query[models.EmbedToken](inside).WhereEq("jti", c.ID).WhereNull("revoked_at").Where("expires_at", ">", now).First(ctx)
	if db.IsNotFound(err) || err == nil && row.DashboardID != board.ID {
		return nil, InvalidToken()
	}
	if err != nil {
		return nil, err
	}
	visit.TokenID, visit.ThemeID, visit.CustomerID, visit.agreed = row.ID, row.ThemeID, row.CustomerID, row.Customers.V
	if ctx, err = Enter(ctx, organization, visit); err != nil {
		return nil, err
	}
	if row.LastUsedAt == nil || row.LastUsedAt.Before(now.Add(-time.Minute)) {
		if _, err := tenant.Query[models.EmbedToken](ctx).WhereEq("id", row.ID).Update(ctx, db.Values{"last_used_at": now}); err != nil {
			return nil, err
		}
	}

	return ctx, nil
}

// AgainWithToken enters with a token that somebody used before, if it still works.
func AgainWithToken(ctx context.Context, id int64) (context.Context, error) {
	row, err := tenant.Unscoped[models.EmbedToken]("the token says which organization it is of").
		WhereEq("id", id).WhereNull("revoked_at").Where("expires_at", ">", date.Now(ctx)).First(ctx)
	if err != nil {
		return nil, err
	}
	organization, board, err := find(ctx, row.OrganizationID, "id", row.DashboardID, "id")
	if err != nil {
		return nil, err
	}
	c := claims{ID: row.JTI, Card: text(row.WidgetULID), Version: row.DashboardVersionID, Params: jsontext.Value(row.Params), AI: row.AIEnabled, Downloads: row.DownloadsEnabled, Goals: row.GoalsShown, Writes: row.Writes.V}
	if row.Can != nil {
		c.Can = row.Can.V
	}
	if err := json.Unmarshal([]byte(row.Allow), &c.Allow); err != nil {
		return nil, err
	}
	visit, err := c.visit(board)
	if err != nil {
		return nil, err
	}
	visit.TokenID, visit.ThemeID, visit.CustomerID, visit.agreed = row.ID, row.ThemeID, row.CustomerID, row.Customers.V

	return Enter(ctx, organization, visit)
}

func (c *claims) visit(board *models.Dashboard) (*Visit, error) {
	params, err := ordered.Decode(c.Params)
	if err != nil {
		return nil, err
	}
	visit := &Visit{
		Reader: usage.Reader{Channel: models.EmbedChannel, EmbedJTI: c.ID}, Dashboard: board, AI: c.AI, Downloads: c.Downloads, Goals: c.Goals,
		Can: c.Can, versionID: c.Version, card: c.Card, allowed: c.Allow, writes: c.Writes, locked: map[string]any{},
	}
	for name, value := range ordered.Entries(params) {
		visit.locked[name] = value
	}

	return visit, nil
}

func read(ctx context.Context, token string) (*claims, error) {
	signed, err := jose.ParseSignedCompact(token, []jose.SignatureAlgorithm{jose.HS256})
	if err != nil {
		return nil, err
	}
	for _, secret := range secrets(ctx) {
		payload, err := signed.Verify(secret)
		if err != nil {
			continue
		}
		var c claims
		if err := json.Unmarshal(payload, &c); err != nil {
			return nil, err
		}
		if c.Issuer != issuer || c.Audience != audience || c.Subject != subject+c.Dashboard ||
			!time.Unix(c.Expires, 0).After(date.Now(ctx)) {
			return nil, errInvalid
		}
		c.Dashboard = strings.ToLower(c.Dashboard)

		return &c, nil
	}

	return nil, errInvalid
}
