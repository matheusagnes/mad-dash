// Package sqltext tells what a database executes in a text of SQL from what it only
// carries: strings, quoted names and comments. Each database has its own rules, and
// reading a text by the rules of another one takes code for a string.
package sqltext

// Dialect is one way a server may read SQL.
type Dialect struct {
	// quotes open and close a string or a name. In doubled, writing the quote twice
	// puts it in the text; in backslash, a backslash takes the meaning of the next
	// character away.
	quotes, doubled, backslash string
	// tripled: three quotes open a text that only three quotes close.
	tripled bool
	// brackets: [name], where bracketsDouble says that ]] is a ] in the name.
	brackets, bracketsDouble bool
	// escapeStrings: E'...' has backslashes, and so do the strings that continue it.
	escapeStrings bool
	dollars       dollars
	// variables: $name(...) is a single word, whatever the parentheses hold.
	variables bool
	// delimited: q'[...]' is a string that ends where its own delimiter does. It is refused.
	delimited bool
	// lakehouse: r'...' is a string where a backslash is one more letter, a comment that ends in a
	// backslash goes on in the next line, and what is in /*+ ... */ is not a comment. They are refused.
	lakehouse bool
	// typographic: the server may read ‘ and “ as quotes.
	typographic bool

	// dashes says when -- opens a comment. Two more ways to open one are optional.
	dashes        func(following string) bool
	hash, slashes bool
}

type dollars int

const (
	plainDollar dollars = iota
	// taggedDollar: $tag$ ... $tag$ is a string.
	taggedDollar
	// doubleDollar: $$ ... $$ is a string.
	doubleDollar
	// taggedDollarMaybe and anyDollarMaybe: depends on the version of the server.
	taggedDollarMaybe
	anyDollarMaybe
)

// WithoutBrackets reads [ as a symbol, for who looks for brackets of their own.
func (d Dialect) WithoutBrackets() Dialect {
	d.brackets = false

	return d
}

func always(string) bool { return true }

func beforeBlank(following string) bool {
	return following == "" || following[0] == ' ' || following[0] == '\t' || following[0] == '\r' || following[0] == '\n'
}

func beforeBlankOrControl(following string) bool {
	return following == "" || following[0] <= ' ' || following[0] == 0x7f
}

var (
	// portable reads what every database has in common.
	portable = Dialect{quotes: "'\"`", doubled: "'\"`", dashes: beforeBlank}

	mysql = Dialect{
		quotes: "'\"`", doubled: "'\"`", backslash: "'\"",
		dollars: taggedDollarMaybe, dashes: beforeBlankOrControl, hash: true,
	}
	postgres = Dialect{
		quotes: "'\"", doubled: "'\"", escapeStrings: true,
		dollars: taggedDollar, dashes: always,
	}
	sqlite = Dialect{
		quotes: "'\"`", doubled: "'\"`", brackets: true, variables: true, dashes: always,
	}
	sqlServer = Dialect{
		quotes: "'\"", doubled: "'\"", brackets: true, bracketsDouble: true, dashes: always,
	}
	clickHouse = Dialect{
		quotes: "'\"`", doubled: "'\"`", backslash: "'\"`", typographic: true,
		dollars: anyDollarMaybe, dashes: always, hash: true,
	}
	bigQuery = Dialect{
		quotes: "'\"`", backslash: "'\"`", tripled: true, dashes: always, hash: true,
	}
	snowflake = Dialect{
		quotes: "'\"", doubled: "'\"", backslash: "'",
		dollars: doubleDollar, dashes: always, slashes: true,
	}
	// Where it came from a backslash was one more letter, or not, by a setting that it does not show.
	redshift = Dialect{
		quotes: "'\"", doubled: "'\"", backslash: "'", escapeStrings: true,
		dollars: taggedDollarMaybe, dashes: always,
	}
	redshiftPlain = Dialect{
		quotes: "'\"", doubled: "'\"", escapeStrings: true,
		dollars: taggedDollarMaybe, dashes: always,
	}
	// A backslash at the end of a line joins it to the next one, and hides no quote.
	sybase   = sqlServer
	druid    = Dialect{quotes: "'\"", doubled: "'\"", dashes: always}
	vertica  = postgres
	trino    = Dialect{quotes: "'\"", doubled: "'\"", dashes: always}
	oracle   = Dialect{quotes: "'\"", doubled: "'\"", delimited: true, dashes: always}
	firebird = oracle
	spark    = Dialect{quotes: "'\"`", doubled: "`", backslash: "'\"", lakehouse: true, dashes: always}
	// DuckDB reads as PostgreSQL does.
	lake = postgres
)

var dialects = map[string]Dialect{
	"mysql":      mysql,
	"pgsql":      postgres,
	"sqlite":     sqlite,
	"sqlsrv":     sqlServer,
	"clickhouse": clickHouse,
	"bigquery":   bigQuery,
	"snowflake":  snowflake,
	"oracle":     oracle,
	"firebird":   firebird,
	"trino":      trino,
	"athena":     trino,
	"databricks": spark,
	"spark":      spark,
	"mongodb":    sqlite,
	"motherduck": lake,
	"druid":      druid,
	"vertica":    vertica,
	"sybase":     sybase,
	"lake":       lake,
}

// Dialects are all the ways a server of the engine may read a text. An engine that is not
// known may be any of them.
func Dialects(engine string) []Dialect {
	if engine == "redshift" {
		return []Dialect{redshift, redshiftPlain}
	}
	if known, ok := dialects[engine]; ok {
		return []Dialect{known}
	}

	return []Dialect{portable, mysql, postgres, sqlite, sqlServer, clickHouse, bigQuery, snowflake, oracle, spark}
}
