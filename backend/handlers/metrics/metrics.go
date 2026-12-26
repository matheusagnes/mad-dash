// Package metrics shows each metric of the models on its own: who answers for it, whether it can
// be trusted, and what it makes sense by. The calculation stays in the model.
package metrics

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/content"
	enginemodel "app/engine/model"
	"app/input"
	"app/models"
	"app/permissions"
	"app/semantic"
	"app/tenant"
)

const (
	// maxShown is what fits in one list. Whoever has more looks for them by name.
	maxShown = 300
	// maxDimensions is what somebody can still choose from.
	maxDimensions = 20
)

type summary struct {
	Dataset       named                      `json:"dataset"`
	Name          string                     `json:"name"`
	Label         string                     `json:"label"`
	Description   string                     `json:"description"`
	SemanticType  string                     `json:"semanticType,omitzero"`
	FormatOptions *enginemodel.FormatOptions `json:"formatOptions,omitzero"`
	Library       bool                       `json:"library"`
	// Owner is who answers for the metric, or else for its model.
	Owner        *content.Person  `json:"owner"`
	Verification *content.Badge   `json:"verification"`
	DataSource   *content.Source  `json:"dataSource"`
	Permissions  models.Abilities `json:"permissions"`
	// DateField is the date to see it along, nil for a model without one.
	DateField *string `json:"dateField"`
	// Dimensions are the fields that it makes sense by: the chosen ones, or else every group.
	Dimensions []field `json:"dimensions"`
}

type named struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

type field struct {
	Name  string                `json:"name"`
	Label string                `json:"label"`
	Type  enginemodel.FieldType `json:"type"`
}

type page struct {
	summary
	Metric enginemodel.Metric `json:"metric"` // how it is calculated
	Fields []field            `json:"fields"` // what can be chosen
	Chosen struct {
		Owner      bool `json:"owner"`
		DateField  bool `json:"dateField"`
		Dimensions bool `json:"dimensions"`
	} `json:"chosen"`
}

// metric is one that the member may know of.
type metric struct {
	enginemodel.Metric
	dataset *models.Dataset
	details models.MetricDetails // empty when nobody said anything
	fields  []field
}

func Index(r *web.Request) *web.Response {
	data, may, err := read(r,
		input.F("search", "sometimes|nullable|string|max:120"),
		input.F("dataset", "sometimes|nullable|string|max:26"),
		input.F("library", "sometimes|boolean"),
		input.F("verified", "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	datasets, err := content.Query[models.Dataset](r, may).WhereEqIf(data.String("dataset") != "", "ulid", data.String("dataset")).
		OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	known, err := of(r, datasets)
	if err != nil {
		return web.Fail(err)
	}
	term := strings.ToLower(strings.TrimSpace(data.String("search")))
	known = slices.DeleteFunc(known, func(m metric) bool {
		return data.Bool("library") && !m.details.InLibrary || data.Bool("verified") && !m.details.Stands() && !m.dataset.Stands() ||
			!strings.Contains(strings.ToLower(m.Label+"\n"+m.Name+"\n"+m.Description), term)
	})
	slices.SortStableFunc(known, func(a, b metric) int {
		return cmp.Or(rank(a)-rank(b), cmp.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)))
	})
	total := len(known)
	shown, err := summaries(r, may, known[:min(total, maxShown)])
	if err != nil {
		return web.Fail(err)
	}

	return api.WithMeta(shown, struct {
		Total int `json:"total"`
	}{total})
}

// rank puts first what the organization chose to show.
func rank(m metric) int {
	switch {
	case m.details.InLibrary:
		return 0
	case m.details.Stands():
		return 1
	}

	return 2
}

func Show(r *web.Request) *web.Response {
	m, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, m)
}

func show(ctx context.Context, may *permissions.Permissions, m *metric) *web.Response {
	shown, err := summaries(ctx, may, []metric{*m})
	if err != nil {
		return web.Fail(err)
	}
	answer := page{summary: shown[0], Metric: m.Metric, Fields: m.fields}
	answer.Chosen.Owner, answer.Chosen.DateField, answer.Chosen.Dimensions =
		m.details.OwnerID != nil, m.details.DateField != nil, len(m.details.Dimensions.V) > 0

	return api.OK(answer)
}

// Update says what is only about the metric. The library is for administrators to choose.
func Update(r *web.Request) *web.Response {
	m, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := may.MustEditContent(boards.PlaceOf(m.dataset)); err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r,
		input.F("ownerUlid", "sometimes|nullable|string|max:26"),
		input.F("dateField", "sometimes|nullable|string|max:64"),
		input.F("dimensions", "sometimes|array|list|max:"+strconv.Itoa(maxDimensions)),
		input.F("dimensions.*", "required|string|max:64|distinct"),
		input.F("library", "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	if data.Has("library") && !tenant.Can(r, models.DataAbility) {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "Insufficient role.",
			map[string]string{"requiredRole": string(models.Admin), "requiredAbility": string(models.DataAbility)}))
	}
	// What was chosen before may have names that are hidden from them.
	source, err := tenant.Query[models.DataSource](r).WhereEq("id", m.dataset.DataSourceID).First(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := semantic.MustKnowAll(r, &source, m.dataset); err != nil {
		return web.Fail(err)
	}

	owner, err := tenant.Owner(r, data, m.details.OwnerID)
	if err != nil {
		return web.Fail(err)
	}
	values := db.Values{"owner_id": owner}
	if data.Has("dateField") {
		name := data.StringOrNil("dateField")
		if name != nil && !m.has(*name, isDate) {
			return web.Fail(invalid("dateField"))
		}
		values["date_field"] = name
	}
	if data.Has("dimensions") {
		names := []string{}
		for _, name := range data.Strings("dimensions") {
			if !m.has(name, func(f field) bool { return !isDate(f) }) {
				return web.Fail(invalid("dimensions"))
			}
			names = append(names, name)
		}
		values["dimensions"] = db.JSON[[]string]{V: names}
	}
	if data.Has("library") {
		values["in_library"] = data.Bool("library")
	}
	if err := m.write(r, values); err != nil {
		return web.Fail(err)
	}

	return show(r, may, m)
}

func Verify(r *web.Request) *web.Response {
	m, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r, input.F("note", "sometimes|nullable|string|max:500"))
	if err != nil {
		return web.Fail(err)
	}

	return m.badge(r, may, func(s *content.Subject) error { return s.Verify(r, data.StringOrNil("note")) })
}

func Unverify(r *web.Request) *web.Response {
	m, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return m.badge(r, may, func(s *content.Subject) error { return s.Unverify(r) })
}

func (m *metric) badge(ctx context.Context, may *permissions.Permissions, change func(*content.Subject) error) *web.Response {
	if err := m.write(ctx, nil); err != nil {
		return web.Fail(err)
	}
	subject := &content.Subject{Kind: models.MetricKind, Item: content.Item{ID: m.details.ID, Verification: m.details.Verification}}
	if err := change(subject); err != nil {
		return web.Fail(err)
	}
	m.details.Verification = subject.Verification

	return show(ctx, may, m)
}

// write keeps the values, in a row that is only there after somebody says something.
func (m *metric) write(ctx context.Context, values db.Values) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if m.details.ID == 0 {
			stored, err := tenant.Query[models.MetricDetails](ctx).WhereEq("dataset_id", m.dataset.ID).WhereEq("metric", m.Name).First(ctx)
			if db.IsNotFound(err) {
				stored = models.MetricDetails{DatasetID: m.dataset.ID, Metric: m.Name, Dimensions: db.JSON[[]string]{V: []string{}}}
				err = tenant.Create(ctx, &stored)
			}
			if err != nil {
				return err
			}
			m.details = stored
		}
		if len(values) == 0 {
			return nil
		}

		return model.Update(ctx, &m.details, values)
	})
}

func (m *metric) has(name string, fits func(field) bool) bool {
	return slices.ContainsFunc(m.fields, func(f field) bool { return f.Name == name && fits(f) })
}

func isDate(f field) bool { return f.Type == enginemodel.Date || f.Type == enginemodel.Datetime }

func isGroup(f field) bool { return f.Type == enginemodel.String || f.Type == enginemodel.Boolean }

func find(r *web.Request) (*metric, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	dataset, err := content.Find[models.Dataset](r, may, r.PathValue("ulid"))
	if err != nil {
		return nil, nil, err
	}
	known, err := of(r, []models.Dataset{*dataset})
	if err != nil {
		return nil, nil, err
	}
	for i := range known {
		if known[i].Name == r.PathValue("metric") {
			return &known[i], may, nil
		}
	}

	return nil, nil, api.NotFound()
}

// of gives the metrics of the models without the ones that are hidden from the member.
func of(ctx context.Context, datasets []models.Dataset) ([]metric, error) {
	ids := make([]int64, len(datasets))
	for i := range datasets {
		ids[i] = datasets[i].ID
	}
	scopes, err := semantic.Scopes(ctx, datasets...)
	if err != nil {
		return nil, err
	}
	said, err := tenant.Query[models.MetricDetails](ctx).WhereIn("dataset_id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	type key struct {
		dataset int64
		metric  string
	}
	details := map[key]models.MetricDetails{}
	for _, one := range said {
		details[key{one.DatasetID, one.Metric}] = one
	}

	var known []metric
	for i := range datasets {
		dataset := &datasets[i]
		opened, err := semantic.Open(dataset)
		if err != nil {
			tenant.Unreadable(ctx, "model", dataset.ID, err)

			continue
		}
		definition, _ := semantic.Known(opened, scopes[dataset.DataSourceID])
		fields := make([]field, len(definition.Fields))
		for j, f := range definition.Fields {
			fields[j] = field{f.Name, cmp.Or(f.Label, f.Name), f.Type}
		}
		for _, one := range definition.Metrics {
			one.Label = cmp.Or(one.Label, one.Name)
			known = append(known, metric{one, dataset, details[key{dataset.ID, one.Name}], fields})
		}
	}

	return known, nil
}

func summaries(ctx context.Context, may *permissions.Permissions, metrics []metric) ([]summary, error) {
	items := make([]content.Item, len(metrics))
	for i, m := range metrics {
		items[i] = content.Item{
			ID: m.details.ID, Place: boards.PlaceOf(m.dataset), Verification: m.details.Verification, Owner: cmp.Or(m.details.OwnerID, m.dataset.OwnerID),
		}
	}
	described, err := content.Describe(ctx, may, models.MetricKind, items...)
	if err != nil {
		return nil, err
	}
	shown := make([]summary, len(metrics))
	for i, m := range metrics {
		shown[i] = summary{
			Dataset: named{m.dataset.ULID, m.dataset.Name}, Name: m.Name, Label: m.Label, Description: m.Description,
			SemanticType: m.SemanticType, FormatOptions: m.FormatOptions, Library: m.details.InLibrary,
			Owner: described[i].Owner, Verification: described[i].Verification, DataSource: described[i].DataSource, Permissions: described[i].Permissions,
			Dimensions: []field{},
		}
		if date := m.details.DateField; date != nil && m.has(*date, isDate) {
			shown[i].DateField = date
		} else if at := slices.IndexFunc(m.fields, isDate); at >= 0 {
			shown[i].DateField = &m.fields[at].Name
		}
		// A field that is gone from the model, or hidden from them, is not one of the chosen.
		chosen := m.details.Dimensions.V
		for _, f := range m.fields {
			if len(chosen) == 0 && isGroup(f) && len(shown[i].Dimensions) < maxDimensions || slices.Contains(chosen, f.Name) {
				shown[i].Dimensions = append(shown[i].Dimensions, f)
			}
		}
		slices.SortStableFunc(shown[i].Dimensions, func(a, b field) int {
			return slices.Index(chosen, a.Name) - slices.Index(chosen, b.Name)
		})
	}

	return shown, nil
}

func invalid(field string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "That is not a field of the model that can be used here.",
		map[string]string{"field": field, "reason": "unknown_field"})
}

func read(r *web.Request, fields ...input.Field) (input.Data, *permissions.Permissions, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, nil, err
	}
	if data, err = data.Validate(r, fields...); err != nil {
		return data, nil, err
	}
	may, err := permissions.Of(r)

	return data, may, err
}
