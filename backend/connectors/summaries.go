package connectors

import (
	"context"
	"slices"

	"go.laravel.com/model"

	"app/api"
	"app/customers"
	"app/engine/connector"
	"app/models"
	"app/permissions"
	"app/ready"
	"app/solutions"
	"app/tenant"
)

// Counts are how many accounts are read through each connection.
func Counts(ctx context.Context) (map[int64]int, error) {
	ids, err := tenant.Query[models.ConnectorAccount](ctx).Pluck[int64](ctx, "connector_connection_id")
	if err != nil {
		return nil, err
	}
	counts := map[int64]int{}
	for _, id := range ids {
		counts[id]++
	}

	return counts, nil
}

// Summaries shows accounts with their tables and the last reading of each.
func Summaries(ctx context.Context, may *permissions.Permissions, accounts []models.ConnectorAccount) ([]models.ConnectorAccountSummary, error) {
	shown := make([]models.ConnectorAccountSummary, len(accounts))
	if len(accounts) == 0 {
		return shown, nil
	}
	ids := make([]int64, len(accounts))
	for i := range accounts {
		ids[i] = accounts[i].ID
	}
	tables, err := TablesOf(ctx, ids...)
	if err != nil {
		return nil, err
	}
	var last []int64
	for i := range tables {
		if tables[i].LastRunID != nil {
			last = append(last, *tables[i].LastRunID)
		}
	}
	runs, err := tenant.Query[models.ConnectorRun](ctx).WhereIn("id", last).Get(ctx)
	if err != nil {
		return nil, err
	}
	sources, err := tenant.WithTrash[models.DataSource](ctx).WhereIn("id", tenant.Query[models.ConnectorAccount](ctx).WhereIn("id", ids).Select("data_source_id")).Get(ctx)
	if err != nil {
		return nil, err
	}
	ways, err := tenant.Query[models.ConnectorConnection](ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	all := tenant.Role(ctx).Includes(models.Admin)

	reader, err := model.Query[models.User]().WhereEq("id", tenant.UserID(ctx)).WhereEq("service", false).First(ctx)
	person := err == nil
	if ignoreMissing(err) != nil {
		return nil, err
	}

	placed := make([]*int64, len(sources))
	var keys []string
	for i := range sources {
		placed[i] = sources[i].CustomerID
		for n := range accounts {
			if accounts[n].DataSourceID == sources[i].ID {
				keys = append(keys, ready.Key(accounts[n].Connector, sources[i].ULID))
			}
		}
	}
	names, err := customers.Names(ctx, placed)
	if err != nil {
		return nil, err
	}
	boards, err := solutions.Made(ctx, may, keys...)
	if err != nil {
		return nil, err
	}

	for i := range accounts {
		account := &accounts[i]
		one := models.ConnectorAccountSummary{
			ULID: account.ULID, Connector: account.Connector, Name: account.Name, Reference: account.Reference, ExternalID: account.ExternalID, Currency: account.Currency, Timezone: account.Timezone,
			EveryHours: account.EveryHours, Enabled: account.Enabled, NextAt: api.Time(account.NextAt),
			Titles: map[string]string{}, Tables: []models.ConnectorTableSummary{}, CanEdit: may.Edit(models.DataSourceSubject, account.DataSourceID),
		}
		for n := range sources {
			if sources[n].ID == account.DataSourceID {
				one.DataSource = models.ConnectorPlace{ULID: sources[n].ULID, Name: sources[n].Name}
				if of := sources[n].CustomerID; of != nil && names[*of] != nil {
					one.Customer = &models.ConnectorPlace{ULID: names[*of].ULID, Name: names[*of].Name}
				}
				if made := boards[ready.Key(account.Connector, sources[n].ULID)]; len(made) > 0 {
					one.Dashboard = &models.ConnectorPlace{ULID: made[0].ULID, Name: made[0].Name}
				}
			}
		}
		for n := range ways {
			if way := &ways[n]; way.ID == account.ConnectorConnectionID {
				one.Connection = models.ConnectorWay{Name: way.Name, Status: way.Status}
				if all || way.CreatedBy != nil && *way.CreatedBy == tenant.UserID(ctx) {
					one.Connection.ULID = &way.ULID
					if one.CanChange = one.CanEdit && person; one.CanChange {
						one.Options = account.Options.V
					}
				}
			}
		}
		service := connector.Find(account.Connector)
		one.Ready = ready.Has(account.Connector)
		one.PersonalChoice = service != nil && !isExplorer(service)
		described, err := Described(account)
		if err != nil {
			described = nil // it is still shown, for somebody to take it away
		}
		for n := range tables {
			table := &tables[n]
			if table.ConnectorAccountID != account.ID {
				continue
			}
			var run *models.ConnectorRun
			for k := range runs {
				if table.LastRunID != nil && runs[k].ID == *table.LastRunID {
					run = &runs[k]
				}
			}
			known, personal := described[table.Stream], []string{}
			for _, column := range known.Columns {
				if column.Personal {
					personal = append(personal, column.Name)
				}
			}
			for _, name := range slices.Concat([]string{table.Stream}, personal, table.Missing.V) {
				if title := connector.Title(name, cmpOr(reader.Locale, "en")); title != "" {
					one.Titles[name] = title
				}
			}
			if service != nil && isExplorer(service) {
				one.Titles[table.Stream] = account.Name // the table that somebody chose, and named
			}
			one.Tables = append(one.Tables, table.Summary(string(known.Mode), personal, run))
		}
		shown[i] = one
	}

	return shown, nil
}
