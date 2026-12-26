package scim

import (
	"encoding/json/v2"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// maxCount is the longest page.
const maxCount = 200

// Page is the part of a list that was asked for. The first resource has the number 1.
type Page struct{ Start, Count int }

// ReadPage never fails: the protocol says what each odd value stands for.
func ReadPage(query url.Values, size int) Page {
	page := Page{1, size}
	if start, err := strconv.ParseInt(query.Get("startIndex"), 10, 32); err == nil {
		page.Start = max(1, int(start))
	}
	if count, err := strconv.Atoi(query.Get("count")); err == nil {
		page.Count = count
	}
	page.Count = min(max(0, page.Count), maxCount)

	return page
}

// List is an answer with resources.
type List[R any] struct {
	Schemas      []string `json:"schemas"`
	TotalResults int      `json:"totalResults"`
	StartIndex   int      `json:"startIndex"`
	ItemsPerPage int      `json:"itemsPerPage"`
	Resources    []R      `json:"Resources"`
}

func (p Page) List[R any](resources []R, total int) List[R] {
	return List[R]{[]string{"urn:ietf:params:scim:api:messages:2.0:ListResponse"}, total, p.Start, len(resources), resources}
}

// Filter is one comparison. Providers send no more than that, and a filter read wrongly
// makes a directory take the access of the wrong people: anything else is refused.
type Filter struct{ Attribute, Operator, Value string }

var comparison = regexp.MustCompile(`(?is)^([a-z][\w.:$-]*)\s+(?:(pr)|(eq|ne|co|sw|ew)\s+("(?:[^"\\]|\\.)*"|true|false))$`)

// ReadFilter returns nil without a filter. The attributes a filter may have are in lower
// case.
func ReadFilter(raw string, attributes ...string) (*Filter, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := comparison.FindStringSubmatch(raw)
	if parts == nil {
		return nil, invalidFilter(`Only a single comparison is supported, e.g. userName eq "user@example.com". ` +
			"Grouping, and/or/not and value paths are not implemented.")
	}
	filter := Filter{Attribute: strings.ToLower(parts[1][strings.LastIndex(parts[1], ":")+1:]), Operator: strings.ToLower(parts[2] + parts[3])}
	if !slices.Contains(attributes, filter.Attribute) {
		return nil, invalidFilter(`Filtering on "` + parts[1] + `" is not supported.`)
	}
	if quoted := strings.HasPrefix(parts[4], `"`); quoted {
		if err := json.Unmarshal([]byte(parts[4]), &filter.Value); err != nil || strings.ContainsRune(filter.Value, 0) {
			return nil, invalidFilter("The value of the filter is not a JSON string.")
		}
	} else {
		filter.Value = strings.ToLower(parts[4])
	}

	return &filter, nil
}

func invalidFilter(detail string) *Error { return badRequest("invalidFilter", "%s", detail) }

// Active reads a filter on the only attribute that is not text.
func (f *Filter) Active() (bool, error) {
	wanted, err := truth("active", f.Value)
	if err != nil || f.Operator != "eq" && f.Operator != "ne" {
		return false, invalidFilter("`active` can only be compared with eq or ne, to true or false.")
	}

	return wanted == (f.Operator == "eq"), nil
}

var wildcards = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Where is the comparison in SQL. Only the code names columns.
func (f *Filter) Where(column string) (string, []any) {
	value := strings.ToLower(f.Value)
	like := func(pattern string) (string, []any) {
		return "LOWER(" + column + `) LIKE ? ESCAPE '\'`, []any{pattern}
	}
	switch f.Operator {
	case "pr":
		return column + " <> ''", nil
	case "ne":
		return "(" + column + " IS NULL OR LOWER(" + column + ") <> ?)", []any{value}
	case "co":
		return like("%" + wildcards.Replace(value) + "%")
	case "sw":
		return like(wildcards.Replace(value) + "%")
	case "ew":
		return like("%" + wildcards.Replace(value))
	}

	return "LOWER(" + column + ") = ?", []any{value}
}
