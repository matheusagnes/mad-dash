package block

import (
	"math"
	"strconv"

	"app/engine/result"
)

// text writes a cell the same way for everybody. The studio formats it for the reader.
func text(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case bool:
		return strconv.FormatBool(value)
	case int64:
		return strconv.FormatInt(value, 10)
	case float64:
		// More digits than this are the noise of a sum, as in 0.30000000000000004.
		return strconv.FormatFloat(value, 'g', 15, 64)
	case result.Binary:
		return "(binary)"
	}

	return ""
}

// Number reads a cell as one. Numbers that lose digits come as text.
func Number(value any) (float64, bool) { return result.Float(value) }

func number(value any) (float64, bool) { return result.Float(value) }

func round(value float64, decimals int) float64 {
	shift := math.Pow10(decimals)

	return math.Round(value*shift) / shift
}

// percentChange is nil from zero: any growth from nothing is without a percentage.
func percentChange(from, to float64) *float64 {
	if from == 0 {
		return nil
	}

	return new(round((to-from)/math.Abs(from)*100, 2))
}

// colorOf gives a name the same color in every chart, whatever its position. It is also
// written in frontend/src/shared/blocks/category-color.ts.
func colorOf(name string) string {
	hash := uint32(2166136261)
	for _, b := range []byte(name) {
		hash = (hash ^ uint32(b)) * 16777619
	}

	return colorAt(int(hash % colors))
}

// colors of the theme.
const colors = 6

func colorAt(i int) string { return "var(--c-" + strconv.Itoa(i%colors+1) + ")" }

func colorAfter(color string) string {
	for i := range colors {
		if colorAt(i) == color {
			return colorAt(i + 1)
		}
	}

	return color
}
