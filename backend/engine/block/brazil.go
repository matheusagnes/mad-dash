package block

import (
	"cmp"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/places"
	"app/engine/widget"
)

// BrazilMap has the states of Brazil with a value, or the places of another region. One that is
// not there has none, which is not zero.
type BrazilMap struct {
	Header
	Region string `json:"region,omitzero"` // as in widget.Style
	// Drawing has the outlines of a map of the organization. The others are loaded apart.
	Drawing jsontext.Value `json:"drawing,omitzero"`
	Data    []Place        `json:"data"`
	Title   string         `json:"title,omitzero"`
	Unit    string         `json:"unit,omitzero"`
	Format  *model.Format  `json:"format,omitzero"`
}

type Place struct {
	UF    string  `json:"uf,omitzero"`
	Code  string  `json:"code,omitzero"` // of what is not a state, as in the drawing
	Name  string  `json:"name,omitzero"`
	Value float64 `json:"value"`
	Shade *Look   `json:"shade,omitzero"`
	K     Keys    `json:"k,omitzero"`
}

// Label is what people call it.
func (p *Place) Label() string { return cmp.Or(p.Name, p.UF) }

// region is the one of the style, or nil for the states of Brazil.
func (b *builder) region() (*places.Region, error) {
	if b.style.Region == "" {
		return nil, nil
	}
	if region := places.Of(b.style.Region); region != nil {
		return region, nil
	}
	if b.own == nil {
		return nil, failure.New(failure.InvalidWidget, "The map of this card is not there any more.", failure.Details("reason", "region_gone"))
	}

	return b.own, nil
}

// finder gives the place that a text says, in a region.
func finder(region *places.Region) func(written string) (Place, bool) {
	if region == nil {
		return func(written string) (Place, bool) {
			uf, isKnown := places.Find(written)

			return Place{UF: uf}, isKnown
		}
	}

	return func(written string) (Place, bool) {
		one, isKnown := region.Find(written)
		if region.Key == places.World {
			// In the language of the data. The drawing has the names of the others.
			one.Name = strings.TrimSpace(written)
		}

		place := Place{Code: one.Code, Name: one.Name}
		if len(region.Key) == 2 {
			place.UF = region.Key
		}

		return place, isKnown
	}
}

// IsMapped tells whether most of the names of an answer are places of the region of a map that
// nobody chose for them.
func IsMapped(data Data, region string) bool {
	label := slices.IndexFunc(data.Columns, func(column Column) bool { return column.Group })
	if label < 0 {
		return false
	}
	find, known := finder(places.Of(region)), 0
	for _, row := range data.Rows {
		if _, isKnown := find(text(row[label])); isKnown {
			known++
		}
	}

	return 2*known > len(data.Rows)
}

func (b *builder) brazil(m *widget.Map) (Block, error) {
	label, value, err := b.pair(m.LabelCol, m.ValueCol, "map.labelCol (states or other places) and map.valueCol are required for %s.")
	if err != nil {
		return nil, err
	}
	region, err := b.region()
	if err != nil {
		return nil, err
	}
	b.keep(value)
	block := &BrazilMap{Region: b.style.Region, Data: []Place{}, Title: b.style.Title, Unit: b.style.Unit, Format: b.format(value)}
	unknown, repeated := UnknownState, RepeatedState
	switch {
	case region == nil:
	case len(region.Key) == 2:
		unknown, repeated = UnknownCity, RepeatedCity
	default:
		unknown, repeated = UnknownPlace, RepeatedPlace
	}
	if b.own != nil && region == b.own {
		block.Drawing = region.File
	}
	find, found := finder(region), map[string]*Place{}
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
