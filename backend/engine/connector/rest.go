package connector

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// rest reads any API that answers with JSON. The person says where the records are.
type rest struct{}

func (rest) Spec() *Spec {
	return &Spec{
		Name: "rest", Title: "API (JSON)", Category: Files, Docs: "https://www.rfc-editor.org/rfc/rfc9110",
		Auth: Auth{Fields: keyed()}, Hours: 1,
		Limits: []Limit{{Requests: 300, Per: time.Minute}},
	}
}

// The ways to send a key.
const (
	NoKey     = "none"
	BearerKey = "bearer"
	HeaderKey = "header"
	QueryKey  = "query"
	BasicKey  = "basic"
)

// keyed are the fields of a connection to an address that the person has.
func keyed() []Field {
	return []Field{
		{Name: "url", Address: true, Required: true},
		{Name: "auth", Choices: []string{NoKey, BearerKey, HeaderKey, QueryKey, BasicKey}, Default: NoKey},
		{Name: "keyName"}, // of the header or of the parameter
		{Name: "username"},
		{Name: "key", Secret: true},
	}
}

// signed puts the key where the person said. It is nil without one.
func signed(s *Session) func(*http.Request) {
	key := s.Fields["key"]
	if auth := s.Fields["auth"]; auth == "" || auth == NoKey {
		return nil
	}

	return func(r *http.Request) {
		switch s.Fields["auth"] {
		case BearerKey:
			r.Header.Set("Authorization", "Bearer "+key)
		case HeaderKey:
			r.Header.Set(s.Fields["keyName"], key)
		case QueryKey:
			query := r.URL.Query()
			query.Set(s.Fields["keyName"], key)
			r.URL.RawQuery = query.Encode()
		case BasicKey:
			r.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(s.Fields["username"]+":"+key)))
		}
	}
}

// Valid tells whether the fields of a connection can be used together.
func Valid(spec *Spec, fields map[string]string) string {
	for _, field := range spec.Auth.Fields {
		value := fields[field.Name]
		switch {
		case field.Required && strings.TrimSpace(value) == "":
			return field.Name
		case value != "" && field.Choices != nil && !slices.Contains(field.Choices, value):
			return field.Name
		case value != "" && field.Address:
			address, err := url.Parse(value)
			if err != nil || address.Host == "" || address.User != nil || !slices.Contains(field.schemes(), address.Scheme) {
				return field.Name
			}
		case strings.ContainsAny(value, "\r\n\x00") && !field.Long:
			return field.Name
		}
	}
	switch fields["auth"] {
	case HeaderKey, QueryKey:
		if !headerName(fields["keyName"]) {
			return "keyName"
		}
	}
	if auth := fields["auth"]; auth != "" && auth != NoKey && auth != SSHKey && fields["key"] == "" {
		return "key"
	}

	return wrongAccess(fields)
}

func (f *Field) schemes() []string {
	if f.Schemes == nil {
		return []string{"https", "http"}
	}

	return f.Schemes
}

func headerName(name string) bool {
	return name != "" && len(name) < 100 && strings.Trim(name, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") == ""
}

func (rest) Check(ctx context.Context, s *Session) (*Identity, error) {
	address, err := url.Parse(s.Fields["url"])
	if err != nil {
		return nil, fail(Refused, "address")
	}
	// The address alone may be nothing, which is an answer too.
	_, err = s.Do(ctx, &Call{URL: address.String(), Sign: signed(s)})
	if err != nil && !Is(err, Missing, Rejected) {
		return nil, err
	}

	return &Identity{Name: address.Hostname()}, nil
}

func (rest) Accounts(context.Context, *Session) ([]Account, error) { return nil, nil }

func (rest) Tables(account *Account) ([]Table, error) {
	columns, err := columnsOf(account.Options)
	if err != nil {
		return nil, err
	}
	table := Table{Name: account.Option("table"), Mode: Whole, Columns: columns}
	if keys, ok := account.Options["key"].([]any); ok {
		for _, key := range keys {
			if table.Column(plain(key)) == nil {
				return nil, fail(Rejected, "key")
			}
			table.Key = append(table.Key, plain(key))
		}
	}
	if since := account.Option("sinceParam"); since != "" {
		if len(table.Key) == 0 {
			return nil, fail(Rejected, "key")
		}
		if table.Column(ReadAt) != nil {
			return nil, fail(Rejected, "columns."+ReadAt)
		}
		table.Mode = Changed
	}

	return []Table{table}, nil
}

// call is the request for the first page.
func (rest) call(s *Session, options map[string]any) (*Call, Paging, error) {
	home, err := url.Parse(strings.TrimRight(s.Fields["url"], "/"))
	if err != nil {
		return nil, Paging{}, fail(Refused, "address")
	}
	call := &Call{URL: home.String(), Query: url.Values{}, Sign: signed(s)}
	if path := strings.TrimSpace(plain(options["path"])); path != "" {
		// Another host would get the key.
		to, err := url.Parse(call.URL + "/" + strings.TrimLeft(path, "/"))
		if err != nil || to.Host != home.Host || to.Scheme != home.Scheme || strings.Contains(path, "..") {
			return nil, Paging{}, fail(Rejected, "path")
		}
		call.URL = to.String()
	}
	parameters, _ := options["query"].([]any)
	for _, parameter := range parameters {
		if name := plain(option(parameter, "name")); name != "" {
			call.Query.Add(name, plain(option(parameter, "value")))
		}
	}
	chosen := func(name string) string { return plain(option(options["paging"], name)) }
	paging := Paging{Kind: chosen("kind"), Param: chosen("param"), Next: chosen("next"), More: chosen("more"), First: 1}
	if chosen("first") == "0" {
		paging.First = 0
	}
	switch paging.Kind {
	case "", OnePage:
		paging.Kind = OnePage
	case ByPage, ByOffset:
		if paging.Param == "" {
			return nil, paging, fail(Rejected, "paging.param")
		}
	case ByCursor:
		if paging.Param == "" || paging.Next == "" {
			return nil, paging, fail(Rejected, "paging.next")
		}
	case ByLink:
	default:
		return nil, paging, fail(Rejected, "paging.kind")
	}

	return call, paging, nil
}

func (c rest) Explore(ctx context.Context, s *Session, options map[string]any) (*Preview, error) {
	const enough = 200

	call, paging, err := c.call(s, options)
	if err != nil {
		return nil, err
	}
	where := plain(options["records"])
	var records []any
	_, err = s.Each(ctx, call, where, paging, "", func(_ any, more []any) (bool, error) {
		records = append(records, more...)

		return len(records) < enough && paging.Kind != OnePage, nil
	})
	if err != nil {
		return nil, err
	}
	preview := previewOf(records[:min(len(records), enough)])
	if where == "" && len(records) == 1 {
		preview.Places = listsIn(records[0], "", 0)
	}

	return preview, nil
}

// listsIn finds where the records may be, for who did not say.
func listsIn(value any, prefix string, depth int) []string {
	found := []string{}
	if depth == 3 {
		return found
	}
	for name, inside := range entriesOf(value) {
		path := name
		if prefix != "" {
			path = prefix + "." + name
		}
		if list, ok := inside.([]any); ok && len(list) > 0 && isRecord(list[0]) {
			found = append(found, path)
		} else if isRecord(inside) {
			found = append(found, listsIn(inside, path, depth+1)...)
		}
	}

	return found
}

func (c rest) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	call, paging, err := c.call(s, r.Account.Options)
	if err != nil {
		return nil, err
	}
	if parameter := r.Account.Option("sinceParam"); parameter != "" && !r.Since.IsZero() {
		written := r.Since.UTC().Format(time.RFC3339)
		if r.Account.Option("sinceFormat") == "date" {
			written = Day(r.Since)
		}
		call.Query.Set(parameter, written)
	}
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	pages := 0
	next, err := s.Each(ctx, call, plain(r.Account.Options["records"]), paging, r.Page, func(_ any, records []any) (bool, error) {
		if err := mapper.each(records, row); err != nil {
			return false, err
		}
		pages++

		return r.Table.Mode != Changed || pages < pagesAtOnce, nil
	})
	if err != nil {
		return nil, err
	}

	return &Next{Page: next, Missing: mapper.Missing(), New: mapper.New(known(r.Account))}, nil
}

// pagesAtOnce is how much of a table of changes is read before it is delivered.
const pagesAtOnce = 100

func known(account *Account) []string {
	list, _ := account.Options["known"].([]any)
	names := make([]string, len(list))
	for i, name := range list {
		names[i] = plain(name)
	}

	return names
}
