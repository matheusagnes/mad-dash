package locale

import (
	"testing"
	"time"

	"app/engine/model"
)

func TestPrefixesMultipliersAndDurations(t *testing.T) {
	format := func(kind string, options model.FormatOptions) *model.Format {
		return &model.Format{Kind: kind, FormatOptions: options}
	}
	in := func(unit model.TimeUnit) *model.Format { return format("duration", model.FormatOptions{Unit: unit}) }
	for _, c := range []struct {
		format *model.Format
		value  float64
		pt, en string
	}{
		{format("number", model.FormatOptions{Prefix: "~", Suffix: " kg", Decimals: new(1)}), -1234.5, "~-1.234,5 kg", "~-1,234.5 kg"},
		{format("currency", model.FormatOptions{Currency: "BRL", Scale: new(0.01)}), 1005, "R$\u00a010,05", "R$10.05"},
		{format("number", model.FormatOptions{Scale: new(0.1)}), 3, "0,30", "0.30"},
		{in(""), 0, "0 s", "0 s"},
		{in(""), 0.25, "250 ms", "250 ms"},
		{in(""), 12.34, "12,3 s", "12.3 s"},
		{in(""), 59.7, "1 min", "1 min"},
		{in(""), 750, "12 min 30 s", "12 min 30 s"},
		{in(""), 3599.6, "1 h", "1 h"},
		{in("minutes"), -205, "-3 h 25 min", "-3 h 25 min"},
		{in("hours"), 23.999, "1 d", "1 d"},
		{in("days"), 1234.5, "1.234 d 12 h", "1,234 d 12 h"},
		{in("milliseconds"), 1500, "1,5 s", "1.5 s"},
	} {
		if pt, en := Of("pt-BR").Number(c.value, c.format), Of("en").Number(c.value, c.format); pt != c.pt || en != c.en {
			t.Errorf("%v %+v: got %q and %q, want %q and %q", c.value, c.format.FormatOptions, pt, en, c.pt, c.en)
		}
	}
}

// The texts are the ones of Intl.NumberFormat with the options the studio gives it.
func TestNumbersAreWrittenAsInTheStudio(t *testing.T) {
	for _, c := range []struct {
		format     *model.Format
		value      float64
		pt, en, es string
	}{
		{nil, 0, "0", "0", "0"},
		{nil, 5, "5", "5", "5"},
		{nil, -5, "-5", "-5", "-5"},
		{nil, 1234.5, "1.234,50", "1,234.50", "1234,50"},
		{nil, 12345.678, "12.345,68", "12,345.68", "12.345,68"},
		{nil, -1234567.891, "-1.234.567,89", "-1,234,567.89", "-1.234.567,89"},
		{nil, 0.125, "0,13", "0.13", "0,13"},
		{nil, 1.005, "1,01", "1.01", "1,01"},
		{nil, 0.4267, "0,43", "0.43", "0,43"},
		{nil, 999.995, "1.000,00", "1,000.00", "1000,00"},
		{nil, 1e-07, "0,00", "0.00", "0,00"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "BRL"}}, 0, "R$\u00a00,00", "R$0.00", "0,00\u00a0BRL"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "BRL"}}, 5, "R$\u00a05,00", "R$5.00", "5,00\u00a0BRL"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "BRL"}}, -5, "-R$\u00a05,00", "-R$5.00", "-5,00\u00a0BRL"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "BRL"}}, 1234.5, "R$\u00a01.234,50", "R$1,234.50", "1234,50\u00a0BRL"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "BRL"}}, 12345.678, "R$\u00a012.345,68", "R$12,345.68", "12.345,68\u00a0BRL"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "BRL"}}, -1234567.891, "-R$\u00a01.234.567,89", "-R$1,234,567.89", "-1.234.567,89\u00a0BRL"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "BRL"}}, 0.125, "R$\u00a00,13", "R$0.13", "0,13\u00a0BRL"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "BRL"}}, 1.005, "R$\u00a01,01", "R$1.01", "1,01\u00a0BRL"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "BRL"}}, 0.4267, "R$\u00a00,43", "R$0.43", "0,43\u00a0BRL"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "BRL"}}, 999.995, "R$\u00a01.000,00", "R$1,000.00", "1000,00\u00a0BRL"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "BRL"}}, 1e-07, "R$\u00a00,00", "R$0.00", "0,00\u00a0BRL"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "USD"}}, 0, "US$\u00a00,00", "$0.00", "0,00\u00a0US$"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "USD"}}, 5, "US$\u00a05,00", "$5.00", "5,00\u00a0US$"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "USD"}}, -5, "-US$\u00a05,00", "-$5.00", "-5,00\u00a0US$"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "USD"}}, 1234.5, "US$\u00a01.234,50", "$1,234.50", "1234,50\u00a0US$"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "USD"}}, 12345.678, "US$\u00a012.345,68", "$12,345.68", "12.345,68\u00a0US$"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "USD"}}, -1234567.891, "-US$\u00a01.234.567,89", "-$1,234,567.89", "-1.234.567,89\u00a0US$"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "USD"}}, 0.125, "US$\u00a00,13", "$0.13", "0,13\u00a0US$"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "USD"}}, 1.005, "US$\u00a01,01", "$1.01", "1,01\u00a0US$"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "USD"}}, 0.4267, "US$\u00a00,43", "$0.43", "0,43\u00a0US$"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "USD"}}, 999.995, "US$\u00a01.000,00", "$1,000.00", "1000,00\u00a0US$"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "USD"}}, 1e-07, "US$\u00a00,00", "$0.00", "0,00\u00a0US$"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "EUR"}}, 0, "€\u00a00,00", "€0.00", "0,00\u00a0€"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "EUR"}}, 5, "€\u00a05,00", "€5.00", "5,00\u00a0€"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "EUR"}}, -5, "-€\u00a05,00", "-€5.00", "-5,00\u00a0€"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "EUR"}}, 1234.5, "€\u00a01.234,50", "€1,234.50", "1234,50\u00a0€"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "EUR"}}, 12345.678, "€\u00a012.345,68", "€12,345.68", "12.345,68\u00a0€"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "EUR"}}, -1234567.891, "-€\u00a01.234.567,89", "-€1,234,567.89", "-1.234.567,89\u00a0€"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "EUR"}}, 0.125, "€\u00a00,13", "€0.13", "0,13\u00a0€"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "EUR"}}, 1.005, "€\u00a01,01", "€1.01", "1,01\u00a0€"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "EUR"}}, 0.4267, "€\u00a00,43", "€0.43", "0,43\u00a0€"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "EUR"}}, 999.995, "€\u00a01.000,00", "€1,000.00", "1000,00\u00a0€"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "EUR"}}, 1e-07, "€\u00a00,00", "€0.00", "0,00\u00a0€"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "JPY"}}, 0, "JP¥\u00a00", "¥0", "0\u00a0JPY"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "JPY"}}, 5, "JP¥\u00a05", "¥5", "5\u00a0JPY"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "JPY"}}, -5, "-JP¥\u00a05", "-¥5", "-5\u00a0JPY"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "JPY"}}, 1234.5, "JP¥\u00a01.235", "¥1,235", "1235\u00a0JPY"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "JPY"}}, 12345.678, "JP¥\u00a012.346", "¥12,346", "12.346\u00a0JPY"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "JPY"}}, -1234567.891, "-JP¥\u00a01.234.568", "-¥1,234,568", "-1.234.568\u00a0JPY"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "JPY"}}, 0.125, "JP¥\u00a00", "¥0", "0\u00a0JPY"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "JPY"}}, 1.005, "JP¥\u00a01", "¥1", "1\u00a0JPY"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "JPY"}}, 0.4267, "JP¥\u00a00", "¥0", "0\u00a0JPY"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "JPY"}}, 999.995, "JP¥\u00a01.000", "¥1,000", "1000\u00a0JPY"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "JPY"}}, 1e-07, "JP¥\u00a00", "¥0", "0\u00a0JPY"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "CHF"}}, 0, "CHF\u00a00,00", "CHF\u00a00.00", "0,00\u00a0CHF"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "CHF"}}, 5, "CHF\u00a05,00", "CHF\u00a05.00", "5,00\u00a0CHF"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "CHF"}}, -5, "-CHF\u00a05,00", "-CHF\u00a05.00", "-5,00\u00a0CHF"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "CHF"}}, 1234.5, "CHF\u00a01.234,50", "CHF\u00a01,234.50", "1234,50\u00a0CHF"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "CHF"}}, 12345.678, "CHF\u00a012.345,68", "CHF\u00a012,345.68", "12.345,68\u00a0CHF"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "CHF"}}, -1234567.891, "-CHF\u00a01.234.567,89", "-CHF\u00a01,234,567.89", "-1.234.567,89\u00a0CHF"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "CHF"}}, 0.125, "CHF\u00a00,13", "CHF\u00a00.13", "0,13\u00a0CHF"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "CHF"}}, 1.005, "CHF\u00a01,01", "CHF\u00a01.01", "1,01\u00a0CHF"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "CHF"}}, 0.4267, "CHF\u00a00,43", "CHF\u00a00.43", "0,43\u00a0CHF"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "CHF"}}, 999.995, "CHF\u00a01.000,00", "CHF\u00a01,000.00", "1000,00\u00a0CHF"},
		{&model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "CHF"}}, 1e-07, "CHF\u00a00,00", "CHF\u00a00.00", "0,00\u00a0CHF"},
		{&model.Format{Kind: "percent"}, 0, "0%", "0%", "0\u00a0%"},
		{&model.Format{Kind: "percent"}, 5, "500%", "500%", "500\u00a0%"},
		{&model.Format{Kind: "percent"}, -5, "-500%", "-500%", "-500\u00a0%"},
		{&model.Format{Kind: "percent"}, 1234.5, "123.450%", "123,450%", "123.450\u00a0%"},
		{&model.Format{Kind: "percent"}, 12345.678, "1.234.567,8%", "1,234,567.8%", "1.234.567,8\u00a0%"},
		{&model.Format{Kind: "percent"}, -1234567.891, "-123.456.789,1%", "-123,456,789.1%", "-123.456.789,1\u00a0%"},
		{&model.Format{Kind: "percent"}, 0.125, "12,5%", "12.5%", "12,5\u00a0%"},
		{&model.Format{Kind: "percent"}, 1.005, "100,5%", "100.5%", "100,5\u00a0%"},
		{&model.Format{Kind: "percent"}, 0.4267, "42,7%", "42.7%", "42,7\u00a0%"},
		{&model.Format{Kind: "percent"}, 999.995, "99.999,5%", "99,999.5%", "99.999,5\u00a0%"},
		{&model.Format{Kind: "percent"}, 1e-07, "0%", "0%", "0\u00a0%"},
		{&model.Format{Kind: "number", FormatOptions: model.FormatOptions{Decimals: new(3)}}, 0, "0,000", "0.000", "0,000"},
		{&model.Format{Kind: "number", FormatOptions: model.FormatOptions{Decimals: new(3)}}, 5, "5,000", "5.000", "5,000"},
		{&model.Format{Kind: "number", FormatOptions: model.FormatOptions{Decimals: new(3)}}, -5, "-5,000", "-5.000", "-5,000"},
		{&model.Format{Kind: "number", FormatOptions: model.FormatOptions{Decimals: new(3)}}, 1234.5, "1.234,500", "1,234.500", "1234,500"},
		{&model.Format{Kind: "number", FormatOptions: model.FormatOptions{Decimals: new(3)}}, 12345.678, "12.345,678", "12,345.678", "12.345,678"},
		{&model.Format{Kind: "number", FormatOptions: model.FormatOptions{Decimals: new(3)}}, -1234567.891, "-1.234.567,891", "-1,234,567.891", "-1.234.567,891"},
		{&model.Format{Kind: "number", FormatOptions: model.FormatOptions{Decimals: new(3)}}, 0.125, "0,125", "0.125", "0,125"},
		{&model.Format{Kind: "number", FormatOptions: model.FormatOptions{Decimals: new(3)}}, 1.005, "1,005", "1.005", "1,005"},
		{&model.Format{Kind: "number", FormatOptions: model.FormatOptions{Decimals: new(3)}}, 0.4267, "0,427", "0.427", "0,427"},
		{&model.Format{Kind: "number", FormatOptions: model.FormatOptions{Decimals: new(3)}}, 999.995, "999,995", "999.995", "999,995"},
		{&model.Format{Kind: "number", FormatOptions: model.FormatOptions{Decimals: new(3)}}, 1e-07, "0,000", "0.000", "0,000"},
		{&model.Format{Kind: "currency"}, 0, "0", "0", "0"},
		{&model.Format{Kind: "currency"}, 5, "5", "5", "5"},
		{&model.Format{Kind: "currency"}, -5, "-5", "-5", "-5"},
		{&model.Format{Kind: "currency"}, 1234.5, "1.234,50", "1,234.50", "1234,50"},
		{&model.Format{Kind: "currency"}, 12345.678, "12.345,68", "12,345.68", "12.345,68"},
		{&model.Format{Kind: "currency"}, -1234567.891, "-1.234.567,89", "-1,234,567.89", "-1.234.567,89"},
		{&model.Format{Kind: "currency"}, 0.125, "0,13", "0.13", "0,13"},
		{&model.Format{Kind: "currency"}, 1.005, "1,01", "1.01", "1,01"},
		{&model.Format{Kind: "currency"}, 0.4267, "0,43", "0.43", "0,43"},
		{&model.Format{Kind: "currency"}, 999.995, "1.000,00", "1,000.00", "1000,00"},
		{&model.Format{Kind: "currency"}, 1e-07, "0,00", "0.00", "0,00"},
		{&model.Format{Kind: "percent", FormatOptions: model.FormatOptions{Decimals: new(0)}}, 0, "0%", "0%", "0\u00a0%"},
		{&model.Format{Kind: "percent", FormatOptions: model.FormatOptions{Decimals: new(0)}}, 5, "500%", "500%", "500\u00a0%"},
		{&model.Format{Kind: "percent", FormatOptions: model.FormatOptions{Decimals: new(0)}}, -5, "-500%", "-500%", "-500\u00a0%"},
		{&model.Format{Kind: "percent", FormatOptions: model.FormatOptions{Decimals: new(0)}}, 1234.5, "123.450%", "123,450%", "123.450\u00a0%"},
		{&model.Format{Kind: "percent", FormatOptions: model.FormatOptions{Decimals: new(0)}}, 12345.678, "1.234.568%", "1,234,568%", "1.234.568\u00a0%"},
		{&model.Format{Kind: "percent", FormatOptions: model.FormatOptions{Decimals: new(0)}}, -1234567.891, "-123.456.789%", "-123,456,789%", "-123.456.789\u00a0%"},
		{&model.Format{Kind: "percent", FormatOptions: model.FormatOptions{Decimals: new(0)}}, 0.125, "13%", "13%", "13\u00a0%"},
		{&model.Format{Kind: "percent", FormatOptions: model.FormatOptions{Decimals: new(0)}}, 1.005, "101%", "101%", "101\u00a0%"},
		{&model.Format{Kind: "percent", FormatOptions: model.FormatOptions{Decimals: new(0)}}, 0.4267, "43%", "43%", "43\u00a0%"},
		{&model.Format{Kind: "percent", FormatOptions: model.FormatOptions{Decimals: new(0)}}, 999.995, "100.000%", "100,000%", "100.000\u00a0%"},
		{&model.Format{Kind: "percent", FormatOptions: model.FormatOptions{Decimals: new(0)}}, 1e-07, "0%", "0%", "0\u00a0%"},
	} {
		for language, want := range map[string]string{"pt-BR": c.pt, "pt_BR": c.pt, "en": c.en, "": c.en, "es": c.es} {
			if got := Of(language).Number(c.value, c.format); got != want {
				t.Errorf("%v as %+v in %q: got %q instead of %q", c.value, c.format, language, got, want)
			}
		}
	}
}

func TestExact(t *testing.T) {
	for value, want := range map[float64]string{
		1500: "1.500", 12.5: "12,5", 99.996: "99,996", 0.0000004: "0", -0.1234567: "-0,123457", 999.9999999: "1.000", 1e14: "100.000.000.000.000",
	} {
		if got := Of("pt-BR").Exact(value); got != want {
			t.Errorf("%v: got %q", value, got)
		}
	}
	if got := Of("pt-BR").Percent(-31.666); got != "-31,666%" {
		t.Errorf("got %q", got)
	}
	if got := Of("es").Percent(25); got != "25\u00a0%" {
		t.Errorf("got %q", got)
	}
}

func TestNumbersThatAreNames(t *testing.T) {
	for _, c := range []struct {
		format     model.Format
		value      float64
		pt, en, es string
	}{
		{model.Format{Kind: model.Weekday}, 1, "segunda-feira", "Monday", "lunes"},
		{model.Format{Kind: model.Weekday}, 7, "domingo", "Sunday", "domingo"},
		{model.Format{Kind: model.Weekday}, 8, "8", "8", "8"},
		{model.Format{Kind: model.Month}, 3, "março", "March", "marzo"},
		{model.Format{Kind: model.Hour}, 9, "09:00", "09:00", "09:00"},
		{model.Format{Kind: model.Range, Step: 1000}, 2000, "2.000 – 3.000", "2,000 – 3,000", "2000 – 3000"},
		{model.Format{Kind: model.Range, Step: 0.1}, 0.2, "0,2 – 0,3", "0.2 – 0.3", "0,2 – 0,3"},
	} {
		for language, want := range map[string]string{"pt-BR": c.pt, "en": c.en, "es": c.es} {
			if got := Of(language).Number(c.value, &c.format); got != want {
				t.Errorf("%s: got %q instead of %q", language, got, want)
			}
		}
	}
}

func TestDates(t *testing.T) {
	saoPaulo, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 25, 18, 57, 31, 0, time.UTC)
	for got, want := range map[string]string{
		Of("en").Moment(at):                       "Fri, Dec 25, 2026 6:57 PM UTC",
		Of("pt-BR").Moment(at.In(saoPaulo)):       "25/12/2026 15:57 UTC-03",
		Of("es").Date("2026-07-21"):               "21/07/2026",
		Of("en").Date("2026-07-21"):               "Jul 21, 2026",
		Of("en").Date("2026-07"):                  "Jul 2026",
		Of("pt-BR").Date("2026-07-21 00:00:00"):   "21/07/2026",
		Of("pt-BR").Date("2026-07-21T10:30:00Z"):  "21/07/2026 10:30:00Z",
		Of("pt-BR").Date("2026-02-30"):            "2026-02-30",
		Of("pt-BR").Date("2026-07-21 and before"): "2026-07-21 and before",
		Of("pt-BR").Date("Norte"):                 "Norte",
	} {
		if got != want {
			t.Errorf("got %q instead of %q", got, want)
		}
	}
}

// The texts are the ones of Intl.DateTimeFormat, through formatDate of the frontend.
func TestTheDatesOfATableAreAsOnTheScreen(t *testing.T) {
	for style, want := range map[model.DateStyle][3]string{
		"":           {"09/01/2026", "01/09/2026", "01/09/2026"},
		"medium":     {"Sep 1, 2026", "1 set 2026", "1 sept 2026"},
		"long":       {"September 1, 2026", "1 de setembro de 2026", "1 de septiembre de 2026"},
		"weekday":    {"Tue, 09/01", "ter., 01/09", "mar, 01/09"},
		"day_month":  {"Sep 01", "01 set", "01 sept"},
		"month":      {"Sep 2026", "set 2026", "sept 2026"},
		"month_long": {"September 2026", "setembro de 2026", "septiembre de 2026"},
		"quarter":    {"Q3 2026", "T3 2026", "T3 2026"},
		"year":       {"2026", "2026", "2026"},
	} {
		for i, language := range []string{"en", "pt-BR", "es"} {
			if got := Of(language).Styled("2026-09-01", style); got != want[i] {
				t.Errorf("%s %s: got %q instead of %q", language, style, got, want[i])
			}
		}
	}
	for text, want := range map[string]string{
		"2026-09": "01/09/2026", "2026-09-01 10:30:59": "01/09/2026 10:30", "2026-09-01T00:00:00": "01/09/2026", "Norte": "Norte", "": "", "2026-13-01": "2026-13-01",
	} {
		if got := Of("pt-BR").Styled(text, "short"); got != want {
			t.Errorf("got %q instead of %q", got, want)
		}
	}
}

// The texts are the ones of Intl in the browser for "fr".
func TestFrench(t *testing.T) {
	french := Of("fr-CA")
	euros := &model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "EUR"}}
	dollars := &model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "USD"}}
	at := time.Date(2026, 2, 9, 15, 4, 0, 0, time.UTC)
	for _, c := range []struct{ got, want string }{
		{french.Number(1234.5, nil), "1\u202f234,50"},
		{french.Number(-1234.5, euros), "-1\u202f234,50\u00a0€"},
		{french.Number(1234.5, dollars), "1\u202f234,50\u00a0$US"},
		{french.Percent(12.3), "12,3\u00a0%"},
		{french.Number(1, &model.Format{Kind: model.Weekday}), "lundi"},
		{french.Date("2026-02-09"), "09/02/2026"},
		{french.Moment(at), "09/02/2026 15:04 UTC"},
		{french.Styled("2026-02-09", "medium"), "9 févr 2026"},
		{french.Styled("2026-02-09", "long"), "9 février 2026"},
		{french.Styled("2026-02-09", "weekday"), "lun. 09/02"},
		{french.Styled("2026-02-09", "day_month"), "09 févr"},
		{french.Styled("2026-02-09", "month_long"), "février 2026"},
		{french.Styled("2026-02-09", "quarter"), "T1 2026"},
		{french.With(Formats{Dates: "ymd"}).Styled("2026-02-09", "weekday"), "lun. 02-09"},
	} {
		if c.got != c.want {
			t.Errorf("got %q instead of %q", c.got, c.want)
		}
	}
}
