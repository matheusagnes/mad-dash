package places

import (
	"bufio"
	"cmp"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

// Postal has where each postal code of Brazil is. It comes from a file of who installs the
// program, since there is no free one that is complete, and nobody outside is ever asked.
type Postal struct{ codes []located }

type located struct {
	code                uint32
	latitude, longitude float32
}

// OpenPostal reads a file as ReadPostal does. Without a name there is no table.
func OpenPostal(name string) (*Postal, error) {
	if name == "" {
		return nil, nil
	}
	file, err := os.Open(name)
	if err != nil {
		return nil, fmt.Errorf("the postal codes: %w", err)
	}
	defer file.Close()

	return ReadPostal(file)
}

// ReadPostal reads lines of a code, a latitude and a longitude, with commas or semicolons
// between them. The first line may have names.
func ReadPostal(from io.Reader) (*Postal, error) {
	postal := &Postal{}
	lines := bufio.NewScanner(from)
	for number := 1; lines.Scan(); number++ {
		line := strings.TrimSpace(strings.TrimPrefix(lines.Text(), "\ufeff"))
		if line == "" {
			continue
		}
		parts := strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ';' || r == '\t' })
		var one located
		ok := len(parts) >= 3
		if ok {
			var latitude, longitude float64
			var isLatitude, isLongitude error
			one.code, ok = digits(parts[0])
			latitude, isLatitude = strconv.ParseFloat(strings.Trim(parts[1], `" `), 32)
			longitude, isLongitude = strconv.ParseFloat(strings.Trim(parts[2], `" `), 32)
			ok = ok && isLatitude == nil && isLongitude == nil
			one.latitude, one.longitude = float32(latitude), float32(longitude)
		}
		if !ok {
			if number == 1 {
				continue
			}

			return nil, fmt.Errorf("the postal codes: line %d is not a code, a latitude and a longitude", number)
		}
		postal.codes = append(postal.codes, one)
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("the postal codes: %w", err)
	}
	slices.SortStableFunc(postal.codes, func(a, b located) int { return cmp.Compare(a.code, b.code) })

	return postal, nil
}

// digits reads 01001-000, "01001000" and 1001000, which a spreadsheet makes of it.
func digits(written string) (uint32, bool) {
	written = strings.NewReplacer("-", "", ".", "", " ", "", `"`, "").Replace(written)
	code, err := strconv.ParseUint(written, 10, 32)

	return uint32(code), err == nil && len(written) >= 7 && len(written) <= 8
}

// Find gives where a code is. One that is not in the file is where the others with the same
// five digits are, which is a few blocks away.
func (p *Postal) Find(written string) (latitude, longitude float64, isKnown bool) {
	code, ok := digits(written)
	if !ok {
		return 0, 0, false
	}
	near := func(from, to uint32) []located {
		first, _ := slices.BinarySearchFunc(p.codes, from, func(one located, code uint32) int { return cmp.Compare(one.code, code) })
		last, _ := slices.BinarySearchFunc(p.codes, to, func(one located, code uint32) int { return cmp.Compare(one.code, code) })

		return p.codes[first:last]
	}
	found := near(code, code+1)
	if len(found) == 0 {
		found = near(code/1000*1000, code/1000*1000+1000)
	}
	for _, one := range found {
		latitude += float64(one.latitude) / float64(len(found))
		longitude += float64(one.longitude) / float64(len(found))
	}

	return latitude, longitude, len(found) > 0
}
