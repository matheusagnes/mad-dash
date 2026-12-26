// Package live is a card with something of the world: quotes and rates of the Central Bank of
// Brazil, or the weather in a municipality. It says who publishes each number, and of when it is.
package live

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"app/engine/failure"
	"app/engine/ordered"
	"app/engine/places"
)

// Card is what somebody chose to see: some quotes, or the weather in a municipality.
type Card struct {
	Quotes []string `json:"quotes,omitzero"`
	City   string   `json:"city,omitzero"` // the number at IBGE
}

// New checks what somebody chose.
func New(quotes []string, city string) (*Card, error) {
	if (city == "") == (len(quotes) == 0) {
		return nil, errors.New("Choose either quotes or a city.")
	}
	if _, _, isKnown := places.Municipal(city); city != "" && !isKnown {
		return nil, errors.New("The city is the number of a municipality of Brazil at IBGE.")
	}
	card := &Card{City: city}
	for _, name := range quotes {
		if _, isKnown := Quotes[name]; !isKnown {
			return nil, fmt.Errorf("There is no quote %q. Use some of: %s.", name, strings.Join(slices.Sorted(maps.Keys(Quotes)), ", "))
		}
		if !slices.Contains(card.Quotes, name) {
			card.Quotes = append(card.Quotes, name)
		}
	}

	return card, nil
}

// Parse reads the decoded JSON of a card.
func Parse(value any, field string) (*Card, error) {
	object, _ := value.(*ordered.Map)
	if object == nil {
		object = &ordered.Map{}
	}
	written, _ := object.Get("city")
	city, _ := written.(string)
	chosen, _ := object.Get("quotes")
	list, _ := chosen.([]any)
	quotes := make([]string, len(list))
	for i := range list {
		quotes[i], _ = list[i].(string)
	}
	card, err := New(quotes, city)
	if err != nil {
		return nil, failure.New(failure.Invalid, err.Error(), failure.Details("field", field))
	}

	return card, nil
}

// Source is who publishes the numbers, with the page about them and the license to use them.
type Source struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	License string `json:"license"`
}

var (
	centralBank = Source{"Banco Central do Brasil", "https://dadosabertos.bcb.gov.br/", "ODbL"}
	weather     = Source{"MET Norway", "https://api.met.no/doc/License", "CC BY 4.0"}
)

// Source of the numbers of the card.
func (c *Card) Source() Source {
	if c.City != "" {
		return weather
	}

	return centralBank
}
