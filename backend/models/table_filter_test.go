package models

import "testing"

func TestATableFilterReadsNames(t *testing.T) {
	for _, c := range []struct {
		filter TableFilter
		table  string
		want   bool
	}{
		{TableFilter{}, "anything", true},
		{TableFilter{Only: []string{"sales_*", "customers"}}, "Sales_2026", true},
		{TableFilter{Only: []string{"sales_*", "customers"}}, "customers", true},
		{TableFilter{Only: []string{"sales_*", "customers"}}, "customers_old", false},
		{TableFilter{Except: []string{"*_tmp", "log*"}}, "orders", true},
		{TableFilter{Except: []string{"*_tmp", "log*"}}, "orders_tmp", false},
		{TableFilter{Only: []string{"a*"}, Except: []string{"ab*"}}, "abc", false},
		{TableFilter{Only: []string{"a.c"}}, "abc", false}, // it is not a regular expression
		{TableFilter{Only: []string{"[a-z]*"}}, "abc", false},
	} {
		if got := c.filter.Keeps(c.table); got != c.want {
			t.Errorf("%+v keeps %q: %v", c.filter, c.table, got)
		}
	}
}
