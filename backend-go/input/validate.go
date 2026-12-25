package input

import (
	"context"
	"math/big"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.laravel.com/web"

	"app/api"
	"app/engine/phpjson"
)

// Field is one line of a PHP rules array. Its rules are the same text,
// "required|string|max:255", or a Rule for what text cannot say.
type Field struct {
	Name  string
	Rules []any
}

func F(name string, rules ...any) Field { return Field{name, rules} }

// Rule is one condition. Check runs only for a value that is there, unless the rule
// is one of the implicit ones.
type Rule struct {
	Name       string
	Parameters []string
	Check      func(ctx context.Context, value any) (bool, error)
}

// In accepts one of the values.
func In(values ...string) Rule { return Rule{Name: "in", Parameters: values} }

// Matching accepts a text that the test accepts. Its failure is called regex, as in PHP.
func Matching(test func(string) bool) Rule {
	return Rule{Name: "regex", Check: func(_ context.Context, value any) (bool, error) {
		text, ok := value.(string)

		return ok && test(text), nil
	}}
}

// implicit rules also run for a missing or empty value, and end the field's checks
// when they fail.
var implicit = []string{"required", "required_without", "present"}

// Validate returns the validated fields, or the 422 that lists every failed rule.
func (d Data) Validate(ctx context.Context, fields ...Field) (Data, error) {
	failures := &phpjson.Map{}
	var checked []attribute
	for _, field := range fields {
		rules := parse(field.Rules)
		for _, path := range d.expand(field.Name) {
			a := attribute{path: path, pattern: field.Name, rules: rules, data: d}
			failed, err := a.check(ctx)
			if err != nil {
				return Data{}, err
			}
			if len(failed) > 0 {
				failures.Set(path, failed)
			}
			checked = append(checked, a)
		}
	}
	if failures.Len() > 0 {
		return Data{}, api.Invalid(failures)
	}

	return d.only(checked), nil
}

type attribute struct {
	path, pattern string
	rules         []Rule
	data          Data
}

func parse(sources []any) []Rule {
	var rules []Rule
	for _, source := range sources {
		text, ok := source.(string)
		if !ok {
			rules = append(rules, source.(Rule))
			continue
		}
		for one := range strings.SplitSeq(text, "|") {
			name, parameters, has := strings.Cut(one, ":")
			rule := Rule{Name: name}
			if has {
				rule.Parameters = strings.Split(parameters, ",")
			}
			rules = append(rules, rule)
		}
	}

	return rules
}

func (a attribute) has(names ...string) bool {
	return slices.ContainsFunc(a.rules, func(rule Rule) bool { return slices.Contains(names, rule.Name) })
}

func (a attribute) check(ctx context.Context) (failed []any, err error) {
	value, present := a.data.Get(a.path)
	if a.has("sometimes") && !present {
		return nil, nil
	}

	for _, rule := range a.rules {
		if rule.Name == "required_without" {
			rule.Parameters = a.siblings(rule.Parameters)
		}
		mustRun := slices.Contains(implicit, rule.Name)
		text, isText := value.(string)
		switch {
		case rule.Name == "sometimes", rule.Name == "nullable", rule.Name == "bail":
			continue
		case !mustRun && (!present || isText && strings.Trim(text, " \t\n\r\x00\v") == ""):
			continue
		case !mustRun && value == nil && a.has("nullable"):
			continue
		case (rule.Name == "unique" || rule.Name == "exists") && len(failed) > 0:
			continue
		}

		ok := false
		if rule.Check != nil {
			ok, err = rule.Check(ctx, value)
		} else {
			ok = a.passes(rule, value, present)
		}
		if err != nil {
			return nil, err
		}
		if ok {
			continue
		}

		text = rule.Name
		if len(rule.Parameters) > 0 {
			text += ":" + strings.Join(rule.Parameters, ",")
		}
		failed = append(failed, text)
		if mustRun || a.has("bail") {
			break
		}
	}

	return failed, nil
}

func (a attribute) passes(rule Rule, value any, present bool) bool {
	switch rule.Name {
	case "required":
		return filled(value)
	case "required_without":
		for _, other := range rule.Parameters {
			if sibling, _ := a.data.Get(other); !filled(sibling) {
				return filled(value)
			}
		}

		return true
	case "present":
		return present
	case "string":
		_, ok := value.(string)

		return ok
	case "boolean":
		return value == true || value == false || value == int64(0) || value == int64(1) || value == "0" || value == "1"
	case "integer":
		return isInteger(value)
	case "numeric":
		_, ok := numeric(value)

		return ok
	case "array":
		if !isArray(value) {
			return false
		}
		for key := range phpjson.Entries(value) {
			if len(rule.Parameters) > 0 && !slices.Contains(rule.Parameters, key) {
				return false
			}
		}

		return true
	case "list":
		_, ok := value.([]any)

		return ok
	case "in":
		return a.in(rule, value)
	case "email":
		text, ok := value.(string)

		return ok && IsEmail(text)
	case "min", "max", "size", "between":
		return a.compareSize(rule, value)
	case "file":
		_, ok := value.(*web.Upload)

		return ok
	case "distinct":
		return a.distinct(value, slices.Contains(rule.Parameters, "strict"))
	}

	panic("input: there is no rule " + rule.Name)
}

// siblings fills the asterisks in the names of other fields with the keys of this one.
func (a attribute) siblings(names []string) []string {
	pattern, path := strings.Split(a.pattern, "."), strings.Split(a.path, ".")
	filled := make([]string, len(names))
	for n, name := range names {
		parts := strings.Split(name, ".")
		for i, part := range parts {
			if part == "*" && i < len(pattern) && pattern[i] == "*" {
				parts[i] = path[i]
			}
		}
		filled[n] = strings.Join(parts, ".")
	}

	return filled
}

func (a attribute) in(rule Rule, value any) bool {
	if isArray(value) {
		if !a.has("array") {
			return false
		}
		for _, item := range phpjson.Entries(value) {
			if isArray(item) || !slices.Contains(rule.Parameters, Text(item)) {
				return false
			}
		}

		return true
	}

	return slices.ContainsFunc(rule.Parameters, func(parameter string) bool { return looselyEqual(Text(value), parameter) })
}

func (a attribute) compareSize(rule Rule, value any) bool {
	size, ok := new(big.Rat), true
	number, isNumber := numeric(value)
	file, isFile := value.(*web.Upload)
	switch {
	case isNumber && a.has("integer", "numeric", "decimal"):
		size, ok = size.SetString(number)
	case isArray(value):
		count := 0
		for range phpjson.Entries(value) {
			count++
		}
		size.SetInt64(int64(count))
	case isFile: // in kilobytes
		size.SetFrac64(file.Size, 1024)
	default:
		size.SetInt64(int64(utf8.RuneCountInString(Text(value))))
	}
	if !ok {
		return false
	}

	limit := func(i int) int {
		bound, _ := new(big.Rat).SetString(rule.Parameters[i])

		return size.Cmp(bound)
	}
	switch rule.Name {
	case "min":
		return limit(0) >= 0
	case "max":
		return limit(0) <= 0
	case "size":
		return limit(0) == 0
	}

	return limit(0) >= 0 && limit(1) <= 0
}

func (a attribute) distinct(value any, strict bool) bool {
	for _, path := range a.data.expand(a.pattern) {
		other, ok := a.data.Get(path)
		if !ok || path == a.path {
			continue
		}
		if other == value || !strict && !isArray(other) && !isArray(value) && looselyEqual(Text(other), Text(value)) {
			return false
		}
	}

	return true
}

// expand lists the paths a name with asterisks stands for in this data.
func (d Data) expand(name string) []string {
	before, after, wild := strings.Cut(name, "*")
	if !wild {
		return []string{name}
	}
	parent := strings.TrimSuffix(before, ".")
	value := d.root
	if parent != "" {
		value, _ = d.Get(parent)
	}
	var paths []string
	for key := range phpjson.Entries(value) {
		paths = append(paths, d.expand(join(parent, key)+after)...)
	}

	return paths
}

// only keeps the fields that have rules. An array with rules for its entries keeps
// just those entries.
func (d Data) only(checked []attribute) Data {
	out := &phpjson.Map{}
	for _, a := range checked {
		value, ok := d.Get(a.path)
		if !ok {
			continue
		}
		whole := slices.ContainsFunc(a.rules, func(rule Rule) bool {
			return (rule.Name == "array" || rule.Name == "list") && rule.Parameters == nil
		})
		entries := slices.ContainsFunc(checked, func(b attribute) bool { return strings.HasPrefix(b.path, a.path+".") })
		if value != nil && whole && entries {
			continue
		}
		set(out, strings.Split(a.path, "."), value)
	}
	for key, value := range out.All() {
		out.Set(key, phpjson.Simplify(value))
	}

	return Data{out}
}

func set(target *phpjson.Map, path []string, value any) {
	for _, key := range path[:len(path)-1] {
		next, _ := target.Get(key)
		nested, ok := next.(*phpjson.Map)
		if !ok {
			nested = &phpjson.Map{}
			for key, item := range phpjson.Entries(next) {
				nested.Set(key, item)
			}
			target.Set(key, nested)
		}
		target = nested
	}
	target.Set(path[len(path)-1], value)
}

func isArray(value any) bool {
	switch value.(type) {
	case []any, *phpjson.Map:
		return true
	}

	return false
}

func filled(value any) bool {
	switch value := value.(type) {
	case nil:
		return false
	case string:
		return strings.Trim(value, " \t\n\r\x00\v") != ""
	case []any:
		return len(value) > 0
	case *phpjson.Map:
		return value.Len() > 0
	}

	return true
}

// Text is what PHP writes when it needs a value as text.
func Text(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case bool:
		if value {
			return "1"
		}
	case int64:
		return strconv.FormatInt(value, 10)
	case float64:
		return strings.Replace(phpjson.FormatFloat(value), "e", "E", 1)
	}

	return ""
}

func isInteger(value any) bool {
	text := strings.Trim(Text(value), " \t\n\r\v\x00")
	digits := strings.TrimLeft(text, "+-")
	if len(text)-len(digits) > 1 || len(digits) > 1 && digits[0] == '0' {
		return false
	}
	_, err := strconv.ParseInt(text, 10, 64)

	return err == nil
}

func numeric(value any) (string, bool) {
	if _, isBool := value.(bool); isBool || value == nil || isArray(value) {
		return "", false
	}
	text := strings.Trim(Text(value), " \t\n\r\v\f")
	if text == "" || strings.Trim(text, "0123456789+-.eE") != "" {
		return "", false
	}
	_, ok := new(big.Rat).SetString(text)

	return text, ok
}

// looselyEqual is PHP's == between two texts: numbers compare by value.
func looselyEqual(a, b string) bool {
	if a == b {
		return true
	}
	x, xOK := numeric(a)
	y, yOK := numeric(b)
	if !xOK || !yOK {
		return false
	}
	m, _ := new(big.Rat).SetString(x)
	n, _ := new(big.Rat).SetString(y)

	return m.Cmp(n) == 0
}

// IsEmail follows the RFC as PHP's validator does: a domain needs no dot.
func IsEmail(text string) bool {
	at := strings.LastIndexByte(text, '@')
	if at < 1 || strings.ContainsAny(text, "\r\n") || !utf8.ValidString(text) {
		return false
	}
	local, domain := text[:at], text[at+1:]
	if quoted := len(local) > 2 && local[0] == '"' && local[len(local)-1] == '"'; quoted {
		if strings.Contains(strings.ReplaceAll(strings.ReplaceAll(local[1:len(local)-1], `\\`, ""), `\"`, ""), `"`) {
			return false
		}
	} else if !dotted(local, func(r rune) bool {
		return r >= utf8.RuneSelf || isAlphanumeric(r) || strings.ContainsRune("!#$%&'*+-/=?^_`{|}~", r)
	}) {
		return false
	}

	if literal, ok := strings.CutPrefix(domain, "["); ok {
		literal, closed := strings.CutSuffix(literal, "]")
		_, err := netip.ParseAddr(strings.TrimPrefix(literal, "IPv6:"))

		return closed && err == nil
	}
	for label := range strings.SplitSeq(domain, ".") {
		if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
	}

	return dotted(domain, func(r rune) bool { return r >= utf8.RuneSelf || isAlphanumeric(r) || r == '-' })
}

func dotted(text string, allowed func(rune) bool) bool {
	for part := range strings.SplitSeq(text, ".") {
		if part == "" || strings.ContainsFunc(part, func(r rune) bool { return !allowed(r) }) {
			return false
		}
	}

	return true
}

func isAlphanumeric(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}
