package writing

import (
	"encoding/json/jsontext"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"app/engine/transport"
)

// Kind is how a value is asked for.
type Kind string

const (
	Text     Kind = "text"
	Integer  Kind = "integer"
	Number   Kind = "number"
	Boolean  Kind = "boolean"
	Date     Kind = "date"
	Datetime Kind = "datetime"
	Moment   Kind = "moment" // with its time zone
	Time     Kind = "time"
	UUID     Kind = "uuid"
	JSON     Kind = "json"
)

// Kinds are the ones of the parameters of a procedure, which nobody can read from the database.
var Kinds = []Kind{Text, Integer, Number, Boolean, Date, Datetime, Moment, Time, UUID, JSON}

var kinds = []struct {
	kind    Kind
	pattern *regexp.Regexp
}{
	{Boolean, regexp.MustCompile(`^(BOOL|BOOLEAN|TINYINT\(1\))$`)},
	{Integer, regexp.MustCompile(`^((TINY|SMALL|MEDIUM|BIG)?INT|INTEGER|YEAR)(\(\d+\))?( UNSIGNED)?( ZEROFILL)?$`)},
	{Number, regexp.MustCompile(`^(DECIMAL|NUMERIC|DEC|FLOAT|DOUBLE|DOUBLE PRECISION|REAL)(\([\d, ]+\))?( UNSIGNED)?( ZEROFILL)?$`)},
	{Text, regexp.MustCompile(`^(CHAR|CHARACTER|CHARACTER VARYING|VARCHAR|NCHAR|NVARCHAR|TINYTEXT|TEXT|MEDIUMTEXT|LONGTEXT|NTEXT|USER-DEFINED)(\(.*\))?$`)},
	{Text, regexp.MustCompile(`(?s)^(ENUM|SET)\(.*\)$`)},
	{Date, regexp.MustCompile(`^DATE$`)},
	{Moment, regexp.MustCompile(`^(TIMESTAMP(\(\d\))? WITH TIME ZONE|DATETIMEOFFSET)$`)},
	{Datetime, regexp.MustCompile(`^(TIMESTAMP|DATETIME|DATETIME2|SMALLDATETIME)(\(\d\))?( WITHOUT TIME ZONE)?$`)},
	{Time, regexp.MustCompile(`^TIME(\(\d\))?( WITHOUT TIME ZONE)?$`)},
	{UUID, regexp.MustCompile(`^(UUID|UNIQUEIDENTIFIER)$`)},
	{JSON, regexp.MustCompile(`^JSONB?$`)},
}

// KindOf reads a type as the database writes it. It is empty for one that nobody types, like an
// image.
func KindOf(engine, native string) Kind {
	name := strings.ToUpper(strings.TrimSpace(native))
	switch {
	case engine == transport.SQLServer && name == "TIMESTAMP": // a number that changes by itself
		return ""
	case engine == transport.SQLServer && (name == "MONEY" || name == "SMALLMONEY"):
		return Number
	case engine == transport.SQLServer && name == "BIT", engine == transport.MySQL && name == "BIT(1)":
		return Boolean
	}
	for _, known := range kinds {
		if known.pattern.MatchString(name) {
			return known.kind
		}
	}

	return ""
}

// When somebody may choose a value.
const (
	Never  = "never"  // it is only shown
	Create = "create" // in a new row
	Always = "always"
)

// Field is a column of a table that may be written, or a parameter of a procedure.
type Field struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Help     string `json:"help,omitzero"`
	Kind     Kind   `json:"kind"`
	Key      bool   `json:"key,omitzero"` // of the primary key
	Change   string `json:"change"`
	Nullable bool   `json:"nullable,omitzero"`
	Required bool   `json:"required,omitzero"`
	// Options are the only values, when there are any.
	Options   []string `json:"options,omitzero"`
	Min       *float64 `json:"min,omitzero"`
	Max       *float64 `json:"max,omitzero"`
	MaxLength *int64   `json:"maxLength,omitzero"`
	// Secret is of a parameter: it is written nowhere.
	Secret bool `json:"secret,omitzero"`
}

// Why a value cannot be written. The studio has the words.
const (
	Required   = "required"
	WrongKind  = "kind"
	NotOption  = "option"
	TooSmall   = "min"
	TooLarge   = "max"
	TooLong    = "length"
	NotForUser = "forbidden"
)

const maxText = 1 << 20

var (
	uuidPattern   = regexp.MustCompile(`(?i)^[0-9a-f]{8}-([0-9a-f]{4}-){3}[0-9a-f]{12}$`)
	numberPattern = regexp.MustCompile(`^-?[0-9]{1,60}(\.[0-9]{1,60})?$`)
	momentPattern = regexp.MustCompile(`^(\d{4}-\d\d-\d\d)[T ](\d\d:\d\d)(:\d\d(?:\.\d{1,9})?)?\s?(Z|[+-]\d\d(?::?\d\d)?)?$`)
	timePattern   = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d(:[0-5]\d(\.\d{1,9})?)?$`)
)

// Value turns what somebody sent into what goes to the database, or says why it cannot. A moment
// without a zone is of the zone given.
func (f *Field) Value(engine string, sent any, zone *time.Location) (value any, reason string) {
	if text, ok := sent.(string); ok && text == "" && f.Kind != Text {
		sent = nil
	}
	if sent == nil {
		if f.Required || !f.Nullable {
			return nil, Required
		}

		return nil, ""
	}
	if f.Required && sent == "" {
		return nil, Required
	}
	value, isOf := f.Kind.read(engine, sent, zone)
	if !isOf {
		return nil, WrongKind
	}
	if len(f.Options) > 0 && !slices.Contains(f.Options, written(value)) {
		return nil, NotOption
	}
	if f.MaxLength != nil && int64(utf8.RuneCountInString(written(value))) > *f.MaxLength {
		return nil, TooLong
	}
	if f.Kind == Integer || f.Kind == Number {
		number, _ := new(big.Float).SetString(written(value))
		switch {
		case number == nil:
			return nil, WrongKind
		case f.Min != nil && number.Cmp(big.NewFloat(*f.Min)) < 0:
			return nil, TooSmall
		case f.Max != nil && number.Cmp(big.NewFloat(*f.Max)) > 0:
			return nil, TooLarge
		}
	}

	return value, ""
}

func written(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case int64:
		return strconv.FormatInt(value, 10)
	case bool:
		return strconv.FormatBool(value)
	}

	return ""
}

// read keeps numbers as texts when they have decimals: a float would change the last ones.
func (k Kind) read(engine string, sent any, zone *time.Location) (any, bool) {
	text, isText := sent.(string)
	switch k {
	case Boolean:
		switch sent {
		case true, int64(1), "true", "1":
			return true, true
		case false, int64(0), "false", "0":
			return false, true
		}

		return nil, false
	case Integer, Number:
		switch number := sent.(type) {
		case int64:
			text = strconv.FormatInt(number, 10)
		case float64:
			if math.IsNaN(number) || math.IsInf(number, 0) {
				return nil, false
			}
			text = strconv.FormatFloat(number, 'f', -1, 64)
		case string:
			text = strings.TrimSpace(number)
		}
		if !numberPattern.MatchString(text) {
			return nil, false
		}
		if k == Integer {
			number, err := strconv.ParseInt(text, 10, 64)

			return number, err == nil
		}

		return text, true
	}
	if !isText || len(text) > maxText || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil, false
	}
	switch k {
	case Date:
		_, err := time.Parse(time.DateOnly, text)

		return text, err == nil
	case Time:
		return text, timePattern.MatchString(text)
	case UUID:
		return strings.ToLower(text), uuidPattern.MatchString(text)
	case JSON:
		return text, jsontext.Value(text).IsValid()
	case Datetime, Moment:
		return k.moment(engine, text, zone)
	}

	return text, k == Text
}

func (k Kind) moment(engine, text string, zone *time.Location) (any, bool) {
	parts := momentPattern.FindStringSubmatch(text)
	if parts == nil {
		return nil, false
	}
	day, minute, second, offset := parts[1], parts[2], parts[3], parts[4]
	if second == "" {
		second = ":00"
	}
	bare := day + "T" + minute + second
	at, err := time.ParseInLocation("2006-01-02T15:04:05", bare, zone)
	if err != nil {
		return nil, false
	}
	switch {
	case k == Datetime && offset != "":
		return nil, false // the column would forget it
	case k == Moment && offset == "":
		bare += at.Format("-07:00")
	case offset == "Z":
		bare += "+00:00"
	case offset != "":
		digits := strings.ReplaceAll(offset[1:], ":", "") + "00"
		bare += offset[:1] + digits[:2] + ":" + digits[2:4]
	}
	if engine != transport.SQLServer || k == Moment {
		// SQL Server reads the one with a space in the order of the language of its user.
		return strings.Replace(bare, "T", " ", 1), true
	}

	return bare, true
}
