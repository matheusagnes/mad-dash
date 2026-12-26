package look

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var hex = regexp.MustCompile(`\A#[0-9a-fA-F]{6}\z`)

// IsColor tells whether a text is a color as every place that draws reads it.
func IsColor(text string) bool { return hex.MatchString(text) }

type rgb [3]float64 // from 0 to 255

func parse(color string) (c rgb) {
	for i := range c {
		part, _ := strconv.ParseUint(color[1+2*i:3+2*i], 16, 8) // IsColor was asked before
		c[i] = float64(part)
	}

	return c
}

func (c rgb) String() string {
	return fmt.Sprintf("#%02x%02x%02x", int(math.Round(c[0])), int(math.Round(c[1])), int(math.Round(c[2])))
}

// mix goes from a color to another. Part is how much of the second one there is.
func mix(from, to string, part float64) string {
	a, b := parse(from), parse(to)
	for i := range a {
		a[i] += (b[i] - a[i]) * part
	}

	return a.String()
}

func luminance(color string) float64 {
	c := parse(color)
	for i, part := range c {
		if part /= 255; part <= 0.04045 {
			c[i] = part / 12.92
		} else {
			c[i] = math.Pow((part+0.055)/1.055, 2.4)
		}
	}

	return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
}

// Contrast is the one of WCAG, from 1 to 21.
func Contrast(a, b string) float64 {
	light, dark := luminance(a), luminance(b)
	if light < dark {
		light, dark = dark, light
	}

	return (light + 0.05) / (dark + 0.05)
}

// InkOver is black or white, the one that is read better over a color.
func InkOver(color string) string {
	if IsColor(color) && Contrast("#ffffff", color) >= Contrast("#000000", color) {
		return "#ffffff"
	}

	return "#000000"
}

// readable takes a color towards another one, only as far as it needs to be read on all of
// the ones under it.
func readable(color, towards string, needs float64, under ...string) string {
	for part := range 21 {
		tried := mix(color, towards, float64(part)/20)
		if lowest(tried, under) >= needs {
			return tried
		}
	}

	return strings.ToLower(towards)
}

func lowest(color string, under []string) float64 {
	least := 21.0
	for _, one := range under {
		least = min(least, Contrast(color, one))
	}

	return least
}
