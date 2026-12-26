package locale

import (
	"testing"
	"time"

	"app/engine/model"
)

// The texts are the ones of frontend/src/shared/formats.test.ts.
func TestTheFormatsOfAnOrganization(t *testing.T) {
	as := func(language string, formats Formats) Locale { return Of(language).With(formats) }
	money := &model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "USD"}}
	at := time.Date(2026, 12, 31, 18, 5, 0, 0, time.UTC)
	for _, c := range []struct{ got, want string }{
		{as("en", Formats{Numbers: "point"}).Number(1234.5, nil), "1.234,50"},
		{as("es", Formats{Numbers: "point"}).Number(1234.5, nil), "1.234,50"},
		{as("pt-BR", Formats{Numbers: "comma"}).Number(-1234.5, nil), "-1,234.50"},
		{as("en", Formats{Numbers: "space"}).Number(1234.5, nil), "1\u00a0234,50"},
		{as("en", Formats{Numbers: "point"}).Number(1234.5, money), "$1.234,50"},
		{as("pt-BR", Formats{Numbers: "comma"}).Number(1234.5, money), "US$\u00a01,234.50"},
		{as("en", Formats{Dates: "dmy"}).Styled("2026-12-31", "short"), "31/12/2026"},
		{as("en", Formats{Dates: "dmy"}).Styled("2026-12-31", "weekday"), "Thu, 31/12"},
		{as("en", Formats{Dates: "dmy"}).Styled("2026-12-31", "medium"), "Dec 31, 2026"},
		{as("pt-BR", Formats{Dates: "ymd"}).Date("2026-12-31"), "2026-12-31"},
		{as("pt-BR", Formats{Dates: "dmy-dots"}).Styled("2026-12-31", "weekday"), "qui., 31.12"},
		{as("en", Formats{Dates: "ymd"}).Moment(at), "2026-12-31 6:05 PM UTC"},
		{as("pt-BR", Formats{Dates: "mdy"}).Moment(at), "12/31/2026 18:05 UTC"},
		// What was not chosen, and what nobody may choose, is as in the language.
		{as("pt-BR", Formats{Dates: "words", Numbers: "words"}).Number(1234.5, nil), "1.234,50"},
		{as("en", Formats{Numbers: "point"}).Date("2026-12-31"), Of("en").Date("2026-12-31")},
	} {
		if c.got != c.want {
			t.Errorf("got %q instead of %q", c.got, c.want)
		}
	}
	// Another organization still has the ones of the language.
	if got := Of("en").Styled("2026-12-31", "short"); got != "12/31/2026" {
		t.Errorf("the language itself changed: %q", got)
	}
}
