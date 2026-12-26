package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"time"

	"github.com/duckdb/duckdb-go/v2"
)

// plain is a value as JSON has it. A number keeps all of its digits.
func plain(value any) any {
	switch value := value.(type) {
	case nil, bool, string, int8, int16, int32, int64, uint8, uint16, uint32, uint64:
		return value
	case float32:
		return plain(float64(value))
	case float64:
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return nil
		}

		return value
	case duckdb.Decimal:
		return json.Number(value.String())
	case *big.Int:
		return json.Number(value.String())
	case time.Time:
		return value.Format(time.RFC3339Nano)
	case []byte:
		return string(value)
	case []any:
		list := make([]any, len(value))
		for i, one := range value {
			list[i] = plain(one)
		}

		return list
	case map[string]any:
		object := make(map[string]any, len(value))
		for name, one := range value {
			object[name] = plain(one)
		}

		return object
	}

	return fmt.Sprint(value)
}
