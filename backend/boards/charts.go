package boards

import (
	"context"
	"log/slog"
	"time"

	"go.laravel.com/date"

	"app/engine/rollup"
	"app/engine/widget"
	"app/models"
	"app/tenant"
	"app/usage"
)

const (
	chartsRead = 200
	chartsAge  = 30 * 24 * time.Hour
)

// Charts are the questions that the widgets of a model ask, with how many times each one
// was seen in the last days.
func Charts(ctx context.Context, dataset *models.Dataset) ([]rollup.Chart, error) {
	widgets, err := tenant.Query[models.Widget](ctx).WhereEq("dataset_id", dataset.ID).
		WhereIn("kind", []widget.Kind{widget.Model, widget.Pivot}).
		OrderByDesc("updated_at").OrderBy("id").Limit(chartsRead).Get(ctx)
	if err != nil || len(widgets) == 0 {
		return nil, err
	}
	ids := make([]int64, len(widgets))
	for i := range widgets {
		ids[i] = widgets[i].ID
	}
	seen, err := usage.Renders(ctx, ids, date.Now(ctx).Add(-chartsAge))
	if err != nil {
		return nil, err
	}

	var charts []rollup.Chart
	for i := range widgets {
		w := &widgets[i]
		spec, err := specOf(w.Kind, w.Spec)
		if err != nil {
			slog.WarnContext(ctx, "A widget cannot be read.", "widget", w.ULID, "error", err)

			continue
		}
		if len(spec.Sources()) > 0 {
			continue // a pre-aggregation is of one model
		}
		chart := rollup.Chart{ID: w.ULID, Name: w.Name, Renders: seen[w.ID]}
		if spec.Pivot != nil {
			chart.Question = spec.Pivot.Before()
			chart.Question.Dimensions = spec.Pivot.Dimensions()
			for _, value := range spec.Pivot.Values {
				chart.Question.Metrics = append(chart.Question.Metrics, value.Metric)
			}
		} else {
			chart.Question = *spec.Query
		}
		charts = append(charts, chart)
	}

	return charts, nil
}
