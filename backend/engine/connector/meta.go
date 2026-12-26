package connector

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/ordered"
)

const (
	metaVersion = "v27.0"
	graph       = "https://graph.facebook.com/" + metaVersion
	metaToken   = graph + "/oauth/access_token"
	// The days of a page and of a profile are the ones of the offices of Meta.
	metaZone = "America/Los_Angeles"
)

// meta is the login of every service of the company. There is no way to renew: a token of two
// hours is traded for one of two months, and that one for another before it ends.
func meta(scopes ...string) *OAuth {
	return &OAuth{
		App: "meta", Authorize: "https://www.facebook.com/" + metaVersion + "/dialog/oauth", Token: metaToken,
		Scopes: scopes, Separator: ",",
		Longer: func(ctx context.Context, s *Session, app *App, token string, now time.Time) (*Tokens, error) {
			plainly := *s
			plainly.Renew, plainly.Wait = nil, nil
			answer, err := plainly.Ask(ctx, &Call{URL: s.Base(metaToken), Judge: judgeMeta, Form: url.Values{
				"grant_type": {"fb_exchange_token"}, "client_id": {app.ClientID}, "client_secret": {app.ClientSecret}, "fb_exchange_token": {token},
			}})
			if err != nil {
				return nil, err
			}

			return TokensFrom(answer, 0, now)
		},
	}
}

// judgeMeta reads the number of the error: the status is 400 for nearly all of them.
// https://developers.facebook.com/docs/graph-api/guides/error-handling
func judgeMeta(answer *Answer) error {
	if answer.Status < 300 {
		return nil
	}
	decoded, _ := ordered.Decode(answer.Body)
	code, err := strconv.Atoi(plain(At(decoded, "error.code")))
	if err != nil {
		return judge(answer)
	}
	failure := &Failure{Code: Rejected, Status: answer.Status, Reason: strconv.Itoa(code)}
	switch {
	case code == 190, code == 102:
		failure.Code = Unauthorized
	case code == 10, code >= 200 && code < 300:
		failure.Code = Forbidden
	case slices.Contains([]int{4, 17, 32, 613}, code), code >= 80000 && code <= 80014:
		failure.Code, failure.After = Limited, waitOfMeta(answer.Header)
	case code == 1, code == 2:
		failure.Code = Unavailable
	case plain(At(decoded, "error.error_subcode")) == "1487534":
		failure.Code = TooLarge // too much was asked for at once
	}

	return failure
}

// waitOfMeta is how many minutes the account has to rest. Trying before makes it longer.
func waitOfMeta(header http.Header) time.Duration {
	wait := time.Minute
	decoded, _ := ordered.Decode([]byte(header.Get("X-Business-Use-Case-Usage")))
	for _, uses := range ordered.Entries(decoded) {
		list, _ := List(uses, "")
		for _, use := range list {
			if minutes, err := strconv.ParseFloat(plain(At(use, "estimated_time_to_regain_access")), 64); err == nil {
				wait = max(wait, time.Duration(minutes*float64(time.Minute)))
			}
		}
	}

	return min(wait, 24*time.Hour)
}

// metaCall asks with the token of the person, or with the one of a page.
func metaCall(s *Session, path, token string, query url.Values) *Call {
	return &Call{URL: s.Base(graph) + path, Query: query, Judge: judgeMeta, Sign: func(r *http.Request) {
		token := token
		if token == "" {
			token = s.Token
		}
		r.Header.Set("Authorization", "Bearer "+token)
		if s.Prove != nil {
			query := r.URL.Query()
			query.Set("appsecret_proof", s.Prove(token))
			r.URL.RawQuery = query.Encode()
		}
	}}
}

// eachOfMeta gives the records of every page. The address of the next one has the token in it,
// so only its cursor is used.
func eachOfMeta(ctx context.Context, s *Session, call *Call, each func([]any) error) error {
	_, err := s.Each(ctx, call, "data", Paging{Kind: ByCursor, Param: "after", Next: "paging.cursors.after"}, "", func(page any, records []any) (bool, error) {
		return At(page, "paging.next") != nil, each(records)
	})

	return err
}

// metaIdentity also looks at what the person let the app read: they can say no to a part.
func metaIdentity(ctx context.Context, s *Session, scopes []string) (*Identity, error) {
	me, err := s.Ask(ctx, metaCall(s, "/me", "", url.Values{"fields": {"id,name"}}))
	if err != nil {
		return nil, err
	}
	granted := map[string]bool{}
	err = eachOfMeta(ctx, s, metaCall(s, "/me/permissions", "", nil), func(records []any) error {
		for _, one := range records {
			granted[plain(At(one, "permission"))] = plain(At(one, "status")) == "granted"
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, scope := range scopes {
		if !granted[scope] {
			return nil, fail(Forbidden, "scope")
		}
	}

	return &Identity{ID: plain(At(me, "id")), Name: plain(At(me, "name"))}, nil
}

// metrics asks for the numbers of a page, a profile or a post. The network takes metrics away
// now and then, and then refuses everything that was asked for with them: what it still has is
// found by asking for each one alone, and the others are empty from there on, and not zero.
type metrics struct {
	s     *Session
	token string
	// at makes the request, for a network that has them somewhere else.
	at   func(id string, query url.Values) *Call
	gone map[string]bool
}

func (m *metrics) of(ctx context.Context, id string, names []string, query url.Values) ([]any, error) {
	at := m.at
	if at == nil {
		at = func(id string, query url.Values) *Call { return metaCall(m.s, "/"+id+"/insights", m.token, query) }
	}
	ask := func(names ...string) ([]any, error) {
		query := maps.Clone(query)
		query.Set("metric", strings.Join(names, ","))
		answer, err := m.s.Ask(ctx, at(id, query))
		if err != nil {
			return nil, err
		}
		found, ok := List(answer, "data")
		if !ok {
			return nil, fail(Unexpected, "records")
		}

		return found, nil
	}
	// What one kind of post does not have, another may.
	kind := strings.Join(names, ",") + ":"
	names = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return m.gone[kind+name] })
	if len(names) == 0 {
		return nil, nil
	}
	found, err := ask(names...)
	if !invalidOfMeta(err) {
		return found, err
	}
	var gone []string
	for _, name := range names {
		one, err := ask(name)
		if invalidOfMeta(err) {
			gone = append(gone, name)

			continue
		}
		if err != nil {
			return nil, err
		}
		found = append(found, one...)
	}
	// When all are refused, it is about the thing, and not about the metrics.
	if len(gone) < len(names) {
		for _, name := range gone {
			m.gone[kind+name] = true
		}
	}

	return found, nil
}

func invalidOfMeta(err error) bool {
	failure, ok := err.(*Failure)

	return ok && failure.Code == Rejected && failure.Reason == "100"
}

// amount is a number, or the sum of the parts that it comes in.
func amount(value any) any {
	if !isRecord(value) {
		return value
	}
	sum := 0.0
	for _, part := range entriesOf(value) {
		if n, ok := Cast(part, Number, time.UTC); ok && n != nil {
			sum += n.(float64)
		}
	}

	return sum
}

// metaDay is the day that a value is about. It comes with the moment when the day ended.
func metaDay(end any) string {
	zone := (&Account{Timezone: metaZone}).Zone()
	at, ok := ParseMoment(plain(end), zone)
	if !ok {
		return ""
	}

	return Day(at.In(zone).Add(-time.Hour))
}

// metaAds reads the campaigns of an ad account.
type metaAds struct{}

// What the person chooses about how the purchases and the leads are counted.
const (
	asAccount   = "account"
	sevenClick  = "7d_click"
	oneClick    = "1d_click"
	sevenAndOne = "7d_click_1d_view"
)

func (metaAds) Spec() *Spec {
	return &Spec{
		Name: "meta_ads", Title: "Meta Ads", Category: Ads, Version: metaVersion,
		Docs:    "https://developers.facebook.com/docs/marketing-api/reference/ad-account/insights/",
		Auth:    Auth{OAuth: meta("ads_read")},
		Options: []Field{{Name: "attribution", Choices: []string{asAccount, sevenClick, oneClick, sevenAndOne}, Default: asAccount}},
		Limits:  []Limit{{Requests: 60, Per: time.Minute}}, Hours: 1,
	}
}

func (a metaAds) Check(ctx context.Context, s *Session) (*Identity, error) {
	return metaIdentity(ctx, s, a.Spec().Auth.OAuth.Scopes)
}

func (metaAds) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	var accounts []Account
	call := metaCall(s, "/me/adaccounts", "", url.Values{"fields": {"account_id,name,currency,timezone_name"}, "limit": {"200"}})
	err := eachOfMeta(ctx, s, call, func(records []any) error {
		for _, one := range records {
			accounts = append(accounts, Account{
				ID: plain(At(one, "account_id")), Name: plain(At(one, "name")), Currency: plain(At(one, "currency")), Timezone: plain(At(one, "timezone_name")),
			})
		}

		return nil
	})

	return accounts, err
}

// The numbers that are one of the actions that people took after an ad.
const inActions, inValues = "actions:", "action_values:"

func (metaAds) Tables(*Account) ([]Table, error) {
	text := func(name, from string) Column { return Column{Name: name, Type: Text, From: from} }
	count := func(name, from string) Column { return Column{Name: name, Type: Integer, From: from} }
	day := Column{Name: "date", Type: Date, From: "date_start"}
	campaign := []Column{text("campaign_id", ""), text("campaign", "campaign_name")}
	numbers := []Column{
		{Name: "spend", Type: Number, Money: true}, count("impressions", ""), count("clicks", ""), count("link_clicks", "inline_link_clicks"),
		count("landing_page_views", inActions+"landing_page_view"), count("leads", inActions+"lead"), count("purchases", inActions+"omni_purchase"),
		{Name: "purchase_value", Type: Number, Money: true, From: inValues + "omni_purchase"},
	}
	// The people of two rows may be the same, so what counts them is only where it is whole.
	people := []Column{count("reach", ""), {Name: "frequency", Type: Number}}
	daily := func(name string, key []string, columns ...[]Column) Table {
		return Table{
			Name: name, Mode: Window, Date: "date", Key: append([]string{"date"}, key...), Columns: slices.Concat(append([][]Column{{day}}, columns...)...),
			Again: 28, History: 395, Part: 7, Settles: 1,
		}
	}

	return []Table{
		daily("performance", []string{"ad_id"}, campaign, []Column{
			text("ad_group_id", "adset_id"), text("ad_group", "adset_name"), text("ad_id", ""), text("ad", "ad_name"), text("objective", ""),
		}, numbers, people),
		daily("totals", nil, numbers, people),
		daily("placements", []string{"campaign_id", "platform"}, campaign, []Column{text("platform", "publisher_platform")}, numbers),
		daily("audience", []string{"campaign_id", "age", "gender"}, campaign, []Column{text("age", ""), text("gender", "")}, numbers),
		{Name: "campaigns", Mode: Whole, Key: []string{"campaign_id"}, Columns: []Column{
			text("campaign_id", "id"), text("campaign", "name"), text("status", "effective_status"), text("objective", ""),
		}},
	}, nil
}

func (a metaAds) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	if r.Table.Name == "campaigns" {
		call := metaCall(s, "/act_"+r.Account.ID+"/campaigns", "", url.Values{"fields": {"id,name,effective_status,objective"}, "limit": {"200"}})
		err := eachOfMeta(ctx, s, call, func(records []any) error { return mapper.each(records, row) })

		return &Next{Missing: mapper.Missing()}, err
	}
	fields := metaFields(r.Columns)
	records, err := a.insights(ctx, s, r, fields, r.Since, r.Until)
	if invalidOfMeta(err) {
		// The network took a number away. The others are still good.
		if fields, err = a.still(ctx, s, r, fields); err == nil {
			records, err = a.insights(ctx, s, r, fields, r.Since, r.Until)
		}
	}
	if err != nil {
		return nil, err
	}
	window := "value"
	if chosen := r.Account.Option("attribution"); chosen == sevenClick || chosen == oneClick {
		window = chosen
	}
	for _, record := range records {
		cells, err := mapper.RowOf(func(c Column) any {
			switch {
			case !slices.Contains(fields, fieldOf(c)) && !slices.Contains(everyRow, fieldOf(c)):
				return nil
			case strings.HasPrefix(c.From, inActions):
				return actionOf(record, "actions", strings.TrimPrefix(c.From, inActions), window)
			case strings.HasPrefix(c.From, inValues):
				return actionOf(record, "action_values", strings.TrimPrefix(c.From, inValues), window)
			case c.From != "":
				return At(record, c.From)
			}

			return At(record, c.Name)
		})
		if err == nil {
			err = row(cells)
		}
		if err != nil {
			return nil, err
		}
	}

	return &Next{Missing: mapper.Missing()}, nil
}

// actionOf is zero when nobody did it: the network leaves out what did not happen.
func actionOf(record any, list, kind, window string) any {
	actions, _ := List(record, list)
	for _, action := range actions {
		if plain(At(action, "action_type")) == kind {
			if value := At(action, window); value != nil {
				return value
			}
		}
	}

	return int64(0)
}

// everyRow has what comes without asking.
var everyRow = []string{"publisher_platform", "age", "gender", "date_start"}

func fieldOf(column Column) string {
	name, _, _ := strings.Cut(cmp.Or(column.From, column.Name), ":")

	return name
}

func metaFields(columns []Column) []string {
	var fields []string
	for _, column := range columns {
		if name := fieldOf(column); !slices.Contains(everyRow, name) && !slices.Contains(fields, name) {
			fields = append(fields, name)
		}
	}

	return fields
}

// still are the fields that the network accepts, each one asked for alone.
func (a metaAds) still(ctx context.Context, s *Session, r *Request, fields []string) ([]string, error) {
	return accepted(fields, func(field string) error {
		_, err := a.insights(ctx, s, r, []string{field}, r.Until.AddDate(0, 0, -1), r.Until)

		return err
	}, invalidOfMeta)
}

// insights keeps the rows of a period until it has them all: when it is too much for one
// question, the network says so in the middle, and it is asked in two.
func (a metaAds) insights(ctx context.Context, s *Session, r *Request, fields []string, since, until time.Time) ([]any, error) {
	period, err := json.Marshal(map[string]string{"since": Day(since), "until": Day(until.AddDate(0, 0, -1))}, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	query := url.Values{"time_range": {string(period)}, "time_increment": {"1"}, "limit": {"500"}, "fields": {strings.Join(fields, ",")}}
	switch r.Table.Name {
	case "performance":
		query.Set("level", "ad")
	case "totals":
		query.Set("level", "account")
	case "placements":
		query.Set("level", "campaign")
		query.Set("breakdowns", "publisher_platform")
	case "audience":
		query.Set("level", "campaign")
		query.Set("breakdowns", "age,gender")
	}
	switch chosen := r.Account.Option("attribution"); chosen {
	case sevenClick, oneClick:
		query.Set("action_attribution_windows", `["`+chosen+`"]`)
	case sevenAndOne:
		query.Set("action_attribution_windows", `["7d_click","1d_view"]`)
	default:
		query.Set("use_unified_attribution_setting", "true")
	}
	var found []any
	err = eachOfMeta(ctx, s, metaCall(s, "/act_"+r.Account.ID+"/insights", "", query), func(records []any) error {
		found = append(found, records...)

		return nil
	})
	days := int(until.Sub(since) / (24 * time.Hour))
	if !Is(err, TooLarge) || days < 2 {
		return found, err
	}
	middle := since.AddDate(0, 0, days/2)
	first, err := a.insights(ctx, s, r, fields, since, middle)
	if err != nil {
		return nil, err
	}
	second, err := a.insights(ctx, s, r, fields, middle, until)

	return append(first, second...), err
}
