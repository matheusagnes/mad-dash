// Package ready has a dashboard for each service that people connect, which is good as it is made.
// Each one is a package of app/solutions, with nothing in it of who it is for but the currency.
package ready

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"app/engine/connector"
	"app/engine/dashboard"
	"app/engine/kit"
	"app/engine/model"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/solutions"
)

const (
	engine = "sqlite"
	source = "accounts"
	alias  = "t"
	period = "last-30-days"
	most   = 10 // bars
)

// Has tells whether there is a dashboard for the accounts of a connector.
func Has(service string) bool { return recipes[service] != nil }

// Document writes the dashboard of a service. Tables are the names in the database of the ones that
// are read, by the name that the connector gives them. It is nil when none of the cards has its table.
func Document(service string, tables map[string]string, language, currency string) (*solutions.Document, error) {
	from := connector.Find(service)
	if from == nil || !Has(service) {
		return nil, nil
	}
	described, err := connector.Tables(from, &connector.Account{Options: map[string]any{}})
	if err != nil {
		return nil, err
	}
	w := &writer{title: from.Spec().Title, language: language, currency: currency, models: map[string]*table{}}
	if !slices.Contains(model.Currencies(), currency) {
		w.currency = ""
	}
	key := strings.ReplaceAll(service, "_", "-")
	document := &solutions.Document{
		Format: solutions.Format, Version: solutions.Version, Key: "ready-" + key, Name: w.title,
		Sources: []solutions.Source{{Key: source, Name: w.title, Engine: engine}},
	}

	var cards []kit.Card
	var layout dashboard.Layout
	for _, one := range slices.Concat(recipes[service], health) {
		at := slices.IndexFunc(described, func(t connector.Table) bool { return t.Name == one.table })
		if at < 0 || tables[one.table] == "" {
			continue
		}
		if w.models[one.table] == nil {
			w.models[one.table] = w.table(&described[at], tables[one.table])
			definition, err := json.Marshal(w.models[one.table].definition)
			if err != nil {
				return nil, err
			}
			document.Models = append(document.Models, solutions.Model{
				Key: keyOf(one.table), Name: w.title + " · " + connector.Title(one.table, language), Source: source, Definition: definition, Status: "active",
			})
		}
		name, spec := w.card(w.models[one.table], &one)
		written, err := json.Marshal(spec)
		if err != nil {
			return nil, err
		}
		id := fmt.Sprintf("card-%d", len(cards)+1)
		document.Widgets = append(document.Widgets, solutions.Widget{
			Key: id, Name: name, Source: source, Model: new(keyOf(one.table)), Kind: string(widget.Model), Spec: written,
		})
		cards = append(cards, kit.Card{Name: name, Width: one.width, Height: one.height})
		layout.Items = append(layout.Items, dashboard.Item{Card: &dashboard.Card{Source: dashboard.Source{Widget: id, Bindings: map[string]dashboard.Binding{
			accountFilter: {Target: dashboard.ToField, Field: account},
		}}}})
	}
	if len(cards) == 0 {
		return nil, nil
	}
	for i, at := range kit.Layout(cards) {
		item := &layout.Items[i]
		item.X, item.Y, item.W, item.H = at.X, at.Y, at.W, at.H
	}
	layout.Tabs = []dashboard.Tab{}
	filters := []dashboard.Filter{
		{Key: periodFilter, Label: w.say(periodWord), Type: dashboard.DateRange, Default: period},
		{Key: accountFilter, Label: w.say(accountWord), Type: dashboard.Select, Multiple: true, Source: &dashboard.OptionsSource{
			Dataset: document.Models[0].Key, Field: account, Limit: 200,
		}},
	}
	board := solutions.Board{Key: "dashboard", Name: w.title}
	if board.Layout, err = json.Marshal(layout); err != nil {
		return nil, err
	}
	board.Filters, err = json.Marshal(filters)
	document.Dashboards = []solutions.Board{board}

	return document, err
}

const periodFilter, accountFilter = "period", "account"

func keyOf(table string) string { return strings.ReplaceAll(table, "_", "-") }

type writer struct {
	title, language, currency string
	models                    map[string]*table
}

// table is a model of one table, with what each number of a card is called in it.
type table struct {
	definition model.Definition
	metrics    map[string]*model.Metric
	labels     map[string]string // of the fields
	lower      map[string]bool
}

func (w *writer) say(words [4]string) string { return connector.In(w.language, words) }

func (w *writer) money() (string, *model.FormatOptions) {
	if w.currency == "" {
		return "quantity", &model.FormatOptions{Decimals: new(2)}
	}

	return "currency", &model.FormatOptions{Currency: w.currency, Decimals: new(2)}
}

func (w *writer) table(of *connector.Table, name string) *table {
	t := &table{
		definition: model.Definition{Primary: alias, Tables: []model.Table{{Alias: alias, Name: name}}, Joins: []model.Join{}},
		metrics:    map[string]*model.Metric{}, labels: map[string]string{}, lower: map[string]bool{},
	}
	columns := append([]connector.Column{{Name: account, Type: connector.Text}}, slices.DeleteFunc(slices.Clone(of.Columns), func(c connector.Column) bool { return c.Personal })...)
	for _, column := range columns {
		field := model.Field{
			Name: column.Name, Label: connector.Title(column.Name, w.language), Description: connector.Note(column.Name, w.language), Table: alias, Column: column.Name,
		}
		t.labels[field.Name] = field.Label
		switch column.Type {
		case connector.Integer, connector.Number:
			field.Type = model.Number
			if column.Money {
				field.SemanticType, field.FormatOptions = w.money()
			}
		case connector.Date:
			field.Type = model.Date
		case connector.Moment:
			field.Type = model.Datetime
		case connector.Boolean:
			field.Type = model.Boolean
		default:
			field.Type = model.String
		}
		t.definition.Fields = append(t.definition.Fields, field)
		if field.Type != model.Number {
			continue
		}
		metric := model.Metric{Name: "total_" + field.Name, Label: field.Label, Agg: model.Sum, Field: field.Name, SemanticType: field.SemanticType, FormatOptions: field.FormatOptions}
		if !column.Adds() {
			metric.Name, metric.Agg, metric.Description = "highest_"+field.Name, model.Max, field.Description
			metric.Label = fmt.Sprintf(w.say(highestWords), field.Label)
		}
		t.definition.Metrics = append(t.definition.Metrics, metric)
		t.metrics[field.Name] = &metric
	}
	rows := model.Metric{Name: "total_" + count, Label: connector.Title(of.Name, w.language), Agg: model.Count, Field: model.AllRows}
	t.definition.Metrics = append(t.definition.Metrics, rows)
	t.metrics[count] = &rows
	for _, one := range ratios {
		if of.Column(one.part) == nil || of.Column(one.whole) == nil && one.whole != count || one.needs != "" && of.Column(one.needs) == nil {
			continue
		}
		part := "total_" + one.part
		if one.weigh {
			weighed := "weighed_" + one.part
			label := fmt.Sprintf(w.say(perWeight), t.labels[one.part], strings.ToLower(t.labels[one.whole]))
			t.definition.Fields = append(t.definition.Fields, model.Field{Name: weighed, Label: label, Type: model.Number, Expression: one.part + " * " + one.whole})
			part = "total_" + weighed
			t.definition.Metrics = append(t.definition.Metrics, model.Metric{Name: part, Label: label, Agg: model.Sum, Field: weighed})
		}
		if one.times > 0 {
			part = fmt.Sprintf("%s * %d", part, one.times)
		}
		metric := model.Metric{Name: one.name, Label: w.say(one.titles), Expression: fmt.Sprintf("%s / nullif(total_%s, 0)", part, one.whole), SemanticType: one.is}
		switch one.is {
		case "currency":
			metric.SemanticType, metric.FormatOptions = w.money()
		case "percent":
			metric.FormatOptions = &model.FormatOptions{Decimals: new(2)}
		case "duration":
			metric.FormatOptions = &model.FormatOptions{Unit: "seconds"}
		default:
			metric.FormatOptions = &model.FormatOptions{Decimals: new(2), Suffix: one.suffix}
		}
		t.definition.Metrics = append(t.definition.Metrics, metric)
		t.metrics[one.name], t.lower[one.name] = &metric, one.lower
	}

	return t
}

// card gives the name of a chart and what is in it. Its period is a parameter with the name of the
// filter, so that it has one also outside of the dashboard.
func (w *writer) card(t *table, of *card) (string, *widget.Spec) {
	question := &sqlgen.Question{
		Dimensions: []sqlgen.Dimension{}, OrderBy: []sqlgen.Order{}, Filters: []model.Filter{
			{Field: of.day(), Op: ">=", Param: periodFilter + "_from"}, {Field: of.day(), Op: "<=", Param: periodFilter + "_to"},
		},
	}
	if of.current {
		question.Filters = []model.Filter{}
	}
	if of.only != "" {
		question.Filters = append(question.Filters, model.Filter{Field: of.only, Op: "=", Value: true})
	}
	spec := &widget.Spec{
		Kind: widget.Model, Query: question, Map: &widget.Map{}, Display: widget.Display{Type: of.as},
		Params: []widget.Param{{Name: periodFilter, Label: w.say(periodWord), Type: model.DateRange, Default: period}},
	}
	if of.current {
		spec.Params = []widget.Param{}
	}
	for _, field := range of.by {
		dimension := sqlgen.Dimension{Field: field}
		if field == day {
			dimension = sqlgen.Dimension{Field: of.day(), Bucket: "day"}
		}
		question.Dimensions = append(question.Dimensions, dimension)
	}
	for _, number := range of.numbers {
		question.Metrics = append(question.Metrics, t.metrics[number].Name)
	}
	first := t.metrics[of.numbers[0]]

	switch of.as {
	case widget.KPIs:
		for _, number := range of.numbers {
			metric := t.metrics[number]
			change := "change_" + metric.Name
			question.Calculations = append(question.Calculations, sqlgen.Calculation{Name: change, Metric: metric.Name, Kind: sqlgen.ChangePercent, Date: of.day()})
			spec.Map.Items = append(spec.Map.Items, widget.KPI{
				Label: metric.Label, Col: metric.Name, Invert: t.lower[number], Comparisons: []widget.Comparison{{Col: change, Label: w.say(beforeWord)}},
			})
		}
	case widget.Area, widget.Line:
		question.OrderBy = []sqlgen.Order{{Ref: of.day()}}
		spec.Map.XCol = of.day()
		spec.Map.Series = []widget.Series{{Col: first.Name, Name: first.Label}}
		if len(of.by) > 1 {
			spec.Map.SplitCol = of.by[1]
		}
	case widget.Table:
		spec.Map = nil
		question.OrderBy, question.Limit = []sqlgen.Order{{Ref: first.Name, Descending: true}}, 100
		if of.by[0] == day {
			question.OrderBy = []sqlgen.Order{{Ref: of.day(), Descending: true}}
		}
	default:
		spec.Map.LabelCol, spec.Map.ValueCol = of.by[0], first.Name
		question.OrderBy, question.Limit = []sqlgen.Order{{Ref: first.Name, Descending: true}}, most
	}
	name := w.named(t, of)
	spec.Display.Style.Title = name

	return name, spec
}

func (w *writer) named(t *table, of *card) string {
	name := w.about(t, of)
	if of.only != "" {
		name += " (" + strings.ToLower(t.labels[of.only]) + ")"
	}

	return name
}

func (w *writer) about(t *table, of *card) string {
	if of.as == widget.KPIs {
		return w.say(summaryWord) + ": " + strings.ToLower(t.metrics[of.numbers[0]].Label)
	}
	if of.current {
		return connector.Title(of.table, w.language)
	}
	by := strings.ToLower(t.labels[of.by[len(of.by)-1]])
	if of.by[0] == day && of.as != widget.Table || len(of.by) == 1 && of.by[0] == day {
		by = w.say(dayWord)
	}
	if of.as == widget.Table {
		by = w.say(byWord) + " " + by

		return strings.ToUpper(by[:1]) + by[1:]
	}
	name := t.metrics[of.numbers[0]].Label
	if title := connector.Title(of.numbers[0], w.language); title != "" {
		name = title // each point is a day, so there is no highest one
	}

	return name + " " + w.say(byWord) + " " + by
}
