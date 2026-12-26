// Package oauth lets people connect a program to their account without giving it a secret:
// the program registers, the person agrees in the studio, and it gets a token that lasts for
// an hour and that it can renew. It is OAuth 2.1 for programs that cannot keep a secret, as
// MCP asks for it.
package oauth

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/access"
	"app/models"
	"app/services"
	"app/tenant"
	"app/tokens"
)

const (
	codeLasts    = 5 * time.Minute
	tokenLasts   = time.Hour
	renewalLasts = 60 * 24 * time.Hour
	againWithin  = time.Minute
	// A program that nobody connected is forgotten.
	unusedLasts = 24 * time.Hour
)

// Error is one that the program reads, with the names of the protocol.
type Error struct{ Code, Description string }

func (e *Error) Error() string { return e.Code + ": " + e.Description }

func refuse(code, description string) error { return &Error{code, description} }

// Issuer is the address that names this server.
func Issuer(ctx context.Context) string { return services.From(ctx).Settings.AgentsURL }

// schemes are the ones of the programs that open themselves in the computer of the person.
// Another one could run something in the page that goes there.
var schemes = []string{"claude", "cursor", "vscode", "vscode-insiders", "windsurf", "zed"}

const longestAddress = 2000

// returns reads an address that a program may be sent back to.
func returns(address string) (*url.URL, bool) {
	at, err := url.Parse(address)
	if err != nil || len(address) > longestAddress || at.Host == "" || at.User != nil || strings.Contains(address, "#") {
		return nil, false
	}
	switch {
	case at.Scheme == "https", at.Scheme == "http" && loopback(at):
		return at, true
	default:
		return at, slices.Contains(schemes, at.Scheme)
	}
}

func loopback(at *url.URL) bool {
	if at.Hostname() == "localhost" {
		return true
	}
	address, err := netip.ParseAddr(at.Hostname())

	return err == nil && address.IsLoopback()
}

// registered tells whether a program said that it can be sent to the address. A program that
// listens in the computer of the person takes any port that is free.
func registered(client *models.OAuthClient, address string) bool {
	asked, ok := returns(address)
	if !ok {
		return false
	}

	return slices.ContainsFunc(client.RedirectURIs.V, func(known string) bool {
		if known == address {
			return true
		}
		at, ok := returns(known)
		if !ok || at.Scheme != "http" || asked.Scheme != "http" {
			return false
		}
		at.Host, asked.Host = net.JoinHostPort(at.Hostname(), ""), net.JoinHostPort(asked.Hostname(), "")

		return at.String() == asked.String()
	})
}

const mostAddresses = 10

// Register makes a program known.
func Register(ctx context.Context, name string, addresses []string) (*models.OAuthClient, error) {
	if len(addresses) == 0 || len(addresses) > mostAddresses {
		return nil, refuse("invalid_redirect_uri", "Send between one and ten redirect_uris.")
	}
	for _, address := range addresses {
		if _, ok := returns(address); !ok {
			return nil, refuse("invalid_redirect_uri", "A redirect_uri has to use https, or http in this computer.")
		}
	}
	client := &models.OAuthClient{Name: name, RedirectURIs: db.NewJSON(addresses)}

	return client, model.Create(ctx, client)
}

// Asked is what a program wants, as it wrote it in the address that the person opened.
type Asked struct {
	ClientID, RedirectURI, ResponseType string
	Challenge, Method                   string
	Resource                            string
}

// Client finds who asks. Its errors are for the person: nobody is sent to an address before
// it is known to be the one of the program.
func (a Asked) Client(ctx context.Context, resource string) (*models.OAuthClient, error) {
	client, err := model.Query[models.OAuthClient]().WhereEq("ulid", a.ClientID).First(ctx)
	switch {
	case db.IsNotFound(err):
		return nil, refuse("invalid_client", "This program is not known here. Take the connection out of it and add it again.")
	case err != nil:
		return nil, err
	case !registered(&client, a.RedirectURI):
		return nil, refuse("invalid_redirect_uri", "The program asks to be sent to an address that is not its own.")
	case a.ResponseType != "code":
		return nil, refuse("unsupported_response_type", "The program has to ask for a code.")
	case a.Method != "S256" || len(a.Challenge) != 43:
		return nil, refuse("invalid_request", "The program has to send a code_challenge made with S256.")
	case a.Resource != "" && !Same(a.Resource, resource):
		return nil, refuse("invalid_target", "The program asks for another server.")
	}

	return &client, nil
}

// Same compares two addresses as people write them.
func Same(a, b string) bool {
	one, err := url.Parse(strings.TrimSuffix(a, "/"))
	other, failure := url.Parse(b)

	return err == nil && failure == nil && strings.EqualFold(one.Scheme, other.Scheme) && strings.EqualFold(one.Host, other.Host) &&
		one.EscapedPath() == other.EscapedPath() && one.RawQuery == other.RawQuery
}

// Agree stores what the person let the program do, and returns the code for it.
func (a Asked) Agree(ctx context.Context, client *models.OAuthClient, scopes []string) (string, error) {
	code := tokens.Secret("")

	return code, tenant.Create(ctx, &models.OAuthGrant{
		UserID: tenant.UserID(ctx), ClientID: client.ID, Scopes: db.NewJSON(scopes), RedirectURI: a.RedirectURI,
		Challenge: a.Challenge, CodeHash: tokens.Digest(code), CodeExpiresAt: date.Now(ctx).Add(codeLasts),
	})
}

// Back is the address that the browser goes to with the answer.
func Back(ctx context.Context, address, state string, answer url.Values) string {
	at, err := url.Parse(address)
	if err != nil {
		return address // it was read before
	}
	query := at.Query()
	for name, values := range answer {
		query[name] = values
	}
	if state != "" {
		query.Set("state", state)
	}
	query.Set("iss", Issuer(ctx))
	at.RawQuery = query.Encode()

	return at.String()
}

// Tokens are the two secrets that a program gets.
type Tokens struct {
	Access, Renewal string
	Scopes          []string
	Lasts           time.Duration
}

var errGrant = refuse("invalid_grant", "The code or the refresh token does not work. Ask the person to connect again.")

// Exchange gives the tokens for a code, once.
func Exchange(ctx context.Context, clientID, code, address, verifier string) (*Tokens, error) {
	grant, err := find(ctx, clientID, "code_hash", tokens.Digest(code))
	if err != nil {
		return nil, err
	}
	if grant.TokenID != nil {
		// Two have the code, and there is no telling which one is the program.
		return nil, giveUp(ctx, grant)
	}
	sum := sha256.Sum256([]byte(verifier))
	made := base64.RawURLEncoding.EncodeToString(sum[:])
	if !grant.CodeExpiresAt.After(date.Now(ctx)) || grant.RedirectURI != address || subtle.ConstantTimeCompare([]byte(made), []byte(grant.Challenge)) != 1 {
		return nil, errGrant
	}

	given := &Tokens{Scopes: grant.Scopes.V, Lasts: tokenLasts}
	ctx = tenant.WithOrganization(ctx, grant.Organization)
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		// What the same program had of this person ends with the new one.
		before := tenant.Query[models.OAuthGrant](ctx).WhereEq("client_id", grant.ClientID).WhereEq("user_id", grant.UserID).WhereNotNull("token_id")
		earlier, err := before.Pluck[int64](ctx, "token_id")
		if err != nil {
			return err
		}
		if len(earlier) > 0 {
			if _, err := tenant.Query[models.AgentToken](ctx).WhereIn("id", earlier).WhereNull("revoked_at").
				Update(ctx, db.Values{"revoked_at": date.Now(ctx)}); err != nil {
				return err
			}
		}
		token, access, err := tokens.IssueConnection(ctx, grant.UserID, grant.Client.Name, grant.Scopes, date.Now(ctx).Add(tokenLasts))
		if err != nil {
			return err
		}
		given.Access = access
		given.Renewal, err = renew(ctx, tenant.Query[models.OAuthGrant](ctx).WhereEq("id", grant.ID).WhereNull("token_id"), db.Values{"token_id": token.ID})

		return err
	})
	if err != nil {
		return nil, err
	}

	return given, nil
}

// Renew changes the secret of a grant for another one, and its token too.
func Renew(ctx context.Context, clientID, renewal string) (*Tokens, error) {
	grant, err := find(ctx, clientID, "renewal_hash", tokens.Digest(renewal))
	if err == errGrant {
		spent, err := find(ctx, clientID, "spent_hash", tokens.Digest(renewal))
		if err != nil {
			return nil, err
		}

		// A program with two windows, or one that lost the answer, sends it again at once.
		if renewed := spent.RenewalExpiresAt.Add(-renewalLasts); date.Now(ctx).Sub(renewed) <= againWithin {
			return nil, errGrant
		}

		return nil, giveUp(ctx, spent)
	}
	if err != nil {
		return nil, err
	}
	now := date.Now(ctx)
	if grant.Token == nil || grant.Token.RevokedAt != nil || grant.RenewalExpiresAt == nil || !grant.RenewalExpiresAt.After(now) {
		return nil, errGrant
	}
	if still, err := connects(ctx, grant); err != nil || !still {
		return nil, cmp.Or(err, errGrant)
	}

	given := &Tokens{Scopes: grant.Scopes.V, Lasts: tokenLasts}
	ctx = tenant.WithOrganization(ctx, grant.Organization)
	err = db.Transaction(ctx, func(ctx context.Context) error {
		spent := tokens.Digest(renewal)
		given.Renewal, err = renew(ctx, tenant.Query[models.OAuthGrant](ctx).WhereEq("id", grant.ID).WhereEq("renewal_hash", spent), db.Values{"spent_hash": spent})
		if err != nil {
			return err
		}
		given.Access, err = tokens.Renew(ctx, grant.Token, now.Add(tokenLasts))

		return err
	})
	if err != nil {
		return nil, err
	}

	return given, nil
}

// connects tells whether the person may still connect programs in the organization.
func connects(ctx context.Context, grant *models.OAuthGrant) (bool, error) {
	if grant.User == nil || grant.User.DeactivatedAt != nil {
		return false, nil
	}
	grant.User.OnlyIn = grant.OrganizationID
	membership, err := access.Memberships(grant.User).First(ctx)
	if db.IsNotFound(err) {
		return false, nil
	}

	return err == nil && membership.ConnectsPrograms(), err
}

// renew writes a new secret in the one row that is still as it was read.
func renew(ctx context.Context, row *model.Builder[models.OAuthGrant], more db.Values) (string, error) {
	renewal := tokens.Secret("mdren_")
	more["renewal_hash"], more["renewal_expires_at"] = tokens.Digest(renewal), date.Now(ctx).Add(renewalLasts)
	changed, err := row.Update(ctx, more)
	if err == nil && changed == 0 {
		err = errGrant
	}

	return renewal, err
}

// Revoke ends a connection with either of its secrets. One that is not known is no error.
func Revoke(ctx context.Context, given string) error {
	hash := tokens.Digest(given)
	token, err := tenant.Unscoped[models.AgentToken]("the secret is what tells the organization").WhereEq("token_hash", hash).WhereNotNull("scopes").First(ctx)
	if db.IsNotFound(err) {
		var grant models.OAuthGrant
		grant, err = tenant.Unscoped[models.OAuthGrant]("the secret is what tells the organization").WhereEq("renewal_hash", hash).With("token").First(ctx)
		if db.IsNotFound(err) || err == nil && grant.Token == nil {
			return nil
		}
		if err == nil {
			token = *grant.Token
		}
	}
	if err != nil || token.RevokedAt != nil {
		return err
	}

	return model.Update(ctx, &token, db.Values{"revoked_at": date.Now(ctx)})
}

// giveUp ends the connection of a secret that was used twice.
func giveUp(ctx context.Context, grant *models.OAuthGrant) error {
	if grant.Token != nil && grant.Token.RevokedAt == nil {
		if err := model.Update(ctx, grant.Token, db.Values{"revoked_at": date.Now(ctx)}); err != nil {
			return err
		}
	}

	return errGrant
}

func find(ctx context.Context, clientID, column, hash string) (*models.OAuthGrant, error) {
	grant, err := tenant.Unscoped[models.OAuthGrant]("the secret is what tells the organization").WhereEq(column, hash).
		With("client", "organization", "token", "user").First(ctx)
	if db.IsNotFound(err) || err == nil && (grant.Client == nil || grant.Client.ULID != clientID || grant.Organization == nil) {
		return nil, errGrant
	}

	return &grant, err
}

// Prune forgets the codes that nobody used, the connections that ended by themselves, and the
// programs that nobody connected.
func Prune(ctx context.Context) error {
	now := date.Now(ctx)
	grants := func() *model.Builder[models.OAuthGrant] {
		return tenant.Unscoped[models.OAuthGrant]("what is over goes away in every organization")
	}
	tokens := func() *model.Builder[models.AgentToken] {
		return tenant.Unscoped[models.AgentToken]("what is over goes away in every organization")
	}
	if _, err := grants().WhereNull("token_id").Where("code_expires_at", "<", now).Delete(ctx); err != nil {
		return err
	}
	if _, err := tokens().WhereNull("revoked_at").WhereIn("id", grants().Where("renewal_expires_at", "<", now).Select("token_id")).
		Update(ctx, db.Values{"revoked_at": now}); err != nil {
		return err
	}
	if _, err := grants().WhereIn("token_id", tokens().WhereNotNull("revoked_at").Select("id")).
		Where("updated_at", "<", now.Add(-unusedLasts)).Delete(ctx); err != nil {
		return err
	}
	_, err := db.Table("oauth_clients").Where("created_at", "<", now.Add(-unusedLasts)).
		WhereNotIn("id", grants().Select("client_id")).Delete(ctx)

	return err
}
