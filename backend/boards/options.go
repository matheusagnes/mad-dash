package boards

import (
	"cmp"
	"context"
	"net/http"
	"reflect"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/api"
	"app/customers"
	"app/engine/dashboard"
	"app/engine/model"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/models"
	"app/permissions"
	"app/semantic"
	"app/services"
	"app/sources"
	"app/tenant"
)

const optionsAge = time.Minute

// Asking is how somebody asks for the options of a filter.
type Asking struct {
	Filter string         // its key
	Sent   map[string]any // the values of the others
	Access dashboard.Access
	Search string
	// Only are values that the filter has now, to know which of them are still options.
	Only     []any
	Origin   string // as in Request
	EmbedJTI string
}

// Options are the values that a filter may have.
type Options struct {
	Values []any `json:"values"`
	// Truncated: there are more than the limit.
	Truncated bool `json:"-"`
}

// PlaceOf is where a model is, for who may see it.
func PlaceOf(dataset *models.Dataset) permissions.Place {
	return permissions.Place{Collection: dataset.CollectionID, Source: &dataset.DataSourceID}
}

// ValuesOf asks for the different values of a field.
func ValuesOf(m *sqlgen.Model, name, search string) sqlgen.Question {
	question := sqlgen.Question{
		Dimensions: []sqlgen.Dimension{{Field: name}},
		Filters:    []model.Filter{{Field: name, Op: "is_not_null"}},
		OrderBy:    []sqlgen.Order{{Ref: name}},
	}
	if field := m.Field(name); search != "" && field != nil && field.Type == model.String {
		question.Filters = append(question.Filters, model.Filter{Field: name, Op: "contains", Value: search})
	}

	return question
}

// Options reads the options of a filter with the rows that who asks may read. May is nil for
// somebody without an account, who sees what was published for them.
func (d *Document) Options(ctx context.Context, may *permissions.Permissions, asking *Asking) (*Options, error) {
	filter := d.Sourced(asking.Filter)
	if filter == nil {
		return nil, dashboard.NoChoices()
	}
	if may != nil {
		// What is hidden from them is not there, and does not make the options fewer either.
		seen, whole, err := d.visible(ctx, filter.Source)
		if err != nil {
			return nil, err
		}
		if seen == nil {
			return nil, dashboard.NoChoices()
		}
		if !whole {
			d.Filters = slices.Clone(d.Filters)
			filter = d.Sourced(asking.Filter)
			filter.Source = seen
		}
	}
	dataset, err := d.Dataset(ctx, filter.Source.Dataset)
	if err != nil {
		return nil, err
	}
	if may != nil && !may.SeeContent(PlaceOf(dataset)) {
		return nil, api.Fail(http.StatusForbidden, api.AuthForbidden, "You do not have access to this content.")
	}
	source, err := d.sourceOf(ctx, dataset)
	if err != nil {
		return nil, err
	}
	if ctx, err = customers.ReadAs(ctx, source, d.Dashboard.CollectionID, dataset.CollectionID); err != nil {
		return nil, err
	}
	m, err := semantic.Open(dataset)
	if err != nil {
		return nil, err
	}
	today, err := tenant.Today(ctx)
	if err != nil {
		return nil, err
	}
	left, err := d.Choices(asking.Filter, m, asking.Access, asking.Sent, today)
	if err != nil {
		return nil, err
	}
	question := ValuesOf(m, filter.Source.Field, asking.Search)
	question.Filters = append(question.Filters, left...)
	if len(asking.Only) > 0 {
		question.Filters = append(question.Filters, model.Filter{Field: filter.Source.Field, Op: "in", Value: asking.Only})
	}

	read := rowsOfCards{}
	if !asking.Access.Studio {
		if read, err = d.rowsRead(filter, asking.Access, today); err != nil {
			return nil, err
		}
		if !read.reached || read.compared && len(read.any) == 0 && !read.every {
			return &Options{Values: []any{}}, nil
		}
		if !read.every {
			question.Any = read.any
		}
	}
	values, err := sqlgen.ResolveParams(m, read.params, today)
	if err != nil {
		return nil, err
	}
	options := sqlgen.Options{MaxRows: min(filter.Source.Limit, services.From(ctx).Settings.FieldValuesRows), Now: date.Now(ctx), Params: values}
	if chosen := tenant.Organization(ctx).Timezone; chosen != nil {
		options.Timezone = *chosen
	}
	origin := sources.Origin{Name: asking.Origin, EmbedJTI: asking.EmbedJTI, DashboardID: &d.Dashboard.ID}
	if dataset.ID != 0 {
		origin.DatasetID = &dataset.ID
	}
	answer, err := services.From(ctx).Databases.Read(ctx, source, origin, sources.Keep{For: optionsAge},
		func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
			options.Rows = rows

			return sqlgen.Build(m, question, source.Engine, options)
		})
	if err != nil {
		return nil, err
	}
	found := &Options{Values: make([]any, len(answer.Rows)), Truncated: answer.Truncated}
	for i, row := range answer.Rows {
		found.Values[i] = row[0]
	}

	return found, nil
}

// rowsOfCards are the rows of a model that the cards of a dashboard read.
type rowsOfCards struct {
	reached  bool             // the filter does something in some card
	compared bool             // some card that the filter reaches is about the model
	every    bool             // one of them reads all the rows
	any      [][]model.Filter // or the conditions of each one
	params   map[string]any   // of the model, that nobody can change
}

// rowsRead finds which rows count in the cards that a filter reaches, so that its options name
// nothing that a visitor could not find in them. A card of another model, or of SQL, cannot
// tell: there the author chose what the options are.
func (d *Document) rowsRead(filter *dashboard.Filter, access dashboard.Access, today time.Time) (read rowsOfCards, err error) {
	var failed error
	err = d.eachCard(func(ulid string, card *Card) {
		if failed != nil {
			return
		}
		held, open, reached, err := d.Settled(filter.Key, ulid, card.reach(), access)
		if err != nil || !reached {
			failed = err

			return
		}
		read.reached = true
		if card.Dataset == nil || card.Dataset.ULID != filter.Source.Dataset {
			return
		}
		ofModel := map[string]any{}
		for _, param := range card.Model.Definition().Params {
			if value, ok := held[param.Name]; ok {
				ofModel[param.Name] = value
			}
		}
		if read.compared && !reflect.DeepEqual(ofModel, read.params) {
			return // one question has one value for each parameter
		}
		read.compared, read.params = true, ofModel

		settled := *card.Spec
		settled.Params = slices.DeleteFunc(slices.Clone(settled.Params), func(p widget.Param) bool { return slices.Contains(open, p.Name) })
		values, err := settled.Values(held, today)
		if err != nil {
			return // it is never drawn
		}
		fromModel, err := sqlgen.ResolveParams(card.Model, held, today)
		if err != nil {
			return
		}
		for _, param := range card.Model.Definition().Params {
			if slices.Contains(open, param.Name) {
				continue
			}
			for _, name := range param.Names() {
				values[name] = fromModel[name]
			}
		}
		filters, ok := card.readBy()
		if !ok {
			return
		}
		conditions := widget.Filled(filters, values)
		read.every = read.every || len(conditions) == 0
		read.any = append(read.any, conditions)
	})

	return read, cmp.Or(err, failed)
}

// sourceOf is where a model of the document reads, which a version remembers.
func (d *Document) sourceOf(ctx context.Context, dataset *models.Dataset) (*models.DataSource, error) {
	query := tenant.Query[models.DataSource](ctx).WhereEq("id", dataset.DataSourceID)
	if d.version != nil {
		query = tenant.Query[models.DataSource](ctx).WhereEq("ulid", d.version.Options[dataset.ULID])
	}
	source, err := query.First(ctx)
	if db.IsNotFound(err) {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.DatasourceInvalid, "The dataset's data source no longer exists.")
	}

	return &source, err
}
