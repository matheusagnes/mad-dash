package monitoring

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
	"app/services"
	"app/tenant"
)

// Totals say how many things of an organization need attention, and nothing of which.
type Totals struct {
	Connections  Connections `json:"connections"`
	LocalUpdates Copies      `json:"localUpdates"`
	Lake         Deliveries  `json:"lake"`
	Transforms   Deliveries  `json:"transforms"`
	Tests        Deliveries  `json:"tests"`
	Alerts       Deliveries  `json:"alerts"`
	Reports      Deliveries  `json:"reports"`
	Status       State       `json:"status"`
	Issues       int         `json:"issues"`
}

type Connections struct {
	Total      int `json:"total"`
	Failed     int `json:"failed"`
	Unverified int `json:"unverified"`
}

type Copies struct {
	Total      int `json:"total"`
	Failed     int `json:"failed"`
	Stale      int `json:"stale"`
	Unverified int `json:"unverified"`
}

// Deliveries are what is done again and again: alerts, reports, the copies of the lake, the tables
// that are made of them and the tests of the models.
type Deliveries struct {
	Total       int `json:"total"`
	NeedsReview int `json:"needsReview"`
	Running     int `json:"running"`
	Unverified  int `json:"unverified"`
}

func (d *Deliveries) add(signal Signal) {
	d.Total++
	switch signal.State {
	case Attention:
		d.NeedsReview++
	case Running:
		d.Running++
	case Unverified:
		d.Unverified++
	}
}

// Sum counts what is in each organization.
func Sum(ctx context.Context, organizations []int64) (map[int64]*Totals, error) {
	all := map[int64]*Totals{}
	for _, id := range organizations {
		all[id] = &Totals{}
	}
	if len(all) == 0 {
		return all, nil
	}
	now := date.Now(ctx)

	sources, err := db.Table("data_sources").WhereIn("organization_id", organizations).WhereNull("deleted_at").
		Where("engine", "!=", models.LakeEngine). // there is no connection to check
		Select("organization_id", "status", "last_checked_at").Get[models.DataSource](ctx)
	if err != nil {
		return nil, err
	}
	for i := range sources {
		counts := &all[sources[i].OrganizationID].Connections
		counts.Total++
		switch ofConnection(&sources[i], now).State {
		case Attention:
			counts.Failed++
		case Unverified:
			counts.Unverified++
		}
	}

	datasets, err := db.Table("datasets").WhereIn("organization_id", organizations).WhereNull("deleted_at").
		WhereNotNull("materialization").Select("organization_id", "materialization").Get[models.Dataset](ctx)
	if err != nil {
		return nil, err
	}
	for i := range datasets {
		signal := ofCopy(&datasets[i], now, services.From(ctx).Settings.Copies.Age)
		if signal == nil {
			continue
		}
		counts := &all[datasets[i].OrganizationID].LocalUpdates
		counts.Total++
		switch {
		case signal.Code == "local_failed":
			counts.Failed++
		case signal.Code == "local_stale":
			counts.Stale++
		case signal.State == Unverified:
			counts.Unverified++
		}
	}

	tables, err := tenant.Unscoped[models.LakeTable]("whoever monitors sees totals of every organization that let them").WhereIn("organization_id", organizations).WhereEq("generated", false).Get(ctx)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for i := range tables {
		if tables[i].LastRunID != nil {
			ids = append(ids, *tables[i].LastRunID)
		}
	}
	runs, err := tenant.Unscoped[models.LakeRun]("they are the last ones of those tables").WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	last := map[int64]*models.LakeRun{}
	for i := range runs {
		last[runs[i].LakeTableID] = &runs[i]
	}
	for i := range tables {
		all[tables[i].OrganizationID].Lake.add(ofLake(&tables[i], last[tables[i].ID], now))
	}

	made, err := tenant.Unscoped[models.Transform]("whoever monitors sees totals of every organization that let them").WhereIn("organization_id", organizations).Get(ctx)
	if err != nil {
		return nil, err
	}
	ids = nil
	for i := range made {
		if made[i].LastRunID != nil {
			ids = append(ids, *made[i].LastRunID)
		}
	}
	times, err := tenant.Unscoped[models.TransformRun]("they are the last ones of those tables").WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	for i := range made {
		all[made[i].OrganizationID].Transforms.add(ofTransform(&made[i], lastOf(&made[i], times)))
	}

	tested, err := tenant.Unscoped[models.DataTest]("whoever monitors sees totals of every organization that let them").WhereIn("organization_id", organizations).
		WhereExists(db.Table("datasets").WhereColumn("datasets.id", "=", "data_tests.dataset_id").WhereNull("datasets.deleted_at")).Get(ctx)
	if err != nil {
		return nil, err
	}
	for i := range tested {
		all[tested[i].OrganizationID].Tests.add(ofTest(&tested[i]))
	}

	alerts, err := tenant.Unscoped[models.WidgetAlert]("whoever monitors sees totals of every organization that let them").WhereIn("organization_id", organizations).WhereEq("enabled", true).
		WhereExists(db.Table("widgets").WhereColumn("widgets.id", "=", "widget_alerts.widget_id").
			WhereColumn("widgets.organization_id", "=", "widget_alerts.organization_id").WhereNull("widgets.deleted_at")).Get(ctx)
	if err != nil {
		return nil, err
	}
	for i := range alerts {
		all[alerts[i].OrganizationID].Alerts.add(ofAlert(&alerts[i], outcome(alerts[i].LastEvaluation), now))
	}

	reports, err := tenant.Unscoped[models.DashboardSubscription]("whoever monitors sees totals of every organization that let them").WhereIn("organization_id", organizations).WhereEq("enabled", true).
		WhereExists(db.Table("dashboards").WhereColumn("dashboards.id", "=", "dashboard_subscriptions.dashboard_id").
			WhereColumn("dashboards.organization_id", "=", "dashboard_subscriptions.organization_id").WhereNull("dashboards.deleted_at")).Get(ctx)
	if err != nil {
		return nil, err
	}
	for i := range reports {
		all[reports[i].OrganizationID].Reports.add(ofReport(&reports[i], outcome(reports[i].LastDelivery), now))
	}

	for _, t := range all {
		t.Issues = t.Connections.Failed + t.LocalUpdates.Failed + t.LocalUpdates.Stale + t.Lake.NeedsReview + t.Transforms.NeedsReview + t.Tests.NeedsReview + t.Alerts.NeedsReview + t.Reports.NeedsReview
		unknown := t.Connections.Unverified + t.LocalUpdates.Unverified + t.Lake.Unverified + t.Lake.Running + t.Transforms.Unverified + t.Transforms.Running + t.Tests.Unverified +
			t.Alerts.Unverified + t.Alerts.Running + t.Reports.Unverified + t.Reports.Running
		switch {
		case t.Issues > 0:
			t.Status = Attention
		case unknown > 0 || t.Connections.Total+t.LocalUpdates.Total+t.Lake.Total+t.Transforms.Total+t.Tests.Total+t.Alerts.Total+t.Reports.Total == 0:
			t.Status = Unverified
		default:
			t.Status = Fine
		}
	}

	return all, nil
}

func outcome(stored *db.JSON[models.DeliveryState]) *models.DeliveryOutcome {
	if stored == nil {
		return nil
	}

	return &stored.V.DeliveryOutcome
}
