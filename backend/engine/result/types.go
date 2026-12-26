package result

import (
	"regexp"
	"strings"
)

// Type is how the studio treats the cells of a column.
type Type string

const (
	Number   Type = "number"
	Boolean  Type = "boolean"
	String   Type = "string"
	Date     Type = "date"
	Datetime Type = "datetime"
	JSON     Type = "json"
	Bytes    Type = "binary"
)

func names(byType map[Type]string) map[string]Type {
	types := map[string]Type{}
	for t, names := range byType {
		for _, name := range strings.Fields(names) {
			types[name] = t
		}
	}

	return types
}

var types = map[string]map[string]Type{
	"pgsql": names(map[Type]string{
		Number:   "INT2 INT4 INT8 OID FLOAT4 FLOAT8 NUMERIC",
		Boolean:  "BOOL",
		Date:     "DATE",
		Datetime: "TIMESTAMP TIMESTAMPTZ",
		JSON:     "JSON JSONB",
		Bytes:    "BYTEA",
		String:   "TIME TIMETZ INTERVAL UUID TEXT VARCHAR BPCHAR NAME XML BIT VARBIT",
	}),
	// The names of the types in PostgreSQL, and the ones of its catalog.
	"redshift": names(map[Type]string{
		Number:   "INT2 INT4 INT8 FLOAT4 FLOAT8 NUMERIC OID SMALLINT INTEGER BIGINT DECIMAL REAL DOUBLE",
		Boolean:  "BOOL BOOLEAN",
		Date:     "DATE",
		Datetime: "TIMESTAMP TIMESTAMPTZ",
		JSON:     "SUPER",
		Bytes:    "VARBYTE GEOMETRY GEOGRAPHY HLLSKETCH",
		String:   "TIME TIMETZ INTERVAL TEXT VARCHAR BPCHAR NAME CHAR CHARACTER",
	}),
	"trino": names(map[Type]string{
		Number:   "TINYINT SMALLINT INTEGER BIGINT REAL DOUBLE DECIMAL NUMBER",
		Boolean:  "BOOLEAN",
		Date:     "DATE",
		Datetime: "TIMESTAMP",
		JSON:     "JSON ROW MAP",
		Bytes:    "VARBINARY HYPERLOGLOG P4HYPERLOGLOG TDIGEST QDIGEST GEOMETRY SPHERICALGEOGRAPHY",
		String:   "VARCHAR CHAR TIME INTERVAL UUID IPADDRESS ARRAY",
	}),
	"spark": names(map[Type]string{
		Number:   "TINYINT SMALLINT INT BIGINT FLOAT DOUBLE DECIMAL BYTE SHORT INTEGER LONG REAL",
		Boolean:  "BOOLEAN",
		Date:     "DATE",
		Datetime: "TIMESTAMP TIMESTAMP_NTZ TIMESTAMP_LTZ TIMESTAMPLOCALTZ",
		JSON:     "STRUCT MAP VARIANT USER_DEFINED",
		Bytes:    "BINARY GEOMETRY GEOGRAPHY",
		String:   "STRING VARCHAR CHAR INTERVAL INTERVAL_YEAR_MONTH INTERVAL_DAY_TIME ARRAY NULL VOID",
	}),
	"mysql": names(map[Type]string{
		Number:   "TINYINT SMALLINT MEDIUMINT INT BIGINT YEAR FLOAT DOUBLE DECIMAL",
		Boolean:  "BIT",
		Date:     "DATE",
		Datetime: "DATETIME TIMESTAMP",
		JSON:     "JSON",
		Bytes:    "GEOMETRY VECTOR",
		// Many functions answer with a binary type when they mean a text. The cells that
		// are not text are found one by one.
		String: "TIME CHAR VARCHAR TINYTEXT TEXT MEDIUMTEXT LONGTEXT ENUM SET BINARY VARBINARY TINYBLOB BLOB MEDIUMBLOB LONGBLOB",
	}),
	"sqlsrv": names(map[Type]string{
		Number:   "TINYINT SMALLINT INT BIGINT DECIMAL NUMERIC MONEY SMALLMONEY FLOAT REAL",
		Boolean:  "BIT",
		Date:     "DATE",
		Datetime: "DATETIME DATETIME2 SMALLDATETIME DATETIMEOFFSET",
		Bytes:    "BINARY VARBINARY IMAGE GEOMETRY GEOGRAPHY",
		String:   "TIME CHAR VARCHAR NCHAR NVARCHAR TEXT NTEXT XML UNIQUEIDENTIFIER",
	}),
	// Without the digits at the end: Int64 is INT.
	"clickhouse": names(map[Type]string{
		Number:   "INT UINT FLOAT BFLOAT DECIMAL",
		Boolean:  "BOOL BOOLEAN",
		Date:     "DATE",
		Datetime: "DATETIME",
		JSON:     "JSON OBJECT",
		String:   "STRING FIXEDSTRING UUID ENUM IPV ARRAY MAP TUPLE NESTED AGGREGATEFUNCTION SIMPLEAGGREGATEFUNCTION",
	}),
	// The answers of the API and the catalog use different names for the same types.
	"bigquery": names(map[Type]string{
		Number:   "INT64 INTEGER SMALLINT BIGINT TINYINT BYTEINT FLOAT64 FLOAT NUMERIC DECIMAL BIGNUMERIC BIGDECIMAL",
		Boolean:  "BOOL BOOLEAN",
		Date:     "DATE",
		Datetime: "DATETIME TIMESTAMP",
		JSON:     "JSON STRUCT RECORD",
		Bytes:    "BYTES",
		String:   "STRING TIME ARRAY REPEATED GEOGRAPHY INTERVAL RANGE",
	}),
	"snowflake": names(map[Type]string{
		Number:   "FIXED NUMBER NUMERIC DECIMAL INT INTEGER BIGINT SMALLINT TINYINT BYTEINT REAL FLOAT FLOAT4 FLOAT8 DOUBLE",
		Boolean:  "BOOLEAN BOOL",
		Date:     "DATE",
		Datetime: "DATETIME TIMESTAMP TIMESTAMP_NTZ TIMESTAMP_LTZ TIMESTAMP_TZ",
		JSON:     "VARIANT OBJECT",
		Bytes:    "BINARY VARBINARY",
		String:   "TEXT VARCHAR CHAR CHARACTER STRING TIME ARRAY GEOGRAPHY GEOMETRY",
	}),
	// Its DATE has a time.
	"oracle": names(map[Type]string{
		Number:   "NUMBER FLOAT BINARY_FLOAT BINARY_DOUBLE",
		Boolean:  "BOOLEAN",
		Datetime: "DATE TIMESTAMP",
		JSON:     "JSON",
		Bytes:    "RAW LONG_RAW BLOB BFILE VECTOR",
		String:   "VARCHAR2 NVARCHAR2 CHAR NCHAR CLOB NCLOB LONG ROWID UROWID INTERVAL XMLTYPE",
	}),
	"firebird": names(map[Type]string{
		Number:   "SMALLINT INTEGER BIGINT INT128 NUMERIC DECIMAL DECFLOAT DECFIXED FLOAT DOUBLE",
		Boolean:  "BOOLEAN",
		Date:     "DATE",
		Datetime: "TIMESTAMP",
		// A text without a limit is a BLOB too. The cells that are not text are found one by one.
		String: "CHAR VARCHAR TIME BLOB",
	}),
	"druid": names(map[Type]string{
		Number:   "BIGINT INTEGER SMALLINT TINYINT DOUBLE FLOAT REAL DECIMAL",
		Boolean:  "BOOLEAN",
		Date:     "DATE",
		Datetime: "TIMESTAMP",
		JSON:     "COMPLEX",
		String:   "VARCHAR CHAR ARRAY OTHER NULL",
	}),
	// The answers and the catalog use different names for the same types.
	"vertica": names(map[Type]string{
		Number:   "INTEGER INT BIGINT SMALLINT TINYINT NUMERIC DECIMAL NUMBER MONEY FLOAT DOUBLE REAL",
		Boolean:  "BOOLEAN",
		Date:     "DATE",
		Datetime: "TIMESTAMP TIMESTAMPTZ",
		Bytes:    "VARBINARY BINARY GEOMETRY GEOGRAPHY",
		String:   "VARCHAR CHAR LONG TIME TIMETZ INTERVAL UUID ARRAY ROW SET",
	}),
	"sybase": names(map[Type]string{
		Number:   "TINYINT SMALLINT INT INTN BIGINT USMALLINT UINT UBIGINT DECIMAL DECIMALN NUMERIC NUMERICN MONEY MONEYN SMALLMONEY FLOAT FLOATN REAL",
		Boolean:  "BIT",
		Date:     "DATE",
		Datetime: "DATETIME DATETIMN SMALLDATETIME BIGDATETIME",
		Bytes:    "BINARY VARBINARY IMAGE TIMESTAMP",
		String:   "TIME BIGTIME CHAR VARCHAR NCHAR NVARCHAR UNICHAR UNIVARCHAR TEXT UNITEXT SYSNAME LONGSYSNAME",
	}),
	"lake": names(map[Type]string{
		Number:   "TINYINT SMALLINT INTEGER BIGINT HUGEINT UTINYINT USMALLINT UINTEGER UBIGINT UHUGEINT FLOAT DOUBLE DECIMAL",
		Boolean:  "BOOLEAN",
		Date:     "DATE",
		Datetime: "TIMESTAMP TIMESTAMPTZ TIMESTAMP_S TIMESTAMP_MS TIMESTAMP_NS",
		JSON:     "STRUCT MAP",
		Bytes:    "BLOB",
		String:   "VARCHAR TIME INTERVAL UUID ENUM LIST ARRAY",
	}),
}

var (
	headPattern = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*`)
	// Neither of these changes what a cell is.
	wrapperPattern = regexp.MustCompile(`(?s)^(?:NULLABLE|LOWCARDINALITY)\s*\((.*)\)$`)
)

// TypeOf understands a type as the database writes it. It is empty for one that is not
// known.
func TypeOf(engine, name string) Type {
	name = strings.ToUpper(strings.TrimSpace(name))
	switch engine {
	case "athena":
		engine = "trino"
	case "databricks":
		engine = "spark"
	case "motherduck": // an answer has the names of PostgreSQL, and the list of columns the ones of DuckDB
		if t := types["lake"][headPattern.FindString(name)]; t != "" {
			return t
		}
		engine = "pgsql"
	case "sqlite", "mongodb":
		return declared(name)
	case "mysql", "sybase":
		name = strings.TrimPrefix(name, "UNSIGNED ")
	case "clickhouse":
		for match := []string{name, name}; match != nil; match = wrapperPattern.FindStringSubmatch(name) {
			name = strings.TrimSpace(match[1])
		}

		return types[engine][strings.TrimRight(headPattern.FindString(name), "0123456789")]
	}

	return types[engine][headPattern.FindString(name)]
}

// SQLite accepts any text as a type, and looks for these in it.
var affinities = []struct {
	part string
	t    Type
}{
	{"BOOL", Boolean}, {"INT", Number},
	{"CHAR", String}, {"CLOB", String}, {"TEXT", String}, {"BLOB", Bytes},
	{"REAL", Number}, {"FLOA", Number}, {"DOUB", Number}, {"DEC", Number}, {"NUM", Number},
	{"DATETIME", Datetime}, {"TIMESTAMP", Datetime}, {"DATE", Date}, {"JSON", JSON},
}

func declared(name string) Type {
	if name == "" {
		return ""
	}
	for _, affinity := range affinities {
		if strings.Contains(name, affinity.part) {
			return affinity.t
		}
	}

	return String
}
