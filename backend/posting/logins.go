package posting

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/appearance"
	"app/audit"
	"app/connectors"
	"app/engine/advertising"
	"app/engine/connector"
	"app/engine/social"
	"app/mails"
	"app/models"
	"app/services"
	"app/tenant"
)

// Service is what somebody signs in to: a network, its ads, or a library of files.
type Service struct {
	Name, Title string
	Login       *connector.OAuth
	limits      []connector.Limit
	who         func(context.Context, *connector.Session) (*connector.Identity, error)
	// Library is whether it only has files. Each member has their own login of one.
	Library bool
}

func ServiceOf(name string) (*Service, error) {
	if found := social.Find(name); found != nil {
		return &Service{found.Name, found.Title, found.Login, found.Limit, found.Who, false}, nil
	}
	if found := social.FindLibrary(name); found != nil {
		return &Service{found.Name, found.Title, found.Login, found.Limit, found.Who, true}, nil
	}
	if found := advertising.Find(name); found != nil {
		return &Service{found.Name, found.Title, found.Login, found.Limit, found.Who, false}, nil
	}

	return nil, api.Fail(http.StatusUnprocessableEntity, api.ConnectorUnknown, "There is no service with this name.")
}

// Apps are what may be registered to publish, by the names that they are stored with.
func Apps() []*connector.OAuth {
	var logins []*connector.OAuth
	seen := map[string]bool{}
	add := func(login *connector.OAuth) {
		if !seen[login.App] {
			seen[login.App] = true
			logins = append(logins, login)
		}
	}
	for _, one := range social.All {
		add(one.Login)
	}
	for _, one := range social.Libraries {
		add(one.Login)
	}
	for _, one := range advertising.All {
		add(one.Login)
	}

	return logins
}

// Logins are the ones that the member may use: the networks for an administrator, and their own
// libraries. Nobody looks in the Drive of somebody else.
func Logins(ctx context.Context) *model.Builder[models.PostLogin] {
	var libraries []string
	for _, one := range social.Libraries {
		libraries = append(libraries, one.Name)
	}
	isAdmin := tenant.Role(ctx).Includes(models.Admin)

	return tenant.Query[models.PostLogin](ctx).WhereGroup(func(q *model.Builder[models.PostLogin]) *model.Builder[models.PostLogin] {
		q = q.WhereGroup(func(q *model.Builder[models.PostLogin]) *model.Builder[models.PostLogin] {
			return q.WhereIn("service", libraries).WhereEq("created_by", tenant.UserID(ctx))
		})
		if isAdmin {
			q = q.OrWhereGroup(func(q *model.Builder[models.PostLogin]) *model.Builder[models.PostLogin] {
				return q.WhereNotIn("service", libraries)
			})
		}

		return q
	})
}

func FindLogin(ctx context.Context, ulid string) (*models.PostLogin, error) {
	found, err := Logins(ctx).WhereEq("ulid", ulid).First(ctx)

	return &found, err
}

// Callback is where the networks send the browser back to.
func Callback(ctx context.Context) string {
	return services.From(ctx).Settings.StudioURL + "/posts/callback"
}

// kept is what a login has encrypted.
type kept struct {
	Access   string `json:"access,omitzero"`
	Refresh  string `json:"refresh,omitzero"`
	Verifier string `json:"verifier,omitzero"`
	Client   string `json:"client,omitzero"`
}

func session(ctx context.Context) *connector.Session {
	in := services.From(ctx)

	return &connector.Session{HTTP: in.Accounts.Files, Secrets: in.Accounts.Files, Fields: map[string]string{}, Bases: in.Accounts.Bases, Sleep: in.Accounts.Sleep, Site: in.Settings.StudioURL}
}

// mustManage is for who may decide where the organization publishes.
func mustManage(ctx context.Context, service *Service) error {
	if service.Library || tenant.Role(ctx).Includes(models.Admin) {
		return nil
	}

	return api.Fail(http.StatusForbidden, api.AuthForbidden, "Insufficient role.", map[string]models.Role{"requiredRole": models.Admin})
}

const coming = 15 * time.Minute

// Begin gives the address where the person signs in. With a login, it is the same one again.
func Begin(ctx context.Context, service *Service, again *models.PostLogin) (string, error) {
	if err := mustManage(ctx, service); err != nil {
		return "", err
	}
	app, _, err := connectors.AppOf(ctx, service.Login.App)
	if err != nil {
		return "", err
	}
	state, verifier := rand.Text()+rand.Text(), rand.Text()+rand.Text()
	sealed, err := seal(ctx, kept{Verifier: verifier, Client: app.ClientID})
	if err != nil {
		return "", err
	}
	handshake := &models.PostHandshake{UserID: tenant.UserID(ctx), StateHash: hashed(state), Service: service.Name, Secret: sealed, ExpiresAt: date.Now(ctx).Add(coming)}
	if again != nil {
		handshake.PostLoginID = &again.ID
	}
	if err := tenant.Create(ctx, handshake); err != nil {
		return "", err
	}

	return service.Login.Start(session(ctx), app, Callback(ctx), state, verifier), nil
}

func hashed(text string) string {
	sum := sha256.Sum256([]byte(text))

	return hex.EncodeToString(sum[:])
}

// Finish stores the login of who came back. The state works once, and only for the person and the
// organization that began.
func Finish(ctx context.Context, state, code string) (*models.PostLogin, error) {
	strange := api.Fail(http.StatusUnprocessableEntity, api.ConnectorLoginExpired, "Begin again: this sign-in is over, or was begun by somebody else.")
	mine := func() *model.Builder[models.PostHandshake] {
		return tenant.Query[models.PostHandshake](ctx).WhereEq("state_hash", hashed(state)).WhereEq("user_id", tenant.UserID(ctx))
	}
	handshake, err := mine().Where("expires_at", ">", date.Now(ctx)).First(ctx)
	if db.IsNotFound(err) {
		return nil, strange
	}
	if err != nil {
		return nil, err
	}
	// Whoever deletes it is who uses it.
	if count, err := mine().Delete(ctx); err != nil || count == 0 {
		return nil, errors.Join(err, strange)
	}
	service, err := ServiceOf(handshake.Service)
	if err != nil {
		return nil, err
	}
	if err := mustManage(ctx, service); err != nil {
		return nil, err
	}
	if code == "" {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ConnectorLoginRefused, "The service did not give access.")
	}
	var begun kept
	if err := unseal(ctx, handshake.Secret, &begun); err != nil {
		return nil, strange
	}
	app, _, err := connectors.AppOf(ctx, service.Login.App)
	if err != nil {
		return nil, err
	}
	if app.ClientID != begun.Client {
		return nil, strange
	}
	s := session(ctx)
	s.App, s.Prove = app.Fields, app.Prove
	now := date.Now(ctx)
	tokens, err := service.Login.Finish(ctx, s, app, Callback(ctx), code, begun.Verifier, now)
	if err != nil {
		return nil, connectors.Explain(err)
	}
	s.Token = tokens.Access
	identity, err := service.who(ctx, s)
	if err != nil {
		return nil, connectors.Explain(err)
	}
	sealed, err := seal(ctx, kept{Access: tokens.Access, Refresh: tokens.Refresh})
	if err != nil {
		return nil, err
	}

	return keepLogin(ctx, service, handshake.PostLoginID, identity, db.Values{
		"secret": sealed, "client_id": app.ClientID, "identity": nullable(short(identity.Name, 255)), "identity_ref": nullable(short(identity.ID, 255)), "status": models.ConnectionActive,
		"error": nil, "error_reason": nil, "access_until": known(tokens.Until), "renew_until": lasting(tokens), "renewed_at": now,
	})
}

// keepLogin writes on the login of the same person at the service, or on a new one.
func keepLogin(ctx context.Context, service *Service, again *int64, identity *connector.Identity, values db.Values) (*models.PostLogin, error) {
	query := Logins(ctx).WhereEq("service", service.Name)
	switch {
	case again != nil:
		query = query.WhereEq("id", *again)
	case service.Library && identity.ID == "": // one that does not say whose it is
	default:
		query = query.WhereEq("identity_ref", identity.ID).WhereNotNull("identity_ref")
	}
	login, err := query.First(ctx)
	if err != nil && (again != nil || !db.IsNotFound(err)) {
		return nil, err
	}
	// The profiles that go through it are of whoever signed in first.
	if again != nil && login.IdentityRef != nil && identity.ID != "" && *login.IdentityRef != identity.ID {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ConnectorOtherPerson, "This is another account of the service. Sign in with the one of this connection.",
			map[string]string{"identity": *login.Identity})
	}
	subject := audit.Subject{Kind: audit.Profile, Name: service.Title + " · " + identity.Name}

	return &login, audit.Change(ctx, models.PostLoginChanged, subject, audit.Details{"service": service.Name, "change": "connected"}, func(ctx context.Context) error {
		if login.ID == 0 {
			login = models.PostLogin{Service: service.Name, CreatedBy: tenant.Author(ctx), Secret: values["secret"].(string), ClientID: values["client_id"].(string), Status: models.ConnectionActive}
			if err := tenant.Create(ctx, &login); err != nil {
				return err
			}
		}

		return model.Update(ctx, &login, values)
	})
}

// enter gives the way into the service of a login. The profile is who its limits count.
func enter(ctx context.Context, login *models.PostLogin, profile string) (*connector.Session, *Service, error) {
	service, err := ServiceOf(login.Service)
	if err != nil {
		return nil, nil, err
	}
	var had kept
	if err := unseal(ctx, login.Secret, &had); err != nil {
		return nil, nil, &connector.Failure{Code: connector.Unauthorized, Reason: "unreadable"}
	}
	app, _, err := connectors.AppOf(ctx, service.Login.App)
	if err != nil {
		return nil, nil, err
	}
	s := session(ctx)
	s.App, s.Prove, s.Token = app.Fields, app.Prove, had.Access
	s.Renew = func(ctx context.Context) (string, error) { return renew(ctx, service, login, s.Token) }
	if login.AccessUntil != nil && login.AccessUntil.Before(date.Now(ctx).Add(2*time.Minute)) {
		if s.Token, err = renew(ctx, service, login, had.Access); err != nil {
			return nil, nil, err
		}
	}
	s.Wait = func(ctx context.Context) error {
		return connectors.Wait(ctx, s, service.limits, "posts:"+service.Name+":"+app.ClientID+":"+profile)
	}

	return s, service, nil
}

// renew gets another access. Only one does it at a time, because some services give a way to renew that
// works once.
func renew(ctx context.Context, service *Service, login *models.PostLogin, refused string) (string, error) {
	access := ""
	err := cache.Lock("posting.renew."+login.ULID, 2*time.Minute).BlockRun(ctx, time.Minute, func(ctx context.Context) error {
		now, err := tenant.Query[models.PostLogin](ctx).WhereEq("id", login.ID).First(ctx)
		if err != nil {
			return err
		}
		var had kept
		if err := unseal(ctx, now.Secret, &had); err != nil {
			return &connector.Failure{Code: connector.Unauthorized, Reason: "unreadable"}
		}
		if had.Access != refused && had.Access != "" {
			access, *login = had.Access, now

			return nil
		}
		app, _, err := connectors.AppOf(ctx, service.Login.App)
		if err != nil {
			return err
		}
		if now.ClientID != app.ClientID {
			return &connector.Failure{Code: connector.Unauthorized, Reason: "app_changed"}
		}
		tokens := &connector.Tokens{Access: had.Access, Refresh: had.Refresh}
		if now.RenewUntil != nil {
			tokens.RefreshUntil = *now.RenewUntil
		}
		if tokens, err = service.Login.Renew(ctx, session(ctx), app, tokens, date.Now(ctx)); err != nil {
			return err
		}
		sealed, err := seal(ctx, kept{Access: tokens.Access, Refresh: tokens.Refresh})
		if err != nil {
			return err
		}
		access, *login = tokens.Access, now

		// The one from before may not work any more, so nothing stops this.
		return model.Update(context.WithoutCancel(ctx), login, db.Values{
			"secret": sealed, "access_until": known(tokens.Until), "renewed_at": date.Now(ctx), "renew_until": lasting(tokens),
		})
	})

	return access, err
}

func known(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}

	return &at
}

func lasting(tokens *connector.Tokens) *time.Time {
	if tokens.Refresh == "" {
		return known(tokens.Until)
	}

	return known(tokens.RefreshUntil)
}

func nullable(text string) *string {
	if text == "" {
		return nil
	}

	return &text
}

func short(text string, most int) string {
	if letters := []rune(text); len(letters) > most {
		return string(letters[:most])
	}

	return text
}

// problem writes on a login that only a person can make it work again, and says it once.
func problem(ctx context.Context, login *models.PostLogin, err error) error {
	said := connector.FailureOf(err)
	if said == nil || said.Code != connector.Unauthorized {
		return nil
	}

	return needsPerson(ctx, login, models.ConnectionReconnect, said.Reason)
}

func needsPerson(ctx context.Context, login *models.PostLogin, status, reason string) error {
	count, err := tenant.Query[models.PostLogin](ctx).WhereEq("id", login.ID).Where("status", "<>", status).
		Update(ctx, db.Values{"status": status, "error": api.ConnectorUnauthorized, "error_reason": nullable(reason)})
	if err != nil || count == 0 {
		return err
	}
	login.Status = status
	slog.WarnContext(ctx, "An account that publishes needs somebody.", "login", login.ULID, "service", login.Service, "status", status, "reason", reason)
	service, err := ServiceOf(login.Service)
	if err != nil {
		return err
	}
	people, err := admins(ctx, login.CreatedBy)
	if err != nil {
		return err
	}
	brand, err := appearance.Mail(ctx, tenant.Organization(ctx), nil)
	if err != nil {
		return err
	}
	name := service.Title
	if login.Identity != nil {
		name += " · " + *login.Identity
	}
	var failed []error
	for i := range people {
		failed = append(failed, mails.PostAccountNeedsYou(ctx, brand, &people[i], tenant.Organization(ctx).Name, name, status == models.ConnectionExpiring, services.From(ctx).Settings.StudioURL))
	}

	return errors.Join(failed...)
}

// admins are who can do something about an account, and who else is given.
func admins(ctx context.Context, more ...*int64) ([]models.User, error) {
	members, err := tenant.People(ctx).WhereNull("deactivated_at").Get(ctx)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, member := range members {
		wanted := member.Role.Includes(models.Admin)
		for _, id := range more {
			wanted = wanted || id != nil && *id == member.UserID
		}
		if wanted {
			ids = append(ids, member.UserID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}

	return model.Query[models.User]().WhereIn("id", ids).Get(ctx)
}

// Disconnect forgets a login. The profiles that go through it go too, unless something waits to be
// published there or nobody knows what became of it.
func Disconnect(ctx context.Context, login *models.PostLogin) error {
	profiles, err := tenant.Query[models.PostProfile](ctx).WhereEq("post_login_id", login.ID).Pluck[int64](ctx, "id")
	if err != nil {
		return err
	}
	if err := notInUse(ctx, profiles); err != nil {
		return err
	}
	accounts, err := tenant.Query[models.AdAccount](ctx).WhereEq("post_login_id", login.ID).Pluck[int64](ctx, "id")
	if err != nil {
		return err
	}
	if err := AdsNotInUse(ctx, accounts); err != nil {
		return err
	}
	service, err := ServiceOf(login.Service)
	if err != nil {
		return err
	}
	var had kept
	if err := unseal(ctx, login.Secret, &had); err == nil {
		// A courtesy: the credential is forgotten here whatever the service says.
		if err := service.Login.Withdraw(ctx, session(ctx), login.ClientID, &connector.Tokens{Access: had.Access, Refresh: had.Refresh}); err != nil {
			slog.InfoContext(ctx, "A service was not told that a connection is over.", "login", login.ULID, "reason", err.Error())
		}
	}
	name := service.Title
	if login.Identity != nil {
		name += " · " + *login.Identity
	}

	return audit.Change(ctx, models.PostLoginChanged, audit.Subject{Kind: audit.Profile, Ref: login.ULID, Name: name}, audit.Details{"service": service.Name, "change": "disconnected"}, func(ctx context.Context) error {
		_, err := tenant.Query[models.PostLogin](ctx).WhereEq("id", login.ID).Delete(ctx)

		return err
	})
}

func notInUse(ctx context.Context, profiles []int64) error {
	if len(profiles) == 0 {
		return nil
	}
	count, err := tenant.Query[models.PostTarget](ctx).WhereIn("post_profile_id", profiles).
		WhereIn("status", []models.PostStatus{models.PostScheduled, models.PostPublishing, models.PostUnknown}).Count(ctx)
	if err != nil || count == 0 {
		return err
	}

	return api.Fail(http.StatusConflict, api.PostProfileInUse, "Posts wait to be published there, or somebody has to say what became of them.", map[string]int{"posts": count})
}

// AdsNotInUse refuses to take away ad accounts while a change is on its way, or nobody knows what became
// of it.
func AdsNotInUse(ctx context.Context, accounts []int64) error {
	if len(accounts) == 0 {
		return nil
	}
	count, err := tenant.Query[models.AdChange](ctx).WhereIn("ad_account_id", accounts).
		WhereIn("status", []models.AdStatus{models.AdWaiting, models.AdSending, models.AdIsUnknown}).Count(ctx)
	if err != nil || count == 0 {
		return err
	}

	return api.Fail(http.StatusConflict, api.AdAccountInUse, "Changes of the ads are on their way there, or somebody has to say what became of them.", map[string]int{"changes": count})
}

// keepAlive renews the logins that end if nobody uses them, and warns of the ones that only a person
// can renew.
func keepAlive(ctx context.Context, now time.Time) error {
	const warning = 7 * 24 * time.Hour

	ending, err := tenant.Unscoped[models.PostLogin]("each one is renewed in its organization").
		WhereIn("status", []string{models.ConnectionActive, models.ConnectionExpiring}).Where("renew_until", "<=", now.Add(90*24*time.Hour)).
		OrderBy("renew_until").Limit(1000).Get(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for i := range ending {
		login := &ending[i]
		ctx, err := within(ctx, login.OrganizationID)
		if err == nil {
			err = keepOneAlive(ctx, login, now, warning)
		}
		if err != nil && !db.IsNotFound(err) {
			failed = append(failed, err)
		}
	}

	return errors.Join(failed...)
}

func keepOneAlive(ctx context.Context, login *models.PostLogin, now time.Time, warning time.Duration) error {
	service, err := ServiceOf(login.Service)
	if err != nil {
		return nil // a service that is not there any more
	}
	left := login.RenewUntil.Sub(now)
	if left <= 0 {
		return needsPerson(ctx, login, models.ConnectionReconnect, "ended")
	}
	began := login.CreatedAt
	if login.RenewedAt != nil {
		began = *login.RenewedAt
	}
	var had kept
	if err := unseal(ctx, login.Secret, &had); err != nil {
		return needsPerson(ctx, login, models.ConnectionReconnect, "unreadable")
	}
	if had.Refresh != "" || service.Login.Longer != nil {
		if left > login.RenewUntil.Sub(began)/2 {
			return nil
		}
		ends := *login.RenewUntil
		_, err := renew(ctx, service, login, had.Access)
		if connector.Is(err, connector.Unauthorized) {
			return problem(ctx, login, err)
		}
		if err == nil && (login.RenewUntil == nil || login.RenewUntil.After(ends)) {
			return model.Update(ctx, login, db.Values{"status": models.ConnectionActive, "error": nil, "error_reason": nil})
		}
	}
	if left <= warning {
		return needsPerson(ctx, login, models.ConnectionExpiring, "")
	}

	return nil
}

// within works in the organization, without being anybody.
func within(ctx context.Context, organization int64) (context.Context, error) {
	found, err := model.Query[models.Organization]().WhereEq("id", organization).WhereNull("deleted_at").First(ctx)
	if err != nil {
		return nil, err
	}

	return tenant.WithMembership(ctx, &models.Membership{OrganizationID: found.ID, Organization: &found, Role: models.Admin}), nil
}

// StateOf is what the studio knows of an app that publishes.
func StateOf(ctx context.Context, login *connector.OAuth) (*connectors.AppState, error) {
	state, err := connectors.StateOf(ctx, login)
	if err != nil {
		return nil, err
	}
	state.Callback = Callback(ctx)
	var through []string
	for _, one := range social.All {
		if one.Login.App == login.App {
			through = append(through, one.Name)
		}
	}
	for _, one := range social.Libraries {
		if one.Login.App == login.App {
			through = append(through, one.Name)
		}
	}
	for _, one := range advertising.All {
		if one.Login.App == login.App {
			through = append(through, one.Name)
		}
	}
	count, err := tenant.Query[models.PostLogin](ctx).WhereIn("service", through).Count(ctx)
	state.Connections = int(count)

	return state, err
}
