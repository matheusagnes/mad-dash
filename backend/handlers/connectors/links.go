package connectors

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/connectors"
	"app/customers"
	"app/engine/connector"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

type link struct {
	ULID       string   `json:"ulid"`
	Name       string   `json:"name"`
	ExternalID string   `json:"externalId"`
	Connectors []string `json:"connectors"`
	Hours      int      `json:"hours"`
	ReturnURL  *string  `json:"returnUrl"`
	ExpiresAt  *string  `json:"expiresAt"`
	CreatedAt  *string  `json:"createdAt"`
}

func shownLink(l *models.ConnectorLink) link {
	return link{l.ULID, l.Name, l.ExternalID, l.Connectors.V, l.EveryHours, l.ReturnURL, api.Time(&l.ExpiresAt), api.Time(&l.CreatedAt)}
}

// madeLink is only given when the link was just made.
type madeLink struct {
	link
	URL string `json:"url"`
}

// IndexLinks lists the links that still work. Their addresses are not kept.
func IndexLinks(r *web.Request) *web.Response {
	found, err := tenant.Query[models.ConnectorLink](r).Where("expires_at", ">", date.Now(r)).OrderByDesc("id").Limit(200).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]link, len(found))
	for i := range found {
		shown[i] = shownLink(&found[i])
	}

	return api.OK(shown)
}

// StoreLink makes an address where a customer of another system connects their own accounts,
// without an account here. It is the only answer with the address.
func StoreLink(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "required|string|max:120"),
		input.F("externalId", "required|string|max:120"),
		input.F("connectors", "required|list|min:1|max:50"),
		input.F("connectors.*", "required|string|distinct|max:40"),
		input.F(customers.Field, "sometimes|nullable|string|max:26"),
		input.F("hours", "sometimes|integer"),
		input.F("returnUrl", "sometimes|nullable|string|max:2000"),
		input.F("expiresInHours", "sometimes|integer|min:1|max:168"),
	)
	if err != nil {
		return web.Fail(err)
	}
	made := &models.ConnectorLink{
		Name: data.String("name"), ExternalID: data.String("externalId"), Connectors: db.NewJSON(data.Strings("connectors")), EveryHours: 24, CreatedBy: tenant.UserID(r),
	}
	if hours := data.IntOrNil("hours"); hours != nil {
		made.EveryHours = int(*hours)
	}
	if !slices.Contains(connectors.Rhythms, made.EveryHours) {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "Accounts are read every 1, 3, 6, 12 or 24 hours.", map[string][]string{"hours": {"in"}}))
	}
	lasts := 24 * time.Hour
	if hours := data.IntOrNil("expiresInHours"); hours != nil {
		lasts = min(time.Duration(*hours)*time.Hour, connectors.LongestLink)
	}
	made.ExpiresAt = date.Now(r).Add(lasts)
	if back := data.String("returnUrl"); back != "" {
		to, err := url.Parse(back)
		if err != nil || to.Scheme != "https" || to.Host == "" || to.User != nil {
			return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The address to go back to needs https.", map[string][]string{"returnUrl": {"url"}}))
		}
		made.ReturnURL = new(to.String())
	}
	if made.CustomerID, err = customers.Chosen(r, data, nil, true); err != nil {
		return web.Fail(err)
	}
	address := ""
	err = audit.Change(r, models.KeyCreated, audit.Subject{Kind: audit.Key, Name: made.Name}, audit.Details{"type": "connect_link", "connectors": made.Connectors.V},
		func(ctx context.Context) (err error) {
			address, err = connectors.MakeLink(ctx, made)

			return err
		})
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(madeLink{shownLink(made), address})
}

// DestroyLink closes a link. The accounts that were connected with it stay.
func DestroyLink(r *web.Request) *web.Response {
	found, err := tenant.Query[models.ConnectorLink](r).WhereEq("ulid", r.PathValue("link")).Where("expires_at", ">", date.Now(r)).First(r)
	if err != nil {
		return web.Fail(err)
	}
	err = audit.Change(r, models.KeyRevoked, audit.Subject{Kind: audit.Key, Name: found.Name}, audit.Details{"type": "connect_link"}, func(ctx context.Context) error {
		return connectors.CloseLink(ctx, &found)
	})
	if err != nil {
		return web.Fail(err)
	}
	if err := connectors.Release(r, &found); err != nil {
		slog.WarnContext(r, "The connections of a closed link are left for the daily work.", "error", err)
	}

	return web.NoContent()
}

// invited is what somebody with a link sees.
type invited struct {
	Organization string    `json:"organization"` // who will read the accounts
	Name         string    `json:"name"`
	Services     []offered `json:"services"`
	Connected    []joined  `json:"connected"`
	ReturnURL    *string   `json:"returnUrl"`
	ExpiresAt    *string   `json:"expiresAt"`
}

type joined struct {
	Connector string `json:"connector"`
	Name      string `json:"name"`
}

func ShowInvited(r *web.Request) *web.Response {
	of := connectors.LinkOf(r)
	var chosen []connector.Connector
	for _, name := range of.Connectors.V {
		if service := connector.Find(name); service != nil {
			chosen = append(chosen, service)
		}
	}
	services, err := offer(r, chosen)
	if err != nil {
		return web.Fail(err)
	}
	shown := invited{tenant.Organization(r).Name, of.Name, services, []joined{}, of.ReturnURL, api.Time(&of.ExpiresAt)}
	// Only what came through this link: whoever has it may not be who had another one.
	accounts, err := tenant.Query[models.ConnectorAccount](r).WhereIn("connector_connection_id", connectors.ThroughLink(r, of).Select("id")).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	for _, account := range accounts {
		shown.Connected = append(shown.Connected, joined{account.Connector, account.Name})
	}

	return api.OK(shown)
}

// way is a connection for who made it with a link.
type way struct {
	ULID      string  `json:"ulid"`
	Connector string  `json:"connector"`
	Identity  *string `json:"identity"`
}

func throughLink(r *web.Request, more ...input.Field) (*models.ConnectorLink, connector.Connector, input.Data, error) {
	of := connectors.LinkOf(r)
	service, data, err := begin(r, more...)
	if err == nil {
		service, err = connectors.ServiceOf(of, data.String("connector"))
	}
	if err == nil {
		err = connectors.HasRoom(r, of)
	}

	return of, service, data, err
}

func StoreInvited(r *web.Request) *web.Response {
	of, service, data, err := throughLink(r)
	if err != nil {
		return web.Fail(err)
	}
	connection, err := connectors.Connect(r, of, service, of.Name+" · "+service.Spec().Title, typed(data, service.Spec()))
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(way{connection.ULID, connection.Connector, connection.Identity})
}

func StartInvited(r *web.Request) *web.Response {
	of, service, data, err := throughLink(r)
	if err != nil {
		return web.Fail(err)
	}
	address, err := connectors.Begin(r, of, service, nil, of.Name+" · "+service.Spec().Title, typed(data, service.Spec()))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(map[string]string{"url": address})
}

func FinishInvited(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("state", "required|string|max:200"), input.F("code", "sometimes|nullable|string|max:4000"))
	if err != nil {
		return web.Fail(err)
	}
	connection, err := connectors.Finish(r, connectors.LinkOf(r), data.String("state"), data.String("code"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(way{connection.ULID, connection.Connector, connection.Identity})
}

func AvailableInvited(r *web.Request) *web.Response {
	connection, err := connectors.ThroughLink(r, connectors.LinkOf(r)).WhereEq("ulid", r.PathValue("connection")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := connectors.Available(r, &connection)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shownAccounts(found))
}

func AddInvited(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	checked, err := data.Validate(r,
		input.F("connection", "required|string|max:26"),
		input.F("accounts", "required|list|min:1|max:50"),
		input.F("accounts.*", "array"),
		input.F("accounts.*.reference", "required|string|max:255"),
	)
	if err != nil {
		return web.Fail(err)
	}
	of := connectors.LinkOf(r)
	connection, err := connectors.ThroughLink(r, of).WhereEq("ulid", checked.String("connection")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	var chosen []connectors.Chosen
	list, _ := data.Get("accounts")
	for i := range list.([]any) {
		at := fmt.Sprintf("accounts.%d.", i)
		chosen = append(chosen, connectors.Chosen{Reference: checked.String(at + "reference"), Options: options(data, at+"options")})
	}
	if err := connectors.AddThrough(r, of, &connection, chosen); err != nil {
		return web.Fail(err)
	}

	return ShowInvited(r)
}

func isDay(text string) bool {
	_, err := time.Parse(time.DateOnly, text)

	return err == nil
}

// Rows gives the rows of a table of an account, some at a time.
func Rows(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("from", "sometimes|nullable|string", input.Matching(isDay)),
		input.F("to", "sometimes|nullable|string", input.Matching(isDay)),
		input.F("after", "sometimes|nullable|integer|min:0"),
		input.F("limit", "sometimes|integer|min:1|max:5000"),
	)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	account, err := connectors.FindAccount(r, may, r.PathValue("account"))
	if err != nil {
		return web.Fail(err)
	}
	slice := connectors.Slice{From: data.String("from"), To: data.String("to"), Limit: 1000}
	if after := data.IntOrNil("after"); after != nil {
		slice.After = *after
	}
	if limit := data.IntOrNil("limit"); limit != nil {
		slice.Limit = int(*limit)
	}
	found, err := connectors.RowsOf(r, account, r.PathValue("table"), slice)
	if err != nil {
		return web.Fail(err)
	}
	type meta struct {
		// Next goes in "after" for the next rows, and is null at the end.
		Next *string `json:"next"`
		// SyncedAt is of the reading that the rows are of. When it is another one, begin again.
		SyncedAt *string `json:"syncedAt"`
	}
	about := meta{SyncedAt: api.Time(found.SyncedAt)}
	if found.Next > 0 {
		about.Next = new(strconv.FormatInt(found.Next, 10))
	}

	return api.WithMeta(struct {
		Columns []connectors.RowColumn `json:"columns"`
		Rows    [][]any                `json:"rows"`
	}{found.Columns, found.Rows}, about)
}
