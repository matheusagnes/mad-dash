package kit_test

import (
	"database/sql"
	"encoding/json/v2"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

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
			if paid := strings.Contains(query.SQL, " > "); name != kit.Cash && paid != (name == kit.Receivables || name == kit.Payables) {
				t.Errorf("%s, %s: %s", name, card.Name, query.SQL)
			}
		}
	}
}

// What goes out is written below zero, and people read it without the sign.
func TestCashIsWhatComesInAndWhatGoesOut(t *testing.T) {
	plan, err := kit.New(orders(), kit.Choices{Kit: kit.Cash, Date: "at", Value: "total", Group: "region", Currency: "BRL", Labels: kit.Labels{In: "Came in", Out: "Went out"}})
	if err != nil {
		t.Fatal(err)
	}
	m, err := sqlgen.Accept(plan.Definition, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("CREATE TABLE orders (at DATE, total NUMERIC, region TEXT, status TEXT); " +
		"INSERT INTO orders VALUES ('2026-01-05', 100, 'sales', ''), ('2026-01-20', -30, 'rent', ''), ('2026-01-21', -12.5, 'tax', ''), ('2026-01-22', NULL, 'tax', '')"); err != nil {
		t.Fatal(err)
	}
	query, err := sqlgen.Build(m, *plan.Cards[0].Spec.Query, "sqlite", sqlgen.Options{Rows: sqlgen.EveryRow})
	if err != nil {
		t.Fatal(err)
	}
	var in, out, left float64
	if err := db.QueryRow(query.SQL, query.Args...).Scan(&in, &out, &left); err != nil || in != 100 || out != 42.5 || left != 57.5 {
		t.Error(in, out, left, err)
	}
	notes := plan.Cards[1].Spec.Display.Style.ReaderNotes.Definition
	if !strings.Contains(notes, "Came in: sum of the values of TOTAL above zero.") || !strings.Contains(notes, "Went out: sum of the values of TOTAL below zero, shown without the sign.") {
		t.Error(notes)
	}
	if notes := plan.Cards[3].Spec.Display.Style.ReaderNotes.Definition; !strings.Contains(notes, "up to 24 months") {
		t.Error(notes)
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
