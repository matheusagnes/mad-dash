package sqlgen

import (
	"errors"
	"testing"

	"app/engine/failure"
)

func TestWhatASummaryInAFormulaRefuses(t *testing.T) {
	for text, want := range map[string]struct{ code, detail, value string }{
		`{"measures":[{"name":"x","expression":"sum(totl)"}],"metrics":["x"]}`:   {failure.UnknownField, "suggestion", "total"},
		`{"measures":[{"name":"x","expression":"sum(status)"}],"metrics":["x"]}`: {failure.InvalidExpression, "reason", "needs_number"},
		`{"measures":[{"name":"x","expression":"max(day)"},{"name":"y","expression":"coalesce(max(day), 0)"}],"metrics":["x","y"]}`: {
			failure.InvalidExpression, "reason", "date_alone"},
		`{"measures":[{"name":"x","expression":"sum(day)"}],"metrics":["x"]}`:  {failure.InvalidExpression, "reason", "needs_number"},
		`{"measures":[{"name":"x","expression":"sum(total"}],"metrics":["x"]}`: {failure.InvalidExpression, "metric", "x"},
		`{"measures":[{"name":"__md_m0","agg":"max","field":"total"},{"name":"x","expression":"sum(total) + 1"}],"metrics":["x"]}`: {
			failure.Invalid, "", ""},
		`{"dimensions":["status"],"measures":[{"name":"mean","agg":"avg","field":"total"}],"metrics":["mean"],` +
			`"steps":[{"measures":[{"name":"x","expression":"1 + avg(mean)"}],"metrics":["x"]}]}`: {failure.Calculation, "calculation", "x"},
	} {
		_, _, err := Last(Shop(t), ParseText(t, text), SQLite, nil)
		refused, ok := errors.AsType[*failure.Error](err)
		if !ok {
			t.Errorf("%s: %v", text, err)
			continue
		}
		var detail any
		if want.detail != "" {
			detail, _ = refused.Details.Get(want.detail)
		}
		if refused.Code != want.code || want.detail != "" && detail != want.value {
			t.Errorf("%s: %v %v", text, refused, detail)
		}
	}
}
