package model

import (
	"errors"
	"strings"
	"testing"

	"app/engine/failure"
)

func TestHowAParameterIsDeclared(t *testing.T) {
	for _, column := range []string{"day", "o.created_at", "a.b.c.d", `"Created At"`, "`shop-1.sales`.`day`", "[o].[Dia da venda]", "o.ação", "_x$1"} {
		if part, problem := (Param{Type: String, Column: column}).Problem(); problem != "" {
			t.Errorf("%s: %s %s", column, part, problem)
		}
	}
	for _, column := range []string{
		"day or 1=1", "day)", "(day", "day--", "day/**/", "day;", "lower(day)", "1day", "a.b.c.d.e", ".day", "day.", "'day'", `"day`, `"a"b"`, `"a\"`,
		"`a`b`", "[a]]", "[a:b]", "[a?b]", `"a?"`, "day\n", "\"a\nb\"", "day = day", ":day", "?", `""`, "*", strings.Repeat(`"`, 3),
	} {
		if part, _ := (Param{Type: String, Column: column}).Problem(); part != "column" {
			t.Errorf("%q was accepted", column)
		}
	}
	for part, params := range map[string][]Param{
		"op": {
			{Type: String, Op: "="}, {Type: String, Column: "a", Op: ">"}, {Type: Number, Column: "a", Op: "contains"},
			{Type: DateRange, Column: "a", Op: "!="}, {Type: String, Column: "a", Op: "= 1 or"}, {Type: String, Column: "a", Op: "in"},
		},
		"time":     {{Type: Date, Time: true}, {Type: String, Column: "a", Time: true}},
		"multiple": {{Type: DateRange, Multiple: true}, {Type: Number, Column: "a", Op: ">", Multiple: true}, {Type: String, Column: "a", Op: "contains", Multiple: true}},
	} {
		for _, param := range params {
			if got, _ := param.Problem(); got != part {
				t.Errorf("%+v: got %q, want %s", param, got, part)
			}
		}
	}
}

func TestTheSQLOfParametersIsCheckedWithAndWithoutItsPieces(t *testing.T) {
	list := []Param{{Name: "x", Type: String, Multiple: true}}
	one := []Param{{Name: "x", Type: String}}
	for _, c := range []struct {
		sql    string
		params []Param
		reason string
	}{
		{"select 1 from t where a in (:x)", list, ""},
		{"select 1 from t where a in ('z', :x)", list, ""},
		{"select 1 from t [[where a in (:x)]]", list, ""},
		{"select 1 from t where a = :x", list, "list_parameter"},
		{"select 1 from t where (:x is null or a in (:x))", list, "list_parameter"},
		{"select 1 from t [[where a = :x]]", one, ""},
		{"select 1 from t [[where a = :x", one, "optional_piece"},
		{"select 1 from t [[; delete from t where a = :x]]", one, "any"},
		{"[[select 1 where a = :x]] delete from t", one, "any"},
		{"select 1 [[from t where a = :x]] into y", one, "any"},
	} {
		_, err := CheckSQL(c.sql, "pgsql", c.params)
		if c.reason == "" {
			if err != nil {
				t.Errorf("%s: %v", c.sql, err)
			}
			continue
		}
		refused, ok := errors.AsType[*failure.Error](err)
		if !ok {
			t.Errorf("%s was accepted: %v", c.sql, err)
			continue
		}
		if reason, _ := refused.Details.Get("reason"); c.reason != "any" && reason != c.reason {
			t.Errorf("%s: got %v", c.sql, reason)
		}
	}
	unmatched, err := CheckSQL("select 1 [[where a = :other]]", "pgsql", one)
	if err != nil || unmatched == nil {
		t.Errorf("a name in a piece was not seen: %v", err)
	}
}
