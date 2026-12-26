// Package places knows the states and the municipalities of Brazil: their numbers at IBGE,
// the ways that people write them, and their outlines.
package places

import (
	"embed"
	"encoding/json/v2"
	"slices"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// State is a federative unit.
type State struct{ UF, Code, Name string }

var States = []State{
	{"RO", "11", "Rondônia"}, {"AC", "12", "Acre"}, {"AM", "13", "Amazonas"}, {"RR", "14", "Roraima"},
	{"PA", "15", "Pará"}, {"AP", "16", "Amapá"}, {"TO", "17", "Tocantins"}, {"MA", "21", "Maranhão"},
	{"PI", "22", "Piauí"}, {"CE", "23", "Ceará"}, {"RN", "24", "Rio Grande do Norte"}, {"PB", "25", "Paraíba"},
	{"PE", "26", "Pernambuco"}, {"AL", "27", "Alagoas"}, {"SE", "28", "Sergipe"}, {"BA", "29", "Bahia"},
	{"MG", "31", "Minas Gerais"}, {"ES", "32", "Espírito Santo"}, {"RJ", "33", "Rio de Janeiro"}, {"SP", "35", "São Paulo"},
	{"PR", "41", "Paraná"}, {"SC", "42", "Santa Catarina"}, {"RS", "43", "Rio Grande do Sul"}, {"MS", "50", "Mato Grosso do Sul"},
	{"MT", "51", "Mato Grosso"}, {"GO", "52", "Goiás"}, {"DF", "53", "Distrito Federal"},
}

var byName = func() map[string]string {
	names := map[string]string{}
	for _, state := range States {
		for _, name := range []string{state.UF, state.Code, state.Name, "BR-" + state.UF} {
			names[plain(name)] = state.UF
		}
	}

	return names
}()

// Find gives the UF of a state by its name, abbreviation or number.
func Find(written string) (uf string, isKnown bool) {
	uf, isKnown = byName[plain(written)]

	return uf, isKnown
}

// The outlines are the ones that IBGE publishes for free use at
// https://servicodados.ibge.gov.br/api/docs/malhas?versao=3 (quality "minima"), projected and
// rounded to whole units, without the islands far from the coast. Fernando de Noronha is a
// square apart. A municipality newer than the outlines has an empty one.
//
//go:embed outlines/*.json
var files embed.FS

type Municipality struct{ Code, Name string }

// Region is a state with its municipalities.
type Region struct {
	// File is {"view": of the drawing, "places": [[code, name, outline]]}, for who draws it.
	File  []byte
	names map[string]Municipality
}

var regions = func() map[string]func() *Region {
	all := map[string]func() *Region{}
	for _, state := range States {
		all[state.UF] = sync.OnceValue(func() *Region { return open(state.UF) })
	}

	return all
}()

// Of gives nil for something that is not a UF.
func Of(uf string) *Region {
	if region := regions[uf]; region != nil {
		return region()
	}

	return nil
}

func open(uf string) *Region {
	content, err := files.ReadFile("outlines/" + uf + ".json")
	if err != nil {
		panic(err)
	}
	var file struct {
		View   string      `json:"view"`
		Places [][3]string `json:"places"`
	}
	if err := json.Unmarshal(content, &file); err != nil {
		panic(err)
	}
	region := &Region{File: content, names: map[string]Municipality{}}
	for _, place := range file.Places {
		one := Municipality{place[0], place[1]}
		region.names[plain(one.Name)] = one
		region.names[one.Code] = one
		region.names[one.Code[:6]] = one // without the digit that checks the others, as in health records
	}

	return region
}

// Find takes a name, also with the state after it, or a number.
func (r *Region) Find(uf, written string) (Municipality, bool) {
	name := plain(written)
	if one, isKnown := r.names[name]; isKnown {
		return one, true
	}
	one, isKnown := r.names[strings.TrimSuffix(name, " "+strings.ToLower(uf))]

	return one, isKnown
}

// plain is lower case, without accents, and with one space for everything that is neither a
// letter nor a number.
func plain(name string) string {
	accents := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	bare, _, err := transform.String(accents, name)
	if err != nil {
		bare = name
	}

	return strings.Join(strings.FieldsFunc(strings.ToLower(bare), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }), " ")
}

// UFs are the states, as a list to choose from.
func UFs() []string {
	list := make([]string, len(States))
	for i, state := range States {
		list[i] = state.UF
	}
	slices.Sort(list)

	return list
}
