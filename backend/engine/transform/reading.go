package transform

import (
	"slices"
	"strings"

	"app/engine/lineage"
	"app/engine/sqltext"
)

// Known are the columns of the tables that a statement may read, by the name of each table.
type Known map[string][]string

// Place is a column of a table.
type Place struct{ Table, Column string }

// Reading is what is certain about a statement without running it. What it does not say, it does not
// know: another reader of SQL would be needed to be sure.
type Reading struct {
	// Columns are the ones of the answer that are a column of a table as it is, by their names in small
	// letters.
	Columns map[string]Place
	Joins   []Join
	// Others is how many joins are where this does not look, such as in a condition.
	Others int
}

// The kinds of a Join.
const (
	Inner = "inner"
	Left  = "left"
	Right = "right"
	Full  = "full"
)

// Join puts the rows of two tables together where some of their columns are equal.
type Join struct {
	Kind        string
	Left, Right string // tables, or the names that the statement gives to what is not one
	On          []Pair
	// Unread is why nothing can be said of the join, and then On is empty.
	Unread Unread
}

// Pair has a column of each side.
type Pair struct {
	Left  string `json:"left"`
	Right string `json:"right"`
}

type Unread string

const (
	EveryPair      Unread = "cross"     // each row with all of the others
	PartOfQuery    Unread = "part"      // a side is not a table
	OtherCondition Unread = "condition" // not only equal columns of two tables
	OtherKind      Unread = "kind"
)

// Read looks at a SELECT for what it does to its tables.
func Read(sql, engine string, known Known) (*Reading, error) {
	tokens, err := sqltext.Dialects(engine)[0].Tokens(sql)
	if err != nil {
		return nil, err
	}
	r := &selectReader{tables: map[string]*source{}}
	for name, columns := range known {
		table := &source{name: strings.ToLower(name), table: name, whole: true, places: map[string]*Place{}}
		for _, column := range columns {
			table.add(strings.ToLower(column), &Place{name, column})
		}
		r.tables[table.name] = table
	}
	tokens = lineage.Whole(tokens)
	if n := len(tokens); n > 0 && tokens[n-1].Is(";") {
		tokens = tokens[:n-1]
	}
	answer := r.query(tokens, nil)
	reading := &Reading{Columns: map[string]Place{}, Joins: r.joins}
	for name, place := range answer.places {
		if place != nil {
			reading.Columns[name] = *place
		}
	}
	for i := range tokens {
		if tokens[i].Is("join") {
			reading.Others++
		}
	}
	reading.Others = max(0, reading.Others-r.seen)

	return reading, nil
}

type selectReader struct {
	tables map[string]*source
	joins  []Join
	seen   int // of the words JOIN
}

// source is what a FROM reads: a table, or another query.
type source struct {
	name   string // that the columns are asked by, in small letters
	table  string // or empty for a query
	order  []string
	places map[string]*Place // nil for a column that is not the one of a table as it is
	// whole says that these are all of its columns.
	whole bool
}

// add puts a column in. Two with a name are none.
func (s *source) add(name string, place *Place) {
	if _, twice := s.places[name]; twice {
		s.places[name] = nil
		s.whole = false

		return
	}
	s.places[name], s.order = place, append(s.order, name)
}

func unknown() *source { return &source{places: map[string]*Place{}} }

// query reads a SELECT with what comes before it. Named are the queries of the WITH around it.
func (r *selectReader) query(tokens []sqltext.Token, named map[string]*source) *source {
	if len(tokens) > 1 && tokens[0].Is("(") && closing(tokens, 0) == len(tokens)-1 {
		return r.query(tokens[1:len(tokens)-1], named)
	}
	if len(tokens) > 0 && tokens[0].Is("with") {
		var ok bool
		if tokens, named, ok = r.with(tokens[1:], named); !ok {
			return unknown()
		}
	}
	// Each part of a UNION has joins, and the columns come from more than one place.
	if parts := split(tokens, isSetOperation); len(parts) > 1 {
		for _, part := range parts {
			for len(part) > 0 && (part[0].Is("all") || part[0].Is("distinct") || part[0].Is("by") || part[0].Is("name")) {
				part = part[1:]
			}
			r.query(part, named)
		}

		return unknown()
	}
	if len(tokens) == 0 || !tokens[0].Is("select") {
		return unknown()
	}
	from := find(tokens, 0, func(t sqltext.Token) bool { return t.Is("from") })
	if from < 0 {
		return unknown()
	}
	end := find(tokens, from+1, endsFrom)
	if end < 0 {
		end = len(tokens)
	}
	sources, ok := r.from(tokens[from+1:end], named)
	if !ok {
		return unknown()
	}

	return answer(chosen(tokens[1:from]), sources)
}

func isSetOperation(t sqltext.Token) bool {
	return t.Is("union") || t.Is("intersect") || t.Is("except")
}

func endsFrom(t sqltext.Token) bool {
	return t.Kind == sqltext.Word && slices.Contains([]string{"where", "group", "having", "window", "qualify", "order", "limit", "offset", "fetch", "select"}, t.Lower)
}

// chosen leaves DISTINCT and ALL out of the list of a SELECT.
func chosen(list []sqltext.Token) []sqltext.Token {
	if len(list) == 0 || !list[0].Is("distinct") && !list[0].Is("all") {
		return list
	}
	if len(list) > 2 && list[1].Is("on") && list[2].Is("(") {
		return list[closing(list, 2)+1:]
	}

	return list[1:]
}

// with reads the queries that have a name, and gives what comes after them.
func (r *selectReader) with(tokens []sqltext.Token, before map[string]*source) (rest []sqltext.Token, named map[string]*source, ok bool) {
	named = map[string]*source{}
	for name, one := range before {
		named[name] = one
	}
	recursive := len(tokens) > 0 && tokens[0].Is("recursive")
	if recursive {
		tokens = tokens[1:]
	}
	for {
		if len(tokens) < 4 {
			return nil, nil, false
		}
		name, isName := nameOf(tokens[0])
		at, renamed := 1, false
		if tokens[at].Is("(") {
			at, renamed = closing(tokens, at)+1, true
		}
		if !isName || at+1 >= len(tokens) || !tokens[at].Is("as") {
			return nil, nil, false
		}
		for at++; at < len(tokens) && (tokens[at].Is("not") || tokens[at].Is("materialized")); {
			at++
		}
		if at >= len(tokens) || !tokens[at].Is("(") {
			return nil, nil, false
		}
		end := closing(tokens, at)
		if recursive {
			// It may read itself, which is no table.
			named[name] = unknown()
		}
		found := r.query(tokens[at+1:max(at+1, end)], named)
		if recursive || renamed {
			found = unknown()
		}
		named[name] = found
		tokens = tokens[min(end+1, len(tokens)):]
		if len(tokens) == 0 || !tokens[0].Is(",") {
			return tokens, named, true
		}
		tokens = tokens[1:]
	}
}

// from reads the tables of a FROM, and leaves its joins in the reader.
func (r *selectReader) from(tokens []sqltext.Token, named map[string]*source) ([]*source, bool) {
	first, tokens, ok := r.source(tokens, named)
	if !ok {
		return nil, false
	}
	sources := []*source{first}
	for len(tokens) > 0 {
		join := Join{Kind: Inner}
		if tokens[0].Is(",") {
			join.Unread, tokens = OtherCondition, tokens[1:]
		} else if tokens, ok = joinOf(tokens, &join); !ok {
			return nil, false
		} else {
			r.seen++
		}
		// The inner joins of what is joined come before it.
		var next *source
		if next, tokens, ok = r.source(tokens, named); !ok {
			r.joins = append(r.joins, Join{Kind: join.Kind, Left: titles(sources), Unread: PartOfQuery})

			return nil, false
		}
		end := find(tokens, 0, func(t sqltext.Token) bool { return t.Is(",") })
		if at := nextJoin(tokens); at >= 0 && (end < 0 || at < end) {
			end = at
		}
		if end < 0 {
			end = len(tokens)
		}
		pairs, left, reason := condition(tokens[:end], sources, next)
		join.Right = next.title()
		if join.Unread == "" {
			join.On, join.Unread = pairs, reason
		}
		if join.Left = titles(sources); left != nil {
			join.Left = left.title()
		}
		if join.Unread != "" {
			join.On = nil
		}
		r.joins = append(r.joins, join)
		sources, tokens = append(sources, next), tokens[end:]
	}

	return sources, true
}

func (s *source) title() string {
	if s.table != "" {
		return s.table
	}

	return s.name
}

func titles(sources []*source) string {
	var all []string
	for _, one := range sources {
		if title := one.title(); title != "" && !slices.Contains(all, title) {
			all = append(all, title)
		}
	}

	return strings.Join(all, ", ")
}

// joinOf reads the words before a table that is joined.
func joinOf(tokens []sqltext.Token, join *Join) ([]sqltext.Token, bool) {
	for i, token := range tokens {
		switch {
		case token.Is("join"):
			return tokens[i+1:], true
		case token.Is(Inner), token.Is("outer"):
		case token.Is(Left), token.Is(Right), token.Is(Full):
			join.Kind = token.Lower
		case token.Is("cross"):
			join.Unread = EveryPair
		case token.Is("natural"):
			join.Unread = OtherCondition
		case token.Is("semi"), token.Is("anti"), token.Is("asof"), token.Is("positional"):
			join.Unread = OtherKind
		default:
			return nil, false
		}
	}

	return nil, false
}

// nextJoin is where the words of a join begin, and not a function with the same name.
func nextJoin(tokens []sqltext.Token) int {
	words := []string{"join", Inner, Left, Right, Full, "cross", "natural", "semi", "anti", "asof", "positional"}
	depth := 0
	for i, token := range tokens {
		switch {
		case token.Is("("):
			depth++
		case token.Is(")"):
			depth--
		case depth == 0 && token.Kind == sqltext.Word && slices.Contains(words, token.Lower) &&
			(i == 0 || !tokens[i-1].Is(".")) && (i+1 == len(tokens) || !tokens[i+1].Is("(") || token.Is("join")):
			return i
		}
	}

	return -1
}

// source reads one table or query of a FROM, with the name that it gets.
func (r *selectReader) source(tokens []sqltext.Token, named map[string]*source) (*source, []sqltext.Token, bool) {
	if len(tokens) > 0 && tokens[0].Is("lateral") {
		tokens = tokens[1:]
	}
	if len(tokens) == 0 {
		return nil, nil, false
	}
	var found source
	if tokens[0].Is("(") {
		end := closing(tokens, 0)
		inside := tokens[1:max(1, end)]
		if len(inside) == 0 || !inside[0].Is("select") && !inside[0].Is("with") && !inside[0].Is("(") {
			return nil, nil, false // tables that are joined before the others
		}
		found, tokens = *r.query(inside, named), tokens[min(end+1, len(tokens)):]
		found.table, found.name = "", ""
	} else {
		name, ok := nameOf(tokens[0])
		if tokens = tokens[1:]; !ok || len(tokens) > 0 && (tokens[0].Is(".") || tokens[0].Is("(")) {
			return nil, nil, false
		}
		one := named[name]
		if one == nil {
			one = r.tables[name]
		}
		if one == nil {
			one = unknown()
		}
		found = *one
		if named[name] != nil {
			found.table = "" // a table as it is in a query with a name may have fewer rows
		}
		found.name = name
	}
	hasName := len(tokens) > 0 && tokens[0].Is("as")
	if hasName {
		tokens = tokens[1:]
	}
	if len(tokens) == 0 {
		return &found, tokens, !hasName
	}
	if alias, ok := nameOf(tokens[0]); ok && (hasName || tokens[0].Kind == sqltext.Quoted || !afterTable(tokens[0])) {
		found.name, tokens = alias, tokens[1:]
		if len(tokens) > 0 && tokens[0].Is("(") { // its columns get other names
			return nil, nil, false
		}
	} else if hasName {
		return nil, nil, false
	}

	return &found, tokens, len(tokens) == 0 || afterTable(tokens[0])
}

func afterTable(t sqltext.Token) bool {
	return t.Is(",") || t.Kind == sqltext.Word && slices.Contains([]string{
		"on", "using", "join", Inner, Left, Right, Full, "cross", "natural", "semi", "anti", "asof", "positional",
	}, t.Lower)
}

// condition reads what comes after a table that is joined. Left is the only one that its columns are
// compared with.
func condition(tokens []sqltext.Token, before []*source, next *source) (pairs []Pair, left *source, reason Unread) {
	if len(tokens) == 0 {
		return nil, nil, EveryPair
	}
	for _, part := range conditions(tokens, before, next) {
		if part == nil || part.left != left && left != nil {
			return nil, nil, OtherCondition
		}
		left = part.left
		if left.table == "" || next.table == "" {
			reason = PartOfQuery

			continue
		}
		pairs = append(pairs, part.Pair)
	}

	return pairs, left, reason
}

type equality struct {
	Pair
	left *source
}

// conditions has nil for what is not two equal columns, one of each side.
func conditions(tokens []sqltext.Token, before []*source, next *source) []*equality {
	var found []*equality
	if tokens[0].Is("using") && len(tokens) > 3 && tokens[1].Is("(") && closing(tokens, 1) == len(tokens)-1 {
		for _, column := range split(tokens[2:len(tokens)-1], func(t sqltext.Token) bool { return t.Is(",") }) {
			left, leftColumn := columnIn(column, before)
			right, rightColumn := columnIn(column, []*source{next})
			if left == nil || right == nil {
				return []*equality{nil}
			}
			found = append(found, &equality{Pair{leftColumn, rightColumn}, left})
		}

		return found
	}
	if !tokens[0].Is("on") || len(tokens) == 1 {
		return []*equality{nil}
	}
	tokens = tokens[1:]
	for tokens[0].Is("(") && closing(tokens, 0) == len(tokens)-1 && len(tokens) > 2 {
		tokens = tokens[1 : len(tokens)-1]
	}
	all := append(slices.Clone(before), next)
	for _, part := range split(tokens, func(t sqltext.Token) bool { return t.Is("and") }) {
		sides := split(part, func(t sqltext.Token) bool { return t.Is("=") })
		if len(sides) != 2 {
			return []*equality{nil}
		}
		left, leftColumn := columnIn(sides[0], all)
		right, rightColumn := columnIn(sides[1], all)
		if left == next {
			left, leftColumn, right, rightColumn = right, rightColumn, left, leftColumn
		}
		if left == nil || left == next || right != next {
			return []*equality{nil}
		}
		found = append(found, &equality{Pair{leftColumn, rightColumn}, left})
	}

	return found
}

// columnIn finds the only source that has a column, and how the source calls it.
func columnIn(tokens []sqltext.Token, sources []*source) (*source, string) {
	from, column, ok := columnOf(tokens)
	if !ok {
		return nil, ""
	}
	of := only(from, column, sources)
	if of == nil {
		return nil, ""
	}
	if place := of.places[column]; place != nil && of.table != "" {
		return of, place.Column
	}

	return of, column
}

// columnOf reads name, or from.name.
func columnOf(tokens []sqltext.Token) (from, column string, ok bool) {
	switch {
	case len(tokens) == 1:
		column, ok = nameOf(tokens[0])
	case len(tokens) == 3 && tokens[1].Is("."):
		var isName bool
		if from, isName = nameOf(tokens[0]); isName {
			column, ok = nameOf(tokens[2])
		}
	}

	return from, column, ok
}

func only(from, column string, sources []*source) *source {
	var found *source
	for _, one := range sources {
		if from != "" && one.name != from {
			continue
		}
		_, has := one.places[column]
		if from == "" && !one.whole {
			return nil // it may be there
		}
		// The database would have refused a name that is not there.
		if !has && (from == "" || one.whole) {
			continue
		}
		if found != nil {
			return nil
		}
		found = one
	}

	return found
}

// answer is what a SELECT gives: each column that is one of a table, and whether it is all of them.
func answer(list []sqltext.Token, sources []*source) *source {
	out := &source{places: map[string]*Place{}, whole: true}
	for _, item := range split(list, func(t sqltext.Token) bool { return t.Is(",") }) {
		if len(item) == 0 {
			continue // a comma at the end
		}
		if item[len(item)-1].Is("*") && (len(item) == 1 || len(item) == 3 && item[1].Is(".")) {
			from := ""
			if len(item) == 3 {
				from, _ = nameOf(item[0])
			}
			out.every(from, sources)

			continue
		}
		name, value, ok := aliased(item)
		if !ok {
			out.whole = false // it has a name that the database chose

			continue
		}
		var place *Place
		if from, column, isColumn := columnOf(value); isColumn {
			if of := only(from, column, sources); of != nil {
				place = of.places[column]
			}
		}
		out.add(name, place)
	}

	return out
}

func (s *source) every(from string, sources []*source) {
	for _, one := range sources {
		if from != "" && one.name != from {
			continue
		}
		s.whole = s.whole && one.whole
		if !one.whole {
			continue
		}
		for _, name := range one.order {
			s.add(name, one.places[name])
		}
	}
}

// aliased gives the name of a column of an answer and what it is made of.
func aliased(item []sqltext.Token) (name string, value []sqltext.Token, ok bool) {
	n := len(item)
	if n > 2 && item[n-2].Is("as") {
		name, ok = nameOf(item[n-1])

		return name, item[:n-2], ok
	}
	if _, column, isColumn := columnOf(item); isColumn {
		return column, item, true
	}
	if n > 1 {
		if _, _, isColumn := columnOf(item[:n-1]); isColumn {
			name, ok = nameOf(item[n-1])

			return name, item[:n-1], ok
		}
	}

	return "", nil, false
}

// nameOf is a name in small letters, as the database compares it.
func nameOf(t sqltext.Token) (string, bool) {
	if t.Kind == sqltext.Word {
		return t.Lower, true
	}
	if t.Kind != sqltext.Quoted || len(t.Text) < 3 || t.Text[0] != '"' {
		return "", false
	}
	inside := strings.ToLower(t.Text[1 : len(t.Text)-1])

	return inside, !strings.Contains(inside, `"`)
}

// closing is where the parenthesis at a place ends, or the last token.
func closing(tokens []sqltext.Token, at int) int {
	depth := 0
	for i := at; i < len(tokens); i++ {
		if tokens[i].Is("(") {
			depth++
		} else if tokens[i].Is(")") {
			if depth--; depth == 0 {
				return i
			}
		}
	}

	return len(tokens) - 1
}

// find is the first token of a kind that is not inside of parentheses.
func find(tokens []sqltext.Token, from int, is func(sqltext.Token) bool) int {
	depth := 0
	for i := from; i < len(tokens); i++ {
		switch {
		case tokens[i].Is("("), tokens[i].Is("["), tokens[i].Is("{"):
			depth++
		case tokens[i].Is(")"), tokens[i].Is("]"), tokens[i].Is("}"):
			depth--
		case depth == 0 && is(tokens[i]):
			return i
		}
	}

	return -1
}

func split(tokens []sqltext.Token, by func(sqltext.Token) bool) [][]sqltext.Token {
	var parts [][]sqltext.Token
	for {
		at := find(tokens, 0, by)
		if at < 0 {
			return append(parts, tokens)
		}
		parts, tokens = append(parts, tokens[:at]), tokens[at+1:]
	}
}
