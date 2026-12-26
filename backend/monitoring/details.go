package monitoring

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/customers"
	"app/datatests"
	"app/deliveries"
	"app/lakes"
	"app/models"
	"app/permissions"
	"app/services"
	"app/tenant"
	"app/transforms"
)

// Detail is one thing that the member may see, and how it is.
type Detail struct {
	ULID         string `json:"ulid"`
	ResourceULID string `json:"resourceUlid"` // of the widget of an alert or the dashboard of a report
	Name         string `json:"name"`
	CanEdit      bool   `json:"canEdit"`
	Signal
}

// Categories are what Details can be asked for.
var Categories = []string{"connections", "localUpdates", "lake", "transforms", "tests", "alerts", "reports"}

// Details lists the things of a category in the current organization.
func Details(ctx context.Context, category string) ([]Detail, error) {
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}

	return map[string]func(context.Context, *permissions.Permissions) ([]Detail, error){
		"connections": connections, "localUpdates": localUpdates, "lake": lake, "transforms": generated, "tests": tests, "alerts": alerts, "reports": reports,
	}[category](ctx, may)
}

func connections(ctx context.Context, may *permissions.Permissions) ([]Detail, error) {
	sources, err := permissions.Except(tenant.Query[models.DataSource](ctx).Where("engine", "!=", models.LakeEngine), may, models.DataSourceSubject, "id").
		OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	var all []Detail
	for i := range sources {
		s := &sources[i]
		all = append(all, Detail{s.ULID, s.ULID, s.Name, may.Edit(models.DataSourceSubject, s.ID), ofConnection(s, date.Now(ctx))})
	}

	return all, nil
}

func localUpdates(ctx context.Context, may *permissions.Permissions) ([]Detail, error) {
	datasets, err := tenant.Query[models.Dataset](ctx).WhereNotNull("materialization").OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	var all []Detail
	for i := range datasets {
		d := &datasets[i]
		at := permissions.Place{Collection: d.CollectionID, Source: &d.DataSourceID}
		if signal := ofCopy(d, date.Now(ctx), services.From(ctx).Settings.Copies.Age); signal != nil && may.SeeContent(at) {
			all = append(all, Detail{d.ULID, d.ULID, d.Name, may.EditContent(at), *signal})
		}
	}

	return all, nil
}

func lake(ctx context.Context, may *permissions.Permissions) ([]Detail, error) {
	query, err := lakes.Tables(ctx, may)
	if err != nil {
		return nil, err
	}
	tables, err := query.OrderBy("label").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	last, _, err := lakes.Around(ctx, tables)
	if err != nil {
		return nil, err
	}
	var all []Detail
	for i := range tables {
		t := &tables[i]
		all = append(all, Detail{t.ULID, t.ULID, t.Label, may.Edit(models.DataSourceSubject, t.DataSourceID), ofLake(t, last[t.ID], date.Now(ctx))})
	}

	return all, nil
}

func generated(ctx context.Context, may *permissions.Permissions) ([]Detail, error) {
	made, _, err := transforms.All(ctx, may)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for i := range made {
		if made[i].LastRunID != nil {
			ids = append(ids, *made[i].LastRunID)
		}
	}
	runs, err := tenant.Query[models.TransformRun](ctx).WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	var all []Detail
	for i := range made {
		all = append(all, Detail{made[i].ULID, made[i].ULID, made[i].Label, true, ofTransform(&made[i], lastOf(&made[i], runs))})
	}

	return all, nil
}

func tests(ctx context.Context, may *permissions.Permissions) ([]Detail, error) {
	found, of, err := datatests.All(ctx, may)
	if err != nil {
		return nil, err
	}
	var all []Detail
	for i := range found {
		dataset := of[found[i].DatasetID]
		all = append(all, Detail{found[i].ULID, dataset.ULID, dataset.Name + ": " + found[i].Name, true, ofTest(&found[i])})
	}

	return all, nil
}

func alerts(ctx context.Context, may *permissions.Permissions) ([]Detail, error) {
	guard, err := deliveries.GuardOf(ctx)
	if err != nil {
		return nil, err
	}
	found, err := tenant.Readable(ctx, customers.Known(ctx, tenant.Query[models.WidgetAlert](ctx)).WhereEq("enabled", true).WhereEq("personal", false).OrderBy("id"))
	if err != nil {
		return nil, err
	}
	widgets, err := byID(ctx, found, func(a *models.WidgetAlert) int64 { return a.WidgetID }, func(w *models.Widget) int64 { return w.ID })
	if err != nil {
		return nil, err
	}
	var all []Detail
	for i := range found {
		a, w := &found[i], widgets[found[i].WidgetID]
		if w == nil {
			continue
		}
		at := permissions.Place{Collection: w.CollectionID, Source: &w.DataSourceID}
		if !may.SeeContent(at) {
			continue
		}
		signal := ofDelivery(nil, date.Now(ctx))
		closed := guard.Alert(w)
		if shown := deliveries.ShowAlert(ctx, closed, a).State; !withheld(ctx, closed, a.RunAsUserID, a.LastEvaluation != nil, shown) {
			signal = ofAlert(a, shown, date.Now(ctx))
		}
		all = append(all, Detail{a.ULID, w.ULID, w.Name, may.EditContent(at), signal})
	}

	return all, nil
}

func reports(ctx context.Context, may *permissions.Permissions) ([]Detail, error) {
	guard, err := deliveries.GuardOf(ctx)
	if err != nil {
		return nil, err
	}
	found, err := tenant.Readable(ctx, customers.Known(ctx, tenant.Query[models.DashboardSubscription](ctx)).WhereEq("enabled", true).WhereEq("personal", false).OrderBy("id"))
	if err != nil {
		return nil, err
	}
	boards, err := byID(ctx, found, func(s *models.DashboardSubscription) int64 { return s.DashboardID }, func(d *models.Dashboard) int64 { return d.ID })
	if err != nil {
		return nil, err
	}
	var all []Detail
	for i := range found {
		s, board := &found[i], boards[found[i].DashboardID]
		if board == nil {
			continue
		}
		at := permissions.Place{Collection: board.CollectionID}
		if !may.SeeContent(at) {
			continue
		}
		closed, err := guard.Subscription(ctx, board)
		if err != nil {
			return nil, err
		}
		signal := ofDelivery(nil, date.Now(ctx))
		if shown := deliveries.ShowSubscription(ctx, closed, s); !withheld(ctx, closed, s.RunAsUserID, s.LastDelivery != nil, shown) {
			signal = ofReport(s, shown, date.Now(ctx))
		}
		all = append(all, Detail{s.ULID, board.ULID, board.Name, may.EditContent(at), signal})
	}

	return all, nil
}

// withheld tells whether the member may not know how a delivery went. Then nothing is said
// of it, not even that it is late.
func withheld(ctx context.Context, closed bool, owner *int64, went bool, shown *models.DeliveryOutcome) bool {
	return shown == nil && (went || closed && (owner == nil || *owner != tenant.UserID(ctx)))
}

func byID[T, M any](ctx context.Context, of []T, wanted func(*T) int64, id func(*M) int64) (map[int64]*M, error) {
	var ids []int64
	for i := range of {
		ids = append(ids, wanted(&of[i]))
	}
	var query *model.Builder[M] = tenant.Query[M](ctx)
	found, err := query.WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	all := map[int64]*M{}
	for i := range found {
		all[id(&found[i])] = &found[i]
	}

	return all, nil
}
