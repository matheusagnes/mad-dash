package live

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"
	"time"

	"app/engine/block"
	"app/engine/ordered"
	"app/engine/places"
)

func at(text string) time.Time {
	moment, err := time.Parse(time.RFC3339, text)
	if err != nil {
		panic(err)
	}

	return moment
}

func TestACardIsEitherQuotesOrACity(t *testing.T) {
	for text, isGood := range map[string]bool{
		`{"quotes":["usd","selic","usd"]}`:    true,
		`{"city":"4305108"}`:                  true,
		`{"quotes":["usd"],"city":"4305108"}`: false,
		`{"quotes":["dogecoin"]}`:             false,
		`{"quotes":[1]}`:                      false,
		`{"city":"4300000"}`:                  false,
		`{"city":"43051"}`:                    false,
		`{"city":"https://example.com"}`:      false,
		`{}`:                                  false, `[]`: false, `null`: false,
	} {
		value, err := ordered.Decode([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if card, err := Parse(value, "live"); (err == nil) != isGood || isGood && len(card.Quotes) == 3 {
			t.Errorf("%s gives %+v %v", text, card, err)
		}
	}
}

func TestEveryQuoteAndEverySkyHasItsWords(t *testing.T) {
	for language, words := range languages {
		for name := range Quotes {
			if words.quotes[name] == "" {
				t.Errorf("%s has no %s", language, name)
			}
		}
		for _, sky := range skies {
			if words.skies[sky] == "" {
				t.Errorf("%s has no %s", language, sky)
			}
		}
	}
	if got := wordsOf("pt-BR").sky("heavyrainshowersandthunder_day"); got != "Trovoada" {
		t.Error(got)
	}
}

func TestEveryMunicipalityWithAnOutlineHasACenter(t *testing.T) {
	missing := 0
	for _, state := range places.States {
		var file struct{ Places [][3]string }
		if err := json.Unmarshal(places.Of(state.UF).File, &file, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}
		for _, place := range file.Places {
			center, isKnown := places.CenterOf(place[0])
			if !isKnown {
				missing++
			} else if center.Latitude < -34 || center.Latitude > 6 || center.Longitude < -74 || center.Longitude > -32 {
				t.Errorf("%s is at %+v", place[1], center)
			}
		}
	}
	if missing > 1 { // the newest one, which IBGE has not drawn yet
		t.Errorf("%d have no center", missing)
	}
}

func items(t *testing.T, drawn *block.KPIs) string {
	t.Helper()
	var all []string
	for _, item := range drawn.Items {
		line := item.Label + ": " + item.Value + " (" + item.Sub + ")"
		for _, before := range item.Comparisons {
			line += fmt.Sprintf(" [%s %s]", before.Label, before.Value)
		}
		all = append(all, line)
	}

	return strings.ReplaceAll(strings.Join(all, "\n"), "\u00a0", " ")
}

func TestQuotesHaveTheirDatesAndTheirSource(t *testing.T) {
	now := at("2026-12-26T12:00:00-03:00")
	readings := map[string]*Reading{}
	for name, answer := range map[string]string{
		"usd": `[{"data":"23/12/2026","valor":"5.6568"},{"data":"24/12/2026","valor":"5.6779"}]`,
		// Decided for the days to come, and from the newest to the oldest.
		"selic": `[{"data":"27/01/2027","valor":"14.00"},{"data":"26/12/2026","valor":"13.75"},{"data":"25/12/2026","valor":"13.75"}]`,
		"ipca":  `[{"data":"01/10/2026","valor":"0.14"},{"data":"01/11/2026","valor":"0.36"}]`,
	} {
		reading, err := ReadSeries([]byte(answer), now)
		if err != nil {
			t.Fatal(name, err)
		}
		readings[name] = reading
	}
	card := &Card{Quotes: []string{"ipca", "usd", "selic", "eur"}}
	want := `IPCA no mês: 0.0036 (nov 2026 · Banco Central do Brasil) [out 2026 0.0014]
Dólar (venda): 5.6779 (24/12/2026 · Banco Central do Brasil) [23/12/2026 5.6568]
Selic (meta ao ano): 0.1375 (26/12/2026 · Banco Central do Brasil)
Euro (venda):  ()`
	if got := items(t, card.QuotesBlock("pt-BR", readings)); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	for _, answer := range []string{`[]`, `<html>`, `[{"data":"01/01/2027","valor":"1"}]`, `[{"data":"x","valor":"y"}]`} {
		if reading, err := ReadSeries([]byte(answer), now); err == nil {
			t.Errorf("%s gives %+v", answer, reading)
		}
	}
}

func TestTheWeatherIsOfTheHoursOfTheReader(t *testing.T) {
	hour := func(at string, degree float64, sky string, rain float64) string {
		return fmt.Sprintf(`{"time":%q,"data":{"instant":{"details":{"air_temperature":%v,"wind_speed":5}},"next_1_hours":{"summary":{"symbol_code":%q},"details":{"precipitation_amount":%v}}}}`, at, degree, sky, rain)
	}
	answer := `{"properties":{"timeseries":[` + strings.Join([]string{
		hour("2026-12-26T12:00:00Z", 20, "clearsky_day", 9), // it is over
		hour("2026-12-26T15:00:00Z", 31.4, "lightrainshowers_day", 1.5),
		hour("2026-12-26T16:00:00Z", 28, "rain", 2),
		hour("2026-12-27T02:00:00Z", 18.6, "cloudy", 0), // still the 26th in Brazil
		hour("2026-12-27T15:00:00Z", 25, "cloudy", 0),
		`{"time":"2026-12-28T12:00:00Z","data":{"instant":{"details":{"air_temperature":22,"wind_speed":1}},"next_6_hours":{"summary":{"symbol_code":"fog"},"details":{"precipitation_amount":3}}}}`,
		`{"time":"2026-12-28T18:00:00Z","data":{"instant":{"details":{"air_temperature":24,"wind_speed":1}}}}`,
		hour("2027-01-04T12:00:00Z", 99, "fair", 99), // too far
	}, ",") + `]}}`
	now := at("2026-12-26T12:40:00-03:00")
	forecast, err := ReadForecast([]byte(answer), now)
	if err != nil {
		t.Fatal(err)
	}
	card := &Card{City: "4305108"}
	want := `Caxias do Sul (RS): 31 °C (Chuva fraca · vento 18 km/h · 12:00 · MET Norway)
Hoje: 19 – 31 °C (3,5 mm de chuva)
Amanhã: 25 – 25 °C (0,0 mm de chuva)
seg., 28/12: 22 – 24 °C (3,0 mm de chuva)`
	if got := items(t, card.WeatherBlock("pt-BR", forecast, now)); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if _, err := ReadForecast([]byte(`{"properties":{"timeseries":[]}}`), now); err == nil {
		t.Error("nothing is a forecast")
	}
}
