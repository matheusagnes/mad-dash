package result

import (
	"strconv"
	"strings"
)

// Float reads a cell as a number. The ones that would lose digits come as text.
func Float(value any) (float64, bool) {
	switch value := value.(type) {
	case int64:
		return float64(value), true
	case float64:
		return value, true
	case string:
		value = strings.TrimSpace(value)
		if value == "" || strings.Trim(value, "0123456789+-.eE") != "" {
			return 0, false
		}
		n, err := strconv.ParseFloat(value, 64)

		return n, err == nil
	}

	return 0, false
}

// Tidy leaves out the digits after the 15th, which are the noise of a sum, as in
// 0.30000000000000004.
func Tidy(n float64) float64 {
	tidy, err := strconv.ParseFloat(strconv.FormatFloat(n, 'g', 15, 64), 64)
	if err != nil {
		return n
	}

	return tidy
}
