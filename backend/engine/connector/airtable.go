package connector

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

const airtableAPI = "https://api.airtable.com/v0"

// airtable has the tables that each customer makes, so a person chooses one and its columns.
type airtable struct{}

func (airtable) Spec() *Spec {
	return &Spec{
		Name: "airtable", Title: "Airtable", Category: Files, Version: "v0", Docs: "https://airtable.com/developers/web/api/list-records",
		// Five in a second for each base, and half a minute of waiting for who goes past that.
		Auth: Auth{Fields: typed("token!")}, Limits: []Limit{{Requests: 4, Per: time.Second}}, Hours: 1,
	}
}

func airtableCall(s *Session, path string) *Call {
	return &Call{URL: s.Base(airtableAPI) + path, Sign: bearer(strings.TrimSpace(s.Fields["token"]))}
}

func (airtable) Check(ctx context.Context, s *Session) (*Identity, error) {
	me, err := s.Ask(ctx, airtableCall(s, "/meta/whoami"))
	if err != nil {
		return nil, err
	}
	// Which bases a token opens is asked too: one without that permission would only fail later.
	_, err = s.Ask(ctx, airtableCall(s, "/meta/bases"))

	return &Identity{ID: plain(At(me, "id"))}, err
}

func (airtable) Accounts(context.Context, *Session) ([]Account, error) { return nil, nil }

func (airtable) Tables(account *Account) ([]Table, error) { return rest{}.Tables(account) }

// airtableBase finds a base in its address, which may also say the table.
var airtableBase = regexp.MustCompile(`^(?:https://airtable\.com/)?(app[A-Za-z0-9]{14})(?:/(tbl[A-Za-z0-9]{14}))?(?:[/?#].*)?$`)

type airtablePlace struct {
	base, table string
	names       []string // of every table
	fields      []any
}

func (airtable) find(ctx context.Context, s *Session, options map[string]any) (*airtablePlace, error) {
	found := airtableBase.FindStringSubmatch(strings.TrimSpace(plain(options["base"])))
	if found == nil {
		return nil, fail(Rejected, "base")
	}
	answer, err := s.Ask(ctx, airtableCall(s, "/meta/bases/"+found[1]+"/tables"))
	if err != nil {
		return nil, err
	}
	tables, _ := List(answer, "tables")
	place, chosen := &airtablePlace{base: found[1], names: []string{}}, plain(options["sheet"])
	for _, table := range tables {
		id, name := plain(At(table, "id")), plain(At(table, "name"))
		place.names = append(place.names, name)
		if chosen == name || chosen == "" && (found[2] == id || found[2] == "" && place.table == "") {
			place.table = id
			place.fields, _ = At(table, "fields").([]any)
		}
	}
	if place.table == "" {
		return nil, fail(Missing, "sheet")
	}

	return place, nil
}

// call asks for the fields by their ids, which stay when somebody changes a name.
func (p *airtablePlace) call(s *Session, fields []string) *Call {
	call := airtableCall(s, "/"+p.base+"/"+p.table)
	call.Query = url.Values{"returnFieldsByFieldId": {"true"}, "fields[]": fields}

	return call
}

var airtablePages = Paging{Kind: ByCursor, Param: "offset", SizeParam: "pageSize", Size: 100, Next: "offset"}

const (
	recordID      = "record_id"
	recordMadeAt  = "created_at"
	airtableField = "fields."
)

func (a airtable) Explore(ctx context.Context, s *Session, options map[string]any) (*Preview, error) {
	place, err := a.find(ctx, s, options)
	if err != nil {
		return nil, err
	}
	if len(place.fields) > 198 {
		return nil, fail(TooLarge, "too_many_columns")
	}
	titles := []string{recordID, recordMadeAt}
	for _, field := range place.fields {
		titles = append(titles, plain(At(field, "name")))
	}
	preview := &Preview{Places: place.names, Rows: [][]string{}, Key: []string{recordID}, Columns: []Column{
		{Name: recordID, From: "id", Label: Title(recordID, "en"), Type: Text}, {Name: recordMadeAt, From: "createdTime", Label: Title(recordMadeAt, "en"), Type: Moment},
	}}
	var ids []string
	for i, name := range names(titles)[2:] {
		column := airtableColumn(place.fields[i])
		column.Name = name
		column.Personal = column.Personal || personalName.MatchString(name)
		preview.Columns = append(preview.Columns, column)
		ids = append(ids, strings.TrimPrefix(column.From, airtableField))
	}
	call := place.call(s, ids)
	call.Query.Set("maxRecords", "10")
	answer, err := s.Ask(ctx, call)
	if err != nil {
		return nil, err
	}
	records, _ := List(answer, "records")
	for _, record := range records[:min(len(records), sampled)] {
		row := make([]string, len(preview.Columns))
		for i, column := range preview.Columns {
			row[i] = plain(airtableCell(At(record, column.From)))
		}
		preview.Rows = append(preview.Rows, row)
	}

	return preview, nil
}

// airtableColumn says what is in a field. A formula has the type of what it gives.
func airtableColumn(field any) Column {
	column := Column{From: airtableField + plain(At(field, "id")), Label: plain(At(field, "name")), Type: Text}
	kind := plain(At(field, "type"))
	if kind == "formula" || kind == "rollup" {
		kind = plain(At(field, "options.result.type"))
	}
	switch kind {
	case "autoNumber", "count", "rating", "duration":
		column.Type = Integer
	case "number":
		column.Type = Number
	case "currency":
		column.Type, column.Money = Number, true
	case "percent":
		column.Type, column.Percent = Number, true
	case "checkbox":
		column.Type = Boolean
	case "date":
		column.Type = Date
	case "dateTime", "createdTime", "lastModifiedTime":
		column.Type = Moment
	case "email", "phoneNumber", "singleCollaborator", "multipleCollaborators", "createdBy", "lastModifiedBy", "multipleAttachments":
		column.Personal = true
	}

	return column
}

// airtableCell writes what has many values as one text. The error of a formula is no value.
func airtableCell(value any) any {
	switch in := value.(type) {
	case []any:
		var parts []string
		for _, one := range in {
			if text := plain(airtableCell(one)); text != "" {
				parts = append(parts, text)
			}
		}

		return orNothing(strings.Join(parts, ", "))
	case nil, string, int64, float64, bool:
		return in
	}
	for _, name := range []string{"name", "filename", "text", "value", "label", "email"} {
		if text := plain(At(value, name)); text != "" {
			return text
		}
	}

	return nil
}

func (a airtable) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	place, err := a.find(ctx, s, r.Account.Options)
	if err != nil {
		return nil, err
	}
	there := map[string]string{}
	for _, field := range place.fields {
		there[airtableField+plain(At(field, "id"))] = plain(At(field, "name"))
	}
	next, old := &Next{}, known(r.Account)
	// A field that is gone makes the service refuse the whole question.
	var ids []string
	for _, column := range r.Columns {
		id, isField := strings.CutPrefix(column.From, airtableField)
		switch {
		case !isField:
		case there[column.From] == "":
			next.Missing = append(next.Missing, column.Name)
		default:
			ids = append(ids, id)
		}
	}
	for _, field := range place.fields {
		if from := airtableField + plain(At(field, "id")); len(old) > 0 && !slices.Contains(old, from) && len(next.New) < 20 {
			next.New = append(next.New, there[from])
		}
	}
	if ids == nil {
		ids = []string{plain(At(place.fields, "0.id"))} // with none, the service sends them all
	}
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	_, err = s.Each(ctx, place.call(s, ids), "records", airtablePages, "", func(_ any, records []any) (bool, error) {
		for _, record := range records {
			cells, err := mapper.RowOf(func(column Column) any {
				value := airtableCell(At(record, column.From))
				if value == nil && column.Type == Boolean && there[column.From] != "" {
					return false // a box that is not checked does not come
				}

				return value
			})
			if err == nil {
				err = row(cells)
			}
			if err != nil {
				return false, err
			}
		}

		return true, nil
	})
	if err != nil {
		return nil, err
	}

	return next, nil
}
