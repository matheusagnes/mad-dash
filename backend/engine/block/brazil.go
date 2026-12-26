package block

import (
	"cmp"
	"maps"
	"slices"

	"app/engine/model"
	"app/engine/places"
	"app/engine/widget"
)

// BrazilMap has the states with a value, or the municipalities of one of them. One that is not
// there has none, which is not zero.
type BrazilMap struct {
	Header
	Region string        `json:"region,omitzero"` // the UF, for a map of its municipalities
	Data   []Place       `json:"data"`
	Title  string        `json:"title,omitzero"`
	Unit   string        `json:"unit,omitzero"`
	Format *model.Format `json:"format,omitzero"`
}

type Place struct {
	UF    string  `json:"uf"`
	Code  string  `json:"code,omitzero"` // of a municipality, at IBGE
	Name  string  `json:"name,omitzero"`
	Value float64 `json:"value"`
	Shade *Look   `json:"shade,omitzero"`
	K     Keys    `json:"k,omitzero"`
}

// Label is what people call it.
func (p *Place) Label() string { return cmp.Or(p.Name, p.UF) }

func (b *builder) brazil(m *widget.Map) (Block, error) {
	label, value, err := b.pair(m.LabelCol, m.ValueCol, "map.labelCol (states or municipalities) and map.valueCol are required for %s.")
	if err != nil {
		return nil, err
	}
	b.keep(value)
	block := &BrazilMap{Region: b.style.Region, Data: []Place{}, Title: b.style.Title, Unit: b.style.Unit, Format: b.format(value)}
	unknown, repeated := UnknownState, RepeatedState
	find := func(written string) (Place, bool) {
		uf, isKnown := places.Find(written)

		return Place{UF: uf}, isKnown
	}
	if region := places.Of(block.Region); region != nil {
		unknown, repeated = UnknownCity, RepeatedCity
		find = func(written string) (Place, bool) {
			one, isKnown := region.Find(block.Region, written)

			return Place{UF: block.Region, Code: one.Code, Name: one.Name}, isKnown
		}
	}
	found := map[string]*Place{}
	for _, row := range b.Rows {
		written := text(row[label])
		place, isKnown := find(written)
		if !isKnown {
			b.notice(unknown, written)
			continue
		}
		n, _ := number(row[value])
		key := place.UF + place.Code
		if same := found[key]; same != nil {
			// The same place in two ways, as SP and São Paulo.
			if block.Format != nil && block.Format.NoSum {
				b.notice(repeated, written)
			}
			same.Value = b.both(same.Value, n, block.Format)
			same.K = nil // a filter takes one of the ways, and would leave the other out
			continue
		}
		place.Value, place.K = n, b.path(row, []int{label})
		found[key] = &place
	}
	var numbers []float64
	for _, key := range slices.Sorted(maps.Keys(found)) {
		block.Data = append(block.Data, *found[key])
		numbers = append(numbers, found[key].Value)
	}
	for i, shade := range b.shades(numbers) {
		block.Data[i].Shade = shade
	}
	block.Header = b.header

	return block, nil
}
