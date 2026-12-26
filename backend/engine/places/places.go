// Package places knows the states and the municipalities of Brazil: their numbers at IBGE,
// the ways that people write them, and their outlines.
package places

import (
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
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
// https://servicodados.ibge.gov.br/api/docs/malhas?versao=3 (quality "minima"), and the ones of
// the countries of Natural Earth, which are in the public domain. They are projected and rounded
// to whole units, without the islands far from the coast of Brazil. Fernando de Noronha is a
// square apart. A municipality newer than the outlines has an empty one. See make.py.
//
//go:embed outlines/*.json
var files embed.FS

const (
	// World is the map of the countries.
	World = "world"
	// micro is after the UF, or after BR, for the microregions.
	micro = "-micro"
)

// The centers come from the same service: code, latitude and longitude, with two decimals, which
// is about a kilometer.
//
//go:embed centers.csv
var centers string

var byCode = sync.OnceValue(func() map[string]Center {
	all := map[string]Center{}
	for line := range strings.Lines(centers) {
		parts := strings.Split(strings.TrimSpace(line), ",")
		latitude, first := strconv.ParseFloat(parts[1], 64)
		longitude, second := strconv.ParseFloat(parts[2], 64)
		if err := errors.Join(first, second); err != nil {
			panic(err)
		}
		all[parts[0]] = Center{latitude, longitude}
	}

	return all
})

type Center struct{ Latitude, Longitude float64 }

// CenterOf is the middle of a municipality, by its number.
func CenterOf(code string) (Center, bool) {
	center, isKnown := byCode()[code]

	return center, isKnown
}

// Municipal finds a municipality by its number alone.
func Municipal(code string) (one One, uf string, isKnown bool) {
	if len(code) != 7 {
		return one, "", false
	}
	uf, isKnown = Find(code[:2])
	if !isKnown {
		return one, "", false
	}
	one, isKnown = Of(uf).Find(code)

	return one, uf, isKnown
}

// Region is a drawing whose places have names: the municipalities or the microregions of a
// state, the countries of the world, or the shapes that an organization sent.
type Region struct {
	Key string
	// File is {"view": of the drawing, "at": where it is on Earth, "places": [[code, name,
	// outline, …]]}, for who draws it.
	File  []byte
	Frame Frame
	uf    string
	count int
	names map[string]*One
}

// Count is how many places it has.
func (r *Region) Count() int { return r.count }

// One is a place of a region.
type One struct{ Code, Name string }

// Frame puts a point of the Earth in a drawing.
type Frame struct {
	Width, Height float64
	// At is x = At[0]·longitude + At[1], and y = At[2]·latitude + At[3].
	At [4]float64
}

// StatesFrame is the one of the map of the states, which the browser has.
var StatesFrame = Frame{600, 630, [4]float64{15.3104, 1132.8367, -15.3829, 80.7488}}

// Place is not ok outside of the drawing.
func (f Frame) Place(latitude, longitude float64) (x, y float64, isInside bool) {
	x, y = f.At[0]*longitude+f.At[1], f.At[2]*latitude+f.At[3]

	return x, y, x >= 0 && x <= f.Width && y >= 0 && y <= f.Height
}

// Earth is the point of a place in the drawing.
func (f Frame) Earth(x, y float64) (latitude, longitude float64) {
	return (y - f.At[3]) / f.At[2], (x - f.At[1]) / f.At[0]
}

var regions = func() map[string]func() *Region {
	all := map[string]func() *Region{}
	add := func(key, uf string) {
		all[key] = sync.OnceValue(func() *Region {
			content, err := files.ReadFile("outlines/" + key + ".json")
			if err != nil {
				panic(err)
			}
			region, err := Read(content)
			if err != nil {
				panic(err)
			}
			region.Key, region.uf = key, uf

			return region
		})
	}
	add(World, "")
	add("BR"+micro, "")
	for _, state := range States {
		add(state.UF, state.UF)
		add(state.UF+micro, state.UF)
	}

	return all
}()

// Of gives nil for a key that is not one of Keys.
func Of(key string) *Region {
	if region := regions[key]; region != nil {
		return region()
	}

	return nil
}

// Keys are the regions to choose from, besides the states of Brazil and the ones of the
// organization.
func Keys() []string { return slices.Sorted(maps.Keys(regions)) }

// IsOwn tells whether a region is a map of an organization, and not one that everybody has.
func IsOwn(key string) bool { return key != "" && regions[key] == nil }

// Read opens a drawing.
func Read(content []byte) (*Region, error) {
	var file struct {
		View   string     `json:"view"`
		At     [4]float64 `json:"at"`
		Places [][]string `json:"places"`
	}
	if err := json.Unmarshal(content, &file); err != nil {
		return nil, fmt.Errorf("places: %w", err)
	}
	region := &Region{File: content, count: len(file.Places), names: map[string]*One{}}
	if _, err := fmt.Sscanf(file.View, "0 0 %g %g", &region.Frame.Width, &region.Frame.Height); err != nil {
		return nil, fmt.Errorf("places: the view %q: %w", file.View, err)
	}
	region.Frame.At = file.At
	for _, place := range file.Places {
		one := &One{Code: place[0], Name: place[1]}
		names := []string{one.Name}
		if len(place) > 3 {
			names = append(names, place[3:]...)
		}
		switch len(one.Code) {
		case 7: // without the digit that checks the others, as in health records
			names = append(names, one.Code[:6])
		case 5:
			names = append(names, one.Name+" "+ofCode[one.Code[:2]])
		}
		for _, name := range append(names, one.Code) {
			if name = plain(name); name == "" {
				continue
			}
			if other, isTaken := region.names[name]; isTaken && other != one {
				region.names[name] = nil // two places have it, so it says neither

				continue
			}
			region.names[name] = one
		}
	}
	for written, code := range aliases {
		if one := region.names[code]; one != nil && region.names[written] == nil {
			region.names[written] = one
		}
	}

	return region, nil
}

// ofCode are the states by their numbers.
var ofCode = func() map[string]string {
	all := map[string]string{}
	for _, state := range States {
		all[state.Code] = state.UF
	}

	return all
}()

// aliases are other ways to write a country, by its code.
var aliases = map[string]string{
	"eua": "us", "estados unidos da america": "us", "usa": "us", "america": "us", "uk": "gb", "england": "gb", "inglaterra": "gb", "gra bretanha": "gb",
	"great britain": "gb", "holanda": "nl", "holland": "nl", "russia": "ru", "coreia do sul": "kr", "south korea": "kr", "corea del sur": "kr",
	"korea": "kr", "czech republic": "cz", "republica tcheca": "cz", "republica checa": "cz", "tchequia": "cz", "costa do marfim": "ci", "ivory coast": "ci",
	"emirados arabes": "ae", "turkey": "tr", "macedonia": "mk", "birmania": "mm", "burma": "mm", "suazilandia": "sz", "swaziland": "sz", "viet nam": "vn",
	"irao": "ir", "vietname": "vn", "bielorrussia": "by", "sara ocidental": "eh", "ilhas caimao": "ky", "mauricia": "mu", "malawi": "mw", "chequia": "cz",
	"united states": "us", "turquemenistao": "tm", "republica da irlanda": "ie", "vaticano": "va", "palestina": "ps", "taiwan": "tw", "hong kong": "hk", "macau": "mo", "cape verde": "cv",
}

// Find takes a name, also with the state after it, or a code.
func (r *Region) Find(written string) (One, bool) {
	name := plain(written)
	for _, name := range []string{name, strings.TrimSuffix(name, " "+strings.ToLower(r.uf))} {
		if one := r.names[name]; one != nil {
			return *one, true
		}
	}

	return One{}, false
}

// Into is the map that is inside of a place of another one, as the municipalities of a state.
// It is not ok where there is none.
func Into(key, written string) (inside string, ok bool) {
	switch {
	case key == "":
		return Find(written)
	case key == World:
		one, _ := Of(World).Find(written)

		return "", one.Code == "BR"
	case strings.HasSuffix(key, micro):
		one, isKnown := Of(key).Find(written)
		if !isKnown {
			return "", false
		}

		return ofCode[one.Code[:2]], true
	}

	return "", false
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
