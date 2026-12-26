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
