package block

import (
	"maps"
	"slices"
	"strings"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
	"unicode"

	"app/engine/model"
	"app/engine/widget"
)

// BrazilMap has the states with a value. One that is not there has none, which is not zero.
type BrazilMap struct {
	Header
	Data   []State       `json:"data"`
	Title  string        `json:"title,omitzero"`
	Unit   string        `json:"unit,omitzero"`
	Format *model.Format `json:"format,omitzero"`
}

type State struct {
	UF    string  `json:"uf"`
	Value float64 `json:"value"`
	Shade *Look   `json:"shade,omitzero"`
	K     Keys    `json:"k,omitzero"`
}

// states are the federative units, with their number at IBGE.
var states = []struct{ uf, code, name string }{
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
	for _, state := range states {
		for _, name := range []string{state.uf, state.code, plainName(state.name), "BR-" + state.uf} {
			names[strings.ToLower(name)] = state.uf
		}
	}

	return names
}()

// plainName is lower case, without accents nor extra spaces.
func plainName(name string) string {
	accents := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	plain, _, err := transform.String(accents, name)
	if err != nil {
		plain = name
	}

	return strings.ToLower(strings.Join(strings.Fields(plain), " "))
}

func (b *builder) brazil(m *widget.Map) (Block, error) {
	label, value, err := b.pair(m.LabelCol, m.ValueCol, "map.labelCol (states) and map.valueCol are required for %s.")
	if err != nil {
		return nil, err
	}
	b.keep(value)
	block := &BrazilMap{Data: []State{}, Title: b.style.Title, Unit: b.style.Unit, Format: b.format(value)}
	found := map[string]*State{}
	for _, row := range b.Rows {
		written := text(row[label])
		uf, known := byName[plainName(written)]
		if !known {
			b.notice(UnknownState, written)
			continue
		}
		n, _ := number(row[value])
		if state := found[uf]; state != nil {
			// The same state in two ways, as SP and São Paulo.
			if block.Format != nil && block.Format.NoSum {
				b.notice(RepeatedState, written)
			}
			state.Value = b.both(state.Value, n, block.Format)
			state.K = nil // a filter takes one of the ways, and would leave the other out
			continue
		}
		found[uf] = &State{UF: uf, Value: n, K: b.path(row, []int{label})}
	}
	var numbers []float64
	for _, uf := range slices.Sorted(maps.Keys(found)) {
		block.Data = append(block.Data, *found[uf])
		numbers = append(numbers, found[uf].Value)
	}
	for i, shade := range b.shades(numbers) {
		block.Data[i].Shade = shade
	}
	block.Header = b.header

	return block, nil
}
