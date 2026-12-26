package block

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"math"
	"slices"

	"app/engine/model"
	"app/engine/places"
	"app/engine/widget"
)

// maxPins is how many points a map shows. The ones with the largest numbers stay.
const maxPins = 2000

// PointsMap has a pin for each row, or a square for the ones that are close.
type PointsMap struct {
	Header
	Region  string         `json:"region,omitzero"`  // as in BrazilMap
	Drawing jsontext.Value `json:"drawing,omitzero"` // as in BrazilMap
	Pins    []Pin          `json:"pins"`
	// Side of the squares, in the units of the drawing, or zero for pins.
	Side   float64       `json:"side,omitzero"`
	Title  string        `json:"title,omitzero"`
	Unit   string        `json:"unit,omitzero"`
	Format *model.Format `json:"format,omitzero"`
}

// Pin is at a place of the drawing: the middle of a pin, or the corner of a square.
type Pin struct {
	X     float64  `json:"x"`
	Y     float64  `json:"y"`
	Label string   `json:"label"`
	Value *float64 `json:"value,omitzero"` // nil in a map without numbers
	Count int      `json:"count,omitzero"` // of the rows in a square
	Shade *Look    `json:"shade,omitzero"`
	K     Keys     `json:"k,omitzero"`
}

type spot struct {
	latitude, longitude float64
	row                 []any
}

func (b *builder) pins(m *widget.Map) (Block, error) {
	latitude, longitude, postal := b.find(m.LatCol), b.find(m.LngCol), b.find(m.PostalCol)
	if (latitude < 0 || longitude < 0) && postal < 0 {
		return nil, refuse("map.latCol and map.lngCol, or map.postalCol, are required for %s.", b.header.Type)
	}
	region, err := b.region()
	if err != nil {
		return nil, err
	}
	label, value := b.find(m.LabelCol), b.find(m.ValueCol)
	spots := b.spots(latitude, longitude, postal)
	block := &PointsMap{Region: b.style.Region, Pins: []Pin{}, Title: b.style.Title, Unit: b.style.Unit}
	if value >= 0 {
		block.Format = b.format(value)
	}

	frame := places.StatesFrame
	isInside := func(s spot) bool { _, _, ok := frame.Place(s.latitude, s.longitude); return ok }
	switch {
	case region != nil:
		frame = region.Frame
		if region == b.own {
			block.Drawing = region.File
		}
	case slices.ContainsFunc(spots, func(s spot) bool { return !isInside(s) }):
		block.Region = places.World
		frame = places.Of(places.World).Frame
	}
	spots = slices.DeleteFunc(spots, func(s spot) bool {
		if isInside(s) {
			return false
		}
		b.notice(OutsideMap, b.said(s, label))

		return true
	})

	if b.style.Cells > 0 {
		block.Side = round(frame.Width/float64(b.style.Cells), 1)
		block.Pins = b.squares(spots, frame, block.Side, value, block.Format)
	} else {
		columns := []int{latitude, longitude, postal, label}
		for _, s := range spots {
			x, y, _ := frame.Place(s.latitude, s.longitude)
			pin := Pin{X: round(x, 1), Y: round(y, 1), Label: b.said(s, label), K: b.path(s.row, columns)}
			if n, ok := number(at(s.row, value)); ok {
				pin.Value = &n
			}
			block.Pins = append(block.Pins, pin)
		}
		// The large ones first, for the small ones to be on them.
		slices.SortStableFunc(block.Pins, func(one, other Pin) int { return cmp.Compare(size(other), size(one)) })
		for range len(block.Pins) - min(len(block.Pins), maxPins) {
			b.notice(ManyPoints, "")
		}
		block.Pins = block.Pins[:min(len(block.Pins), maxPins)]
	}
	if value >= 0 {
		numbers := make([]float64, len(block.Pins))
		for i, pin := range block.Pins {
			numbers[i] = math.NaN()
			if pin.Value != nil {
				numbers[i] = *pin.Value
			}
		}
		for i, shade := range b.shades(numbers) {
			block.Pins[i].Shade = shade
		}
	}
	block.Header = b.header

	return block, nil
}

func size(pin Pin) float64 {
	if pin.Value == nil {
		return math.Inf(-1)
	}

	return *pin.Value
}

// spots are the rows that say where they are.
func (b *builder) spots(latitude, longitude, postal int) []spot {
	var spots []spot
	for _, row := range b.Rows {
		s := spot{row: row}
		var ok, isToo bool
		if latitude >= 0 && longitude >= 0 {
			s.latitude, ok = number(row[latitude])
			s.longitude, isToo = number(row[longitude])
			// Nobody is in the sea of Guinea: it is how many systems write that they do not know.
			ok = ok && isToo && (s.latitude != 0 || s.longitude != 0)
		} else if b.postal == nil {
			b.notice(NoPostalCodes, "")

			continue
		} else {
			s.latitude, s.longitude, ok = b.postal.Find(text(row[postal]))
		}
		if !ok {
			written := ""
			if postal >= 0 {
				written = text(row[postal])
			}
			b.notice(NoPlace, written)

			continue
		}
		spots = append(spots, s)
	}

	return spots
}

func (b *builder) said(s spot, label int) string {
	if label >= 0 {
		if name := text(s.row[label]); name != "" {
			return name
		}
	}

	return fmt.Sprintf("%.4f, %.4f", s.latitude, s.longitude)
}

// squares put together the rows that are close: the sum of their numbers, or how many they are.
func (b *builder) squares(spots []spot, frame places.Frame, side float64, value int, format *model.Format) []Pin {
	found := map[[2]int]*Pin{}
	pins := []Pin{}
	var order [][2]int
	for _, s := range spots {
		n, ok := 0.0, true
		if value >= 0 {
			if n, ok = number(at(s.row, value)); !ok {
				b.notice(NoNumber, "")

				continue
			}
		}
		x, y, _ := frame.Place(s.latitude, s.longitude)
		cell := [2]int{int(x / side), int(y / side)}
		pin := found[cell]
		if pin == nil {
			pin = &Pin{X: round(float64(cell[0])*side, 1), Y: round(float64(cell[1])*side, 1)}
			latitude, longitude := frame.Earth(pin.X+side/2, pin.Y+side/2)
			pin.Label = fmt.Sprintf("%.2f, %.2f", latitude, longitude)
			found[cell], order = pin, append(order, cell)
			if value >= 0 {
				pin.Value = &n
			}
		} else if value >= 0 {
			*pin.Value = b.both(*pin.Value, n, format)
		}
		pin.Count++
	}
	for _, cell := range order {
		pins = append(pins, *found[cell])
	}
	if value < 0 {
		numbers := make([]float64, len(pins))
		for i, pin := range pins {
			numbers[i] = float64(pin.Count)
		}
		for i, shade := range b.shades(numbers) {
			pins[i].Shade = shade
		}
	}

	return pins
}
