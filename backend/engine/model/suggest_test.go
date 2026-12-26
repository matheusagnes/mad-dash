package model

import "testing"

func TestSuggest(t *testing.T) {
	names := []string{"revenue", "Orders", "order_date", "orders"}
	for name, want := range map[string]string{
		"revenu": "revenue", "ordres": "Orders", "orderdate": "order_date", "REVENUE": "revenue", "country": "", "": "",
	} {
		if got := Suggest(name, names); got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
}
