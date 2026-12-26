package lineage

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"app/engine/params"
	"app/engine/sqltext"
)

// Words before a parenthesis that do not make it a call of a function.
var notCalls = words(`in not exists and or all any some union except intersect values as on using where select from join
	by lateral distinct case when then else over partition having returning with recursive inner left right full
	cross outer natural between like is null limit offset filter`)

// Words that end a list of tables.
var clauses = words(`where group having order limit offset fetch union except intersect window qualify on using join inner
	left right full cross natural straight_join for into settings format sample prewhere array asof tablesample`)

var notTables = words(`dual unnest`)

func words(list string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(list) {
		set[word] = true
	}

	return set
}

// Tables finds the tables that a SELECT reads, in lower case and in order. It would rather
// miss one than make one up: somebody would go after a table that does not exist.
func Tables(sql, engine string) []string {
	sql, err := params.Pieces(sql, engine, func(string) bool { return true })
	if err != nil {
		return nil
	}
	tokens, err := sqltext.Dialects(engine)[0].Tokens(sql)
	if err != nil {
		return nil
	}
	r := &tableReader{tokens: whole(tokens), stringQuotes: "'"}
	if engine == "mysql" || engine == "bigquery" {
		r.stringQuotes = `'"`
	}

	return r.read()
}

// whole puts together again a word with letters outside ASCII, which are symbols of their
// own to who looks for keywords.
func whole(tokens []sqltext.Token) []sqltext.Token {
	var joined []sqltext.Token
	for _, token := range tokens {
		letter, _ := utf8.DecodeRuneInString(token.Text)
		foreign := token.Kind == sqltext.Symbol && letter >= utf8.RuneSelf && unicode.IsLetter(letter)
		if n := len(joined) - 1; n >= 0 && joined[n].Kind == sqltext.Word && joined[n].Offset+len(joined[n].Text) == token.Offset &&
			(foreign || token.Kind == sqltext.Word || token.Kind == sqltext.Number) {
			joined[n].Text += token.Text
			joined[n].Lower = strings.ToLower(joined[n].Text)
			continue
		}
		if foreign {
			token.Kind, token.Lower = sqltext.Word, strings.ToLower(token.Text)
		}
		joined = append(joined, token)
	}

	return joined
}

type tableReader struct {
	tokens       []sqltext.Token
	stringQuotes string
	found        []string
	aliases      map[string]bool
}

func (r *tableReader) at(i int) sqltext.Token {
	if i < 0 || i >= len(r.tokens) {
		return sqltext.Token{}
	}

	return r.tokens[i]
}

func (r *tableReader) isName(i int) bool {
	token := r.at(i)

	return token.Kind == sqltext.Word || token.Kind == sqltext.Quoted && token.Lower != "" && !strings.ContainsRune(r.stringQuotes, rune(token.Text[0]))
}

func (r *tableReader) read() []string {
	r.aliases = map[string]bool{}
	named := r.withNames()
	var calls []bool // for each open parenthesis, whether it is of a function
	for i := 0; i < len(r.tokens); i++ {
		switch token := r.tokens[i]; {
		case token.Is("("):
			before := r.at(i - 1)
			calls = append(calls, before.Kind == sqltext.Word && !notCalls[before.Lower])
		case token.Is(")"):
			calls = calls[:max(0, len(calls)-1)]
		case len(calls) > 0 && calls[len(calls)-1]: // EXTRACT(year FROM day)
		case token.Is("from") && !r.at(i-1).Is("distinct"): // a IS DISTINCT FROM b
			i = r.list(i+1, true) - 1
		case token.Is("join") && !r.at(i-1).Is("array"): // the column of a ClickHouse table
			i = r.list(i+1, false) - 1
		}
	}
	r.found = slices.DeleteFunc(r.found, func(name string) bool { return named[name] })
	slices.Sort(r.found)

	return slices.Compact(r.found)
}

// list reads the tables after a FROM, or the one after a JOIN, and tells where it stopped.
func (r *tableReader) list(i int, many bool) int {
	for {
		for r.at(i).Is("lateral") || r.at(i).Is("only") {
			i++
		}
		if !r.isName(i) || r.at(i).Kind == sqltext.Word && (clauses[r.at(i).Lower] || notCalls[r.at(i).Lower]) {
			return i
		}
		first := r.at(i)
		parts := []string{first.Lower}
		for i++; r.at(i).Is(".") && r.isName(i+1); i += 2 {
			parts = append(parts, r.at(i+1).Lower)
		}
		// What is not finished here is something else: a function, or a name with a dash.
		end := r.at(i)
		if ended := end.Kind != sqltext.Symbol && end.Kind != sqltext.Number || end.Is(",") || end.Is(")") || end.Is(";"); !ended {
			return i
		}
		isPart := len(parts) > 1 && r.aliases[parts[0]] // FROM orders o, o.items
		if !isPart && len(parts) <= 3 && (first.Kind == sqltext.Quoted || !notTables[first.Lower]) {
			r.found = append(r.found, strings.Join(parts, "."))
		}

		if r.at(i).Is("as") {
			i++
		}
		if r.isName(i) && !(r.at(i).Kind == sqltext.Word && clauses[r.at(i).Lower]) {
			r.aliases[r.at(i).Lower] = true
			i++
		} else {
			r.aliases[parts[len(parts)-1]] = true
		}
		if !many || !r.at(i).Is(",") {
			return i
		}
		i++
	}
}

// withNames are the names that a WITH gives to queries: name AS (, name (a, b) AS (, and
// the same with MATERIALIZED.
func (r *tableReader) withNames() map[string]bool {
	names := map[string]bool{}
	for i, token := range r.tokens {
		if !token.Is("as") {
			continue
		}
		open := i + 1
		for r.at(open).Is("not") || r.at(open).Is("materialized") {
			open++
		}
		if !r.at(open).Is("(") {
			continue
		}
		name := i - 1
		if r.at(name).Is(")") {
			for depth := 0; name >= 0; name-- {
				if r.at(name).Is(")") {
					depth++
				} else if r.at(name).Is("(") {
					if depth--; depth == 0 {
						break
					}
				}
			}
			name--
		}
		if r.isName(name) {
			names[r.at(name).Lower] = true
		}
	}

	return names
}
