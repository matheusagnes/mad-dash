package transforms

import (
	"cmp"
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/api"
	"app/catalog"
	"app/engine/result"
	"app/engine/sqlgen"
	"app/engine/transform"
	"app/models"
	"app/services"
	"app/sources"
	"app/tenant"
)

// Inspection is what tells whether a table came out right.
type Inspection struct {
	Table InspectedTable `json:"table"`
	// Query tells whether what is said of the joins and of where a column came from can be known.
	Query string           `json:"query"`
	From  []InspectedTable `json:"from"`
	// SampledRows is how many of the rows the numbers of the columns are made of, or nil for all.
	SampledRows *int64            `json:"sampledRows"`
	Columns     []InspectedColumn `json:"columns"`
	// MoreColumns were left out because there are many, and HiddenColumns because they are not shown.
	MoreColumns   int             `json:"moreColumns"`
	HiddenColumns int             `json:"hiddenColumns"`
	Problem       *string         `json:"problem"` // why there are no numbers of the columns
	Joins         []InspectedJoin `json:"joins"`
	// OtherJoins are in parts of the query that are not read, such as a condition.
	OtherJoins int `json:"otherJoins"`
}

// What is known of the query of a table.
const (
	QueryRead    = "read"
	QueryChanged = "changed" // the rows are still of another one
	QueryUnread  = "unread"  // it cannot be written any more
)

type InspectedTable struct {
	Name        string  `json:"name"`
	Label       string  `json:"label"`
	Rows        *int64  `json:"rows"`
	Columns     int     `json:"columns"`
	PublishedAt *string `json:"publishedAt"`
	// Newer: it changed after the table was made of it, so the numbers are not of the same moment.
	Newer bool `json:"newer"`
}

// Filled is how a column is filled, in the rows that were read.
type Filled struct {
	Rows         int64   `json:"rows"`
	EmptyPercent float64 `json:"emptyPercent"`
	Distinct     int64   `json:"distinct"`
	Min          *string `json:"min"`
	Max          *string `json:"max"`
}

type InspectedColumn struct {
	Name string      `json:"name"`
	Type result.Type `json:"type"`
	Filled
	Common []CommonValue `json:"common"`
	Spread []SpreadPart  `json:"spread"`
	// Origin is the same column where it came from, when that is certain.
	Origin *InspectedOrigin `json:"origin"`
}

type CommonValue struct {
	Value string `json:"value"`
	Rows  int64  `json:"rows"`
}

// SpreadPart is how many rows have a value from one number, or moment, to another.
type SpreadPart struct {
	From any   `json:"from"`
	To   any   `json:"to"`
	Rows int64 `json:"rows"`
}

type InspectedOrigin struct {
	Table  string `json:"table"`
	Column string `json:"column"`
	// SampledRows is like the one of the Inspection. Filled is nil when it could not be read.
	SampledRows *int64  `json:"sampledRows"`
	Filled      *Filled `json:"filled"`
}

type InspectedJoin struct {
	Kind  string           `json:"kind"`
	Left  string           `json:"left"`
	Right string           `json:"right"`
	On    []transform.Pair `json:"on"`
	// Unknown is why there are no numbers: a transform.Unread, one of these, or the code of an error.
	Unknown *string      `json:"unknown"`
	Found   *JoinedFound `json:"found"`
}

const (
	unknownHidden = "hidden" // a column is not shown
	unknownTypes  = "types"  // the columns are compared after becoming something else
	unknownMany   = "many"   // there are more joins than are counted
)

// JoinedFound is counted over the tables, before the conditions of the query.
type JoinedFound struct {
	Left  JoinedSide `json:"left"`
	Right JoinedSide `json:"right"`
	// After is how many rows there are after the join.
	After int64 `json:"after"`
	// OneIn is how the numbers were estimated: from one in so many of the values. It is 1 for all.
	OneIn int64 `json:"oneIn"`
}

type JoinedSide struct {
	Rows    int64 `json:"rows"`
	Empty   int64 `json:"empty"`   // without a value to compare
	Matched int64 `json:"matched"` // with another row on the other side
	Many    int64 `json:"many"`    // with more than one
	Most    int64 `json:"most"`    // that one of them has
}

// mostJoins that are counted, in the order of the query.
const mostJoins = 12

// Inspect looks at the table that a transform made. It is for who could have made it, which Find
// tells: they read every row of all that it is made of. Each answer of the database is kept until a
// table is published, so opening it again asks nothing.
func Inspect(ctx context.Context, source *models.DataSource, made *models.Transform) (*Inspection, error) {
	tables, err := tenant.Query[models.LakeTable](ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	i, err := newInspector(ctx, source, tables)
	if err != nil {
		return nil, err
	}
	at := i.find(made.Name)
	if at == nil || at.PublishedAt == nil {
		return nil, api.Fail(http.StatusConflict, api.TransformInvalid, "This table was not made yet.", map[string]string{"field": "name", "reason": "empty"})
	}
	ctx, stop := context.WithTimeout(ctx, i.limits.Time)
	defer stop()

	seen := &Inspection{Table: i.table(at), From: []InspectedTable{}, Columns: []InspectedColumn{}, Joins: []InspectedJoin{}, Query: QueryRead}
	reading, err := i.query(ctx, made, seen)
	if err != nil {
		return nil, err
	}
	for _, name := range made.Reads.V {
		if from := i.find(name); seen.Query != QueryChanged && from != nil && from.PublishedAt != nil {
			shown := i.table(from)
			shown.Newer = from.PublishedAt.After(*at.PublishedAt)
			seen.From = append(seen.From, shown)
		}
	}
	if err := i.columns(ctx, at, seen); err != nil {
		return nil, err
	}
	seen.OtherJoins = reading.Others
	for n, join := range reading.Joins {
		one, err := i.join(ctx, join, n < mostJoins)
		if err != nil {
			return nil, err
		}
		seen.Joins = append(seen.Joins, *one)
	}

	return seen, i.origins(ctx, reading, seen)
}

type inspector struct {
	source *models.DataSource
	tables []models.LakeTable
	limits services.InspectSettings
	reads  *sources.Databases
	// shown are the columns that the member may be told of, with their types, by table.
	shown map[string][]sqlgen.Inspected
}

func newInspector(ctx context.Context, source *models.DataSource, tables []models.LakeTable) (*inspector, error) {
	from := services.From(ctx)
	i := &inspector{source, tables, from.Settings.Inspect, from.Databases, map[string][]sqlgen.Inspected{}}
	described, err := i.reads.Schema(ctx, source, false)
	if err != nil {
		return nil, err
	}
	known, err := catalog.Of(ctx, source.ID)
	if err != nil {
		return nil, err
	}
	said := known[source.ID]
	for _, table := range described.Schema.Tables {
		i.shown[table.Name] = []sqlgen.Inspected{}
		if said.Table(table.Name).Hidden {
			continue
		}
		for _, column := range table.Columns {
			if !said.Column(table.Name, column.Name).Hidden {
				i.shown[table.Name] = append(i.shown[table.Name], sqlgen.Inspected{Name: column.Name, Type: result.TypeOf(source.Engine, column.Type)})
			}
		}
	}

	return i, nil
}

func (i *inspector) find(name string) *models.LakeTable {
	at := slices.IndexFunc(i.tables, func(table models.LakeTable) bool { return table.Name == name })
	if at < 0 {
		return nil
	}

	return &i.tables[at]
}

func (i *inspector) table(of *models.LakeTable) InspectedTable {
	return InspectedTable{Name: of.Name, Label: of.Label, Rows: of.Rows, Columns: len(i.shown[of.Name]), PublishedAt: api.Time(of.PublishedAt)}
}

// query reads what the transform asks, when the rows that people see came from it.
func (i *inspector) query(ctx context.Context, made *models.Transform, seen *Inspection) (*transform.Reading, error) {
	none := &transform.Reading{}
	if made.Code != nil {
		return none, i.same(ctx, made, made.Reads.V, seen)
	}
	question, err := compile(ctx, i.source, made)
	if _, refused := errors.AsType[*api.Error](err); refused {
		seen.Query = QueryUnread

		return none, nil
	}
	if err != nil {
		return nil, err
	}
	known, names := transform.Known{}, make([]string, len(i.tables))
	for n, table := range i.tables {
		names[n] = table.Name
		if table.Fields == nil {
			continue
		}
		for _, field := range table.Fields.V {
			known[table.Name] = append(known[table.Name], field.Name)
		}
	}
	mentioned, err := transform.Mentions(question.SQL, i.source.Engine, names)
	if err != nil {
		return nil, err
	}
	if err := i.same(ctx, made, mentioned, seen); err != nil || seen.Query == QueryChanged {
		return none, err
	}

	return transform.Read(question.SQL, i.source.Engine, known)
}

// same tells whether the rows are of what makes the table now.
func (i *inspector) same(ctx context.Context, made *models.Transform, tables []string, seen *Inspection) error {
	there := slices.DeleteFunc(slices.Clone(tables), func(name string) bool { return i.find(name) == nil })
	now, err := madeOf(ctx, made, codesOf(i.tables, there))
	if now != made.MadeOf {
		seen.Query = QueryChanged
	}

	return err
}

// sample is how many rows to read of a table, or zero for all of them.
func (i *inspector) sample(table string) int64 {
	if rows := i.find(table).Rows; rows == nil || *rows > i.limits.Rows {
		return i.limits.Rows
	}

	return 0
}

// ask gives the rows of an answer, or the code of why there are none.
func (i *inspector) ask(ctx context.Context, write sources.Write) (rows [][]any, problem *string, err error) {
	late := new(api.QueryTimeout)
	if ctx.Err() == nil {
		answer, err := i.reads.Read(ctx, i.source, sources.Origin{Name: origin}, sources.Keep{For: i.limits.Age}, write)
		if err == nil {
			return answer.Rows, nil, nil
		}
		if refused, ok := errors.AsType[*api.Error](err); ok {
			return nil, &refused.Code, nil
		}
		if ctx.Err() == nil {
			return nil, nil, err
		}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, late, nil
	}

	return nil, nil, ctx.Err()
}

func (i *inspector) columns(ctx context.Context, table *models.LakeTable, seen *Inspection) error {
	columns := slices.Clone(i.shown[table.Name])
	if table.Fields != nil {
		seen.HiddenColumns = len(table.Fields.V) - len(columns)
	}
	if most := i.limits.Columns; len(columns) > most {
		columns, seen.MoreColumns = columns[:most], len(columns)-most
	}
	if len(columns) == 0 {
		return nil
	}
	for n := range columns {
		columns[n].Closely = true
	}
	found, sampled, problem, err := i.look(ctx, table.Name, columns)
	if err != nil || problem != nil {
		seen.Problem = problem

		return err
	}
	seen.Columns, seen.SampledRows = found, sampled

	return nil
}

func (i *inspector) look(ctx context.Context, table string, columns []sqlgen.Inspected) (found []InspectedColumn, sampled *int64, problem *string, err error) {
	rows, problem, err := i.ask(ctx, func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
		return sqlgen.Inspect(rows, table, i.source.Engine, columns, i.sample(table))
	})
	if err != nil || problem != nil {
		return nil, nil, problem, err
	}
	found, total := inspected(rows, columns)
	if i.sample(table) > 0 {
		sampled = &total
	}

	return found, sampled, nil, nil
}

// inspected reads the rows that sqlgen.Inspect asks for.
func inspected(rows [][]any, columns []sqlgen.Inspected) (found []InspectedColumn, total int64) {
	found = make([]InspectedColumn, len(columns))
	for n, column := range columns {
		found[n] = InspectedColumn{Name: column.Name, Type: column.Type, Common: []CommonValue{}, Spread: []SpreadPart{}}
	}
	for _, row := range rows {
		if row[1] == sqlgen.InspectRows {
			total = whole(row[2])
		}
	}
	for _, row := range rows {
		if row[1] == sqlgen.InspectRows {
			continue
		}
		one, count := &found[whole(row[0])], whole(row[2])
		switch row[1] {
		case sqlgen.InspectColumn:
			one.Filled = Filled{Rows: total, Distinct: whole(row[3]), Min: text(row[4]), Max: text(row[5])}
			if total > 0 {
				one.EmptyPercent = math.Round(float64(total-count)/float64(total)*1000) / 10
			}
		case sqlgen.InspectCommon:
			one.Common = append(one.Common, CommonValue{written(row[4]), count})
		case sqlgen.InspectSpread:
			lowest, highest := number(row[4]), number(row[5])
			if len(one.Spread) == 0 {
				one.Spread = make([]SpreadPart, sqlgen.SpreadParts)
				step := (highest - lowest) / sqlgen.SpreadParts
				for n := range one.Spread {
					one.Spread[n].From = placed(lowest+step*float64(n), one.Type)
					one.Spread[n].To = placed(lowest+step*float64(n+1), one.Type)
				}
			}
			// The highest value is the end of the last part.
			one.Spread[min(max(whole(row[3]), 0), sqlgen.SpreadParts-1)].Rows += count
		}
	}
	for n := range found {
		one := &found[n]
		slices.SortStableFunc(one.Common, func(a, b CommonValue) int { return cmp.Compare(b.Rows, a.Rows) })
		if len(one.Common) > 0 && one.Common[0].Rows == 1 && one.Distinct > sqlgen.CommonValues {
			one.Common = []CommonValue{} // each row has another
		}
		if one.Distinct <= sqlgen.CommonValues {
			one.Spread = []SpreadPart{}
		} else if len(one.Spread) > 0 {
			one.Common = []CommonValue{}
		}
	}

	return found, total
}

// placed is a number, or a moment given in seconds as people write it.
func placed(at float64, kind result.Type) any {
	if kind == result.Number {
		return at
	}
	moment := time.UnixMicro(int64(at * 1e6)).UTC()
	if kind == result.Date {
		return moment.Format(time.DateOnly)
	}

	return moment.Format(time.DateTime)
}

func written(cell any) string {
	if words := text(cell); words != nil {
		return *words
	}

	return ""
}

func text(cell any) *string {
	if words, ok := cell.(string); ok {
		return &words
	}

	return nil
}

// number reads a cell that a cast made a text, and a count that came as one.
func number(cell any) float64 {
	switch n := cell.(type) {
	case int64:
		return float64(n)
	case float64:
		return n
	case string:
		read, _ := strconv.ParseFloat(n, 64)

		return read
	}

	return 0
}

func whole(cell any) int64 { return int64(number(cell)) }

func (i *inspector) join(ctx context.Context, join transform.Join, counted bool) (*InspectedJoin, error) {
	seen := &InspectedJoin{Kind: join.Kind, Left: join.Left, Right: join.Right, On: []transform.Pair{}}
	unknown := func(why string) (*InspectedJoin, error) {
		seen.Unknown = &why

		return seen, nil
	}
	if join.Unread != "" {
		return unknown(string(join.Unread))
	}
	match := sqlgen.Pairing{Left: join.Left, Right: join.Right}
	same := true
	for _, pair := range join.On {
		if !i.shows(join.Left, pair.Left) || !i.shows(join.Right, pair.Right) {
			return unknown(unknownHidden)
		}
		left, right := i.typeOf(join.Left, pair.Left), i.typeOf(join.Right, pair.Right)
		isWhole := wholeNumbers[left] && wholeNumbers[right]
		same = same && (isWhole || left == right)
		match.LeftColumns, match.RightColumns = append(match.LeftColumns, pair.Left), append(match.RightColumns, pair.Right)
		match.Whole = append(match.Whole, isWhole)
	}
	seen.On = join.On
	if !same {
		return unknown(unknownTypes)
	}
	if !counted {
		return unknown(unknownMany)
	}
	match.OneIn = 1
	for _, table := range []string{join.Left, join.Right} {
		if rows := i.find(table).Rows; rows != nil {
			match.OneIn = max(match.OneIn, (*rows+i.limits.Rows-1)/i.limits.Rows)
		}
	}
	rows, problem, err := i.ask(ctx, func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
		return sqlgen.Matches(rows, i.source.Engine, match)
	})
	if err != nil {
		return nil, err
	}
	if problem != nil {
		return unknown(*problem)
	}
	seen.Found = joined(rows[0], join.Kind, match.OneIn)

	return seen, nil
}

// joined reads the row that sqlgen.Matches asks for.
func joined(row []any, kind string, oneIn int64) *JoinedFound {
	found := &JoinedFound{OneIn: oneIn}
	pairs := number(row[2*sqlgen.MatchColumns])
	sides := []*JoinedSide{&found.Left, &found.Right}
	for n, side := range sides {
		cells := row[n*sqlgen.MatchColumns:]
		read := number(cells[2])
		*side = JoinedSide{Rows: whole(cells[0]), Empty: whole(cells[1]), Matched: whole(cells[3]), Many: whole(cells[4]), Most: whole(cells[5])}
		if oneIn > 1 && read > 0 {
			share := float64(side.Rows-side.Empty) / read
			side.Matched, side.Many = int64(math.Round(float64(side.Matched)*share)), int64(math.Round(float64(side.Many)*share))
		}
	}
	found.After = int64(pairs) * oneIn
	if kind == transform.Left || kind == transform.Full {
		found.After += found.Left.Rows - found.Left.Matched
	}
	if kind == transform.Right || kind == transform.Full {
		found.After += found.Right.Rows - found.Right.Matched
	}

	return found
}

// wholeNumbers are the types that compare as they are, and fit in the largest of them.
var wholeNumbers = map[string]bool{
	"TINYINT": true, "SMALLINT": true, "INTEGER": true, "BIGINT": true, "UTINYINT": true, "USMALLINT": true, "UINTEGER": true,
}

func (i *inspector) shows(table, column string) bool {
	return slices.ContainsFunc(i.shown[table], func(one sqlgen.Inspected) bool { return one.Name == column })
}

func (i *inspector) typeOf(table, column string) string {
	for _, field := range i.find(table).Fields.V {
		if field.Name == column {
			return strings.ToUpper(field.Type)
		}
	}

	return ""
}

// origins puts beside each column the one that it came from, with one query for each table.
func (i *inspector) origins(ctx context.Context, reading *transform.Reading, seen *Inspection) error {
	of := map[string][]int{}
	var tables []string
	for n := range seen.Columns {
		place, known := reading.Columns[strings.ToLower(seen.Columns[n].Name)]
		if !known || !i.shows(place.Table, place.Column) {
			continue
		}
		seen.Columns[n].Origin = &InspectedOrigin{Table: place.Table, Column: place.Column}
		if of[place.Table] == nil {
			tables = append(tables, place.Table)
		}
		of[place.Table] = append(of[place.Table], n)
	}
	for _, table := range tables {
		columns := slices.DeleteFunc(slices.Clone(i.shown[table]), func(one sqlgen.Inspected) bool {
			return !slices.ContainsFunc(of[table], func(at int) bool { return seen.Columns[at].Origin.Column == one.Name })
		})
		found, sampled, _, err := i.look(ctx, table, columns)
		if err != nil {
			return err
		}
		for _, at := range of[table] {
			from := seen.Columns[at].Origin
			if n := slices.IndexFunc(found, func(one InspectedColumn) bool { return one.Name == from.Column }); n >= 0 {
				from.Filled, from.SampledRows = &found[n].Filled, sampled
			}
		}
	}

	return nil
}
