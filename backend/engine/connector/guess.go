package connector

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"app/engine/ordered"
)

var (
	wholeNumber  = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,17})$`)
	pointNumber  = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,14})\.[0-9]+$`)
	commaNumber  = regexp.MustCompile(`^-?(?:R\$ ?|\$ ?|€ ?)?-?([0-9]{1,3}(\.[0-9]{3})+|[0-9]+),[0-9]+$`)
	thousands    = regexp.MustCompile(`^-?(?:R\$ ?|\$ ?|€ ?)?-?[0-9]{1,3}(\.[0-9]{3})+$`)
	day          = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2}|[0-9]{2}/[0-9]{2}/[0-9]{4})$`)
	dayAndTime   = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2}[T ]|[0-9]{2}/[0-9]{2}/[0-9]{4} )[0-9]{2}:[0-9]{2}`)
	yesOrNo      = regexp.MustCompile(`^(?i:true|false)$`)
	notInAName   = regexp.MustCompile(`[^a-z0-9]+`)
	personalName = regexp.MustCompile(`(^|_)(e_?mail|mail|phone|telefone|celular|mobile|whatsapp|cpf|cnpj|rg|document|documento|passport|birth|birthday|nascimento|address|endereco|street|first_name|last_name|full_name|customer_name|contact_name|nome_do_cliente|nome_cliente|nome_completo|ip|ip_address)(_|$)`)
)

// guess finds out what the values of a column are, one by one.
type guess struct {
	is    Type
	comma bool // the decimals come after a comma
	point bool // or after a point
}

func (g *guess) see(value any) {
	is := Type("")
	switch value := value.(type) {
	case nil:
		return
	case bool:
		is = Boolean
	case int64:
		is = Integer
	case float64:
		is = Number
	case string:
		text := strings.TrimSpace(value)
		switch {
		case text == "":
			return
		case wholeNumber.MatchString(text):
			is = Integer
		case thousands.MatchString(text):
			is, g.comma = Number, g.comma || strings.ContainsAny(text, "$€")
		case pointNumber.MatchString(text):
			is, g.point = Number, true
		case commaNumber.MatchString(text):
			is, g.comma = Number, true
		case day.MatchString(text):
			is = Date
		case dayAndTime.MatchString(text):
			is = Moment
		case yesOrNo.MatchString(text):
			is = Boolean
		default:
			is = Text
		}
		if _, ok := Cast(text, is, time.UTC); !ok && (is == Date || is == Moment) {
			is = Text // 99/99/2026
		}
	default:
		is = Text
	}
	switch {
	case g.is == "" || g.is == is:
		g.is = is
	case (g.is == Integer || g.is == Number) && (is == Integer || is == Number):
		g.is = Number
	case (g.is == Date || g.is == Moment) && (is == Date || is == Moment):
		g.is = Moment
	default:
		g.is = Text
	}
}

func (g *guess) column(name, from, label string) Column {
	column := Column{Name: name, From: from, Label: label, Type: g.is, Personal: personalName.MatchString(name)}
	if column.Type == "" || column.Type == Number && g.comma && g.point {
		column.Type = Text
	}
	// 1.234 is a thousand when another number of the column has a comma.
	column.Comma = column.Type == Number && g.comma

	return column
}

// unComma writes a number with a comma the way that the rest of the world reads it.
func unComma(text string) string {
	text = strings.NewReplacer("R$", "", "$", "", "€", "", " ", "", "\u00a0", "", ".", "").Replace(text)

	return strings.Replace(text, ",", ".", 1)
}

// SafeName makes a name for SQL out of a title, or gives an empty one.
func SafeName(title string) string {
	const longest = 60

	plain, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), title)
	if err != nil {
		plain = title
	}
	name := strings.Trim(notInAName.ReplaceAllString(strings.ToLower(plain), "_"), "_")
	if name != "" && name[0] >= '0' && name[0] <= '9' {
		name = "c_" + name
	}

	return strings.TrimRight(name[:min(len(name), longest)], "_")
}

// names gives each title a name of its own.
func names(titles []string) []string {
	used, given := map[string]bool{}, make([]string, len(titles))
	for i, title := range titles {
		base := SafeName(title)
		if base == "" {
			base = fmt.Sprintf("column_%d", i+1)
		}
		name := base
		for again := 2; used[name]; again++ {
			name = fmt.Sprintf("%s_%d", base, again)
		}
		used[name], given[i] = true, name
	}

	return given
}

// sampled is how many rows a person sees before they decide.
const sampled = 10

// previewOf describes records whose shape nobody knows. What is inside of a record inside of
// a record is a column too, and lists are one text.
func previewOf(records []any) *Preview {
	const deepest, most = 3, 200

	var paths []string
	guesses := map[string]*guess{}
	var walk func(prefix string, value any, depth int)
	walk = func(prefix string, value any, depth int) {
		inside, ok := value.(*ordered.Map)
		if !ok || depth == deepest {
			if prefix == "" {
				return
			}
			if guesses[prefix] == nil {
				if len(paths) == most {
					return
				}
				guesses[prefix] = &guess{}
				paths = append(paths, prefix)
			}
			guesses[prefix].see(value)

			return
		}
		for name, value := range inside.All() {
			if strings.Contains(name, ".") {
				continue // it could not be found again
			}
			path := name
			if prefix != "" {
				path = prefix + "." + name
			}
			walk(path, value, depth+1)
		}
	}
	for _, record := range records {
		walk("", record, 0)
	}

	preview := &Preview{Places: []string{}, Columns: make([]Column, len(paths)), Rows: [][]string{}, Key: []string{}}
	for i, name := range names(paths) {
		preview.Columns[i] = guesses[paths[i]].column(name, paths[i], paths[i])
	}
	for _, record := range records[:min(len(records), sampled)] {
		row := make([]string, len(paths))
		for i, path := range paths {
			if value := At(record, path); value != nil {
				text, _ := Cast(value, Text, time.UTC)
				row[i], _ = text.(string)
			}
		}
		preview.Rows = append(preview.Rows, row)
	}
	for _, column := range preview.Columns {
		if slices.Contains([]string{"id", "uuid", "ulid", "code", "codigo"}, column.Name) {
			preview.Key = append(preview.Key, column.Name)

			break
		}
	}

	return preview
}

// Top are the names at the first level of the records, to notice the new ones later.
func top(columns []Column) []string {
	var found []string
	for _, column := range columns {
		name, _, _ := strings.Cut(column.From, ".")
		if !slices.Contains(found, name) {
			found = append(found, name)
		}
	}

	return found
}

// columnsOf reads the columns that somebody chose.
func columnsOf(options map[string]any) ([]Column, error) {
	chosen, _ := options["columns"].([]any)
	columns := make([]Column, 0, len(chosen))
	seen := map[string]bool{}
	for _, one := range chosen {
		field := func(name string) any { return option(one, name) }
		column := Column{
			Name: plain(field("name")), From: plain(field("from")), Label: plain(field("label")), Type: Type(plain(field("type"))),
			Money: field("money") == true, Percent: field("percent") == true, Personal: field("personal") == true, Comma: field("comma") == true,
		}
		if column.Name == "" || SafeName(column.Name) != column.Name || seen[column.Name] || column.From == "" || !slices.Contains(Types, column.Type) {
			return nil, fail(Rejected, "columns."+strconv.Itoa(len(columns)))
		}
		seen[column.Name] = true
		columns = append(columns, column)
	}
	if len(columns) == 0 || len(columns) > 200 {
		return nil, fail(Rejected, "columns")
	}

	return columns, nil
}

// option reads a value of something that came as JSON, by either of the readers.
func option(in any, name string) any {
	switch in := in.(type) {
	case map[string]any:
		return in[name]
	case *ordered.Map:
		value, _ := in.Get(name)

		return value
	}

	return nil
}
