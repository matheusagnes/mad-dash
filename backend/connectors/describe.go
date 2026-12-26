package connectors

import (
	"context"
	"slices"

	"go.laravel.com/model"

	"app/catalog"
	"app/engine/connector"
	engine "app/engine/model"
	"app/engine/ordered"
	"app/models"
	"app/services"
	"app/tenant"
)

// describe gives the tables and the columns that are new the titles of people. What somebody
// already said of one stays.
func (j *job) describe(service connector.Connector, table *connector.Table) error {
	columns := columnsRead(service, table, j.table.Personal.V)
	seen, err := j.known()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(columns, func(c connector.Column) bool { return !slices.Contains(seen, c.Name) }) {
		if err := services.From(j.ctx).Databases.Remember(j.ctx, j.source); err != nil {
			return err
		}
		if seen, err = j.known(); err != nil {
			return err
		}
	}
	metadata, err := catalog.Of(j.ctx, j.source.ID)
	if err != nil {
		return err
	}
	language, err := j.language()
	if err != nil {
		return err
	}
	of := metadata[j.source.ID]
	var titles any
	if of.Table(j.table.Name).ID == 0 {
		titles = asked("displayName", j.account.Name)
		if !isExplorer(service) {
			titles = asked("displayName", service.Spec().Title+" · "+cmpOr(connector.Title(table.Name, language), table.Name))
		}
	}
	if owner(service, j.account) != nil {
		columns = append([]connector.Column{{Name: accountID}, {Name: accountName}}, columns...)
	}
	if table.Mode == connector.Changed {
		columns = append(columns, connector.Column{Name: connector.ReadAt})
	}
	if table.Settles > 0 {
		columns = append(columns, connector.Column{Name: connector.IsComplete})
	}
	var patches []any
	for _, column := range columns {
		if !slices.Contains(seen, column.Name) || of.Column(j.table.Name, column.Name).ID != 0 {
			continue
		}
		title := titleOf(column, language)
		alone := !isExplorer(service) && !column.Adds()
		if title == "" && !column.Money && !column.Percent && !alone {
			continue
		}
		patch := asked("column", column.Name)
		if alone {
			patch.Set("notAdditive", true)
			patch.Set("description", connector.Note(column.Name, language))
		}
		if title != "" {
			patch.Set("displayName", short(title, 255))
		}
		switch {
		case column.Percent:
			patch.Set("semanticType", "percent")
		case column.Money:
			patch.Set("semanticType", "currency")
			if j.account.Currency != nil && slices.Contains(engine.Currencies(), *j.account.Currency) {
				patch.Set("formatOptions", asked("currency", *j.account.Currency))
			}
		}
		patches = append(patches, patch)
	}
	if titles == nil && patches == nil {
		return nil
	}
	_, err = catalog.Edit(j.ctx, j.source, j.table.Name, titles, patches)

	return err
}

// titleOf translates a title that was left as it came. What somebody wrote stays.
func titleOf(column connector.Column, language string) string {
	if column.Label != "" && connector.SafeName(column.Label) != column.Name {
		return column.Label
	}

	return cmpOr(connector.Title(column.Name, language), column.Label)
}

func asked(name string, value any) *ordered.Map {
	object := &ordered.Map{}
	object.Set(name, value)

	return object
}

// known are the columns that the product knows that the table has.
func (j *job) known() ([]string, error) {
	tables, err := catalog.Tables(j.ctx, j.source).Get(j.ctx)
	if err != nil {
		return nil, err
	}
	for i := range tables {
		if tables[i].TableTitle != j.table.Name {
			continue
		}
		columns, err := tables[i].Columns()
		if err != nil {
			return nil, err
		}
		names := make([]string, len(columns))
		for n, column := range columns {
			names[n] = column.Name
		}

		return names, nil
	}

	return nil, nil
}

// language is the one of the organization, or of who connected the account.
func (j *job) language() (string, error) {
	return languageOf(j.ctx, j.account.CreatedBy)
}

// Language is the one that the member reads in.
func Language(ctx context.Context) (string, error) { return languageOf(ctx, tenant.Author(ctx)) }

func languageOf(ctx context.Context, person *int64) (string, error) {
	if locale := tenant.Organization(ctx).Locale(); locale != nil {
		return *locale, nil
	}
	if person == nil {
		return "en", nil
	}
	user, err := model.Query[models.User]().WhereEq("id", *person).First(ctx)
	if err != nil {
		return "en", ignoreMissing(err)
	}

	return cmpOr(user.Locale, "en"), nil
}
