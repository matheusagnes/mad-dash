package kit_test

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"app/engine/kit"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/sqlgen"
	"app/engine/widget"
)

func orders() *model.Definition {
	field := func(name string, of model.FieldType) model.Field {
		return model.Field{Name: name, Label: strings.ToUpper(name), Type: of, Table: "t", Column: name}
	}

	return &model.Definition{Primary: "t", Tables: []model.Table{{Alias: "t", Name: "orders"}}, Joins: []model.Join{}, Fields: []model.Field{
		field("at", model.Date), field("total", model.Number), field("region", model.String), field("status", model.String),
	}}
}

// Whatever is planned has to be accepted when it is saved, and be a query.
func TestEveryKitCanBeSaved(t *testing.T) {
	for _, name := range kit.Names {
		plan, err := kit.New(orders(), kit.Choices{
			Kit: name, Date: "at", Value: "total", Group: "region", Status: "status", StatusValue: `"open"`, Currency: "BRL", Locale: "es", Source: " ERP ",
		})
		if err != nil {
			t.Fatal(err)
		}
		m, err := sqlgen.Accept(plan.Definition, "pgsql")
		if err != nil {
			t.Fatal(name, err)
		}
		if len(plan.Cards) != 4 {
			t.Errorf("%s has %d cards", name, len(plan.Cards))
		}
		for _, card := range plan.Cards {
			written, err := json.Marshal(card.Spec)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := ordered.Decode(written)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := widget.ParseFor(widget.Model, decoded, m, "pgsql"); err != nil {
				t.Errorf("%s, %s: %v", name, card.Name, err)
			}
			query, err := sqlgen.Build(m, *card.Spec.Query, "pgsql", sqlgen.Options{Rows: sqlgen.EveryRow})
			if err != nil {
				t.Fatalf("%s, %s: %v", name, card.Name, err)
			}
			notes := card.Spec.Display.Style.ReaderNotes
			if !strings.Contains(notes.Definition, `Incluir solo STATUS = "\"open\"".`) || notes.Source != "ERP" {
				t.Errorf("%s, %s: the notes are %+v", name, card.Name, notes)
			}
			if paid := strings.Contains(query.SQL, " > "); paid != (name == kit.Receivables) {
				t.Errorf("%s, %s: %s", name, card.Name, query.SQL)
			}
		}
	}
}

func TestWhatAKitRefuses(t *testing.T) {
	good := kit.Choices{Kit: kit.Sales, Date: "at", Value: "total"}
	if plan, err := kit.New(orders(), good); err != nil || len(plan.Cards) != 3 {
		t.Error("without a group:", err)
	}
	for field, change := range map[string]func(*kit.Choices){
		"mapping.date":           func(c *kit.Choices) { c.Date = "total" },
		"mapping.value":          func(c *kit.Choices) { c.Value = "missing" },
		"mapping.group":          func(c *kit.Choices) { c.Group = "at" },
		"mapping.status":         func(c *kit.Choices) { c.Status = "total" },
		"statusValue":            func(c *kit.Choices) { c.Status, c.StatusValue = "status", "  " },
		"readerNotes.definition": func(c *kit.Choices) { c.Labels.Count = strings.Repeat("é", 2000) },
	} {
		choices := good
		change(&choices)
		_, err := kit.New(orders(), choices)
		if err == nil {
			t.Errorf("%s was taken", field)
			continue
		}
		details, _ := json.Marshal(err)
		if !strings.Contains(string(details), field) {
			t.Errorf("%s: %s", field, details)
		}
	}
}
