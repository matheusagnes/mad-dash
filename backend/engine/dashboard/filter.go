package dashboard

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/period"
	"app/engine/sqlgen"
)

const maxOptionsRead = 200

// Filter is a control of the dashboard that changes many cards at once.
type Filter struct {
	Key      string     `json:"key"`
	Label    string     `json:"label"`
	Type     FilterType `json:"type"`
	Multiple bool       `json:"multiple,omitzero"`
	Options  []Option   `json:"options,omitzero"`
	// Source is where the options are read from, when nobody wrote them.
	Source   *OptionsSource `json:"optionsSource,omitzero"`
	Default  any            `json:"default,omitzero"` // a scalar or a list of them
	Required bool           `json:"required,omitzero"`
	// Place is what a location says: a country, a state, a city or a postal code.
	Place string `json:"place,omitzero"`
	// Group is the name that some filters are shown under.
	Group string `json:"group,omitzero"`
	// In is the note or the widget that shows the filter. It is with the others when empty, and
	// when there is nothing like that anymore.
	In string `json:"in,omitzero"`
	// Session keeps the choice for the other dashboards that somebody opens after this one.
	Session bool `json:"session,omitzero"`
}

type FilterType string

const (
	Text      FilterType = "text"
	Number    FilterType = "number"
	Date      FilterType = "date"
	DateRange FilterType = "date_range" // last-30-days, or 2025-01-01..2025-01-31, open when a side is empty
	Select    FilterType = "select"
	Boolean   FilterType = "boolean" // 1 or 0
	// Period changes how the charts group their dates: by day, week, month, quarter or year.
	Period FilterType = "period"
	// Location is a name of a place, which the reader sees in full.
	Location FilterType = "location"
	// ID is the exact number or code of something, or several of them.
	ID FilterType = "id"
)

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type OptionsSource struct {
	Dataset string `json:"dataset"`
	Field   string `json:"field"`
	Limit   int    `json:"limit"`
	// By are the other filters that leave fewer options here, by their keys, and the field of
	// the dataset that each one is about.
	By map[string]string `json:"by,omitzero"`
}

// ParseFilters reads the decoded JSON of the filters of a dashboard. It leaves out what is
// not a filter, like ParseLayout.
func ParseFilters(value any) ([]Filter, error) {
	values, ok := value.([]any)
	if !ok {
		return nil, failure.New(failure.Invalid, "The filters must be a list.", failure.Details("field", "filters"))
	}
	if len(values) > MaxFilters {
		return nil, tooMany("filters", "filters", MaxFilters)
	}
	filters := []Filter{}
	for _, value := range values {
		object, _ := asObject(value)
		filter, ok, err := parseFilter(object)
		if err != nil {
			return nil, err
		}
		if ok && find(filters, filter.Key) == nil {
			filters = append(filters, filter)
		}
	}

	return filters, nil
}

func parseFilter(object *ordered.Map) (filter Filter, ok bool, err error) {
	filter = Filter{
		Key:      identifier(object, "key"),
		Label:    cut(strings.TrimSpace(get[string](object, "label")), maxLabel),
		Type:     Text,
		Multiple: get[bool](object, "multiple"),
		Source:   parseSource(object),
		Required: get[bool](object, "required"),
		Group:    cut(strings.TrimSpace(get[string](object, "group")), maxTab),
		In:       get[string](object, "in"),
		Session:  get[bool](object, "session"),
	}
	if !clientID.MatchString(filter.In) {
		filter.In = ""
	}
	if filter.Label == "" {
		filter.Label = filter.Key
	}
	if written, _ := object.Get("type"); written != nil {
		filter.Type = FilterType(oneOf(get[string](object, "type"),
			string(Text), string(Number), string(Date), string(DateRange), string(Select), string(Boolean), string(Period), string(Location), string(ID)))
	}
	if value, _ := object.Get("default"); isDefault(value) {
		filter.Default = value
	}
	filter.Options, err = parseOptions(object)
	switch filter.Type {
	case Period:
		filter.periods()
	case Location:
		filter.Place = oneOf(get[string](object, "place"), "country", "state", "city", "postal")
	case ID:
		filter.Options, filter.Source = nil, nil // whoever has the number types it
	}

	return filter, filter.Key != "" && filter.Type != "", err
}

// periods leaves only options that a chart can be grouped by.
func (f *Filter) periods() {
	f.Source, f.Multiple = nil, false
	f.Options = slices.DeleteFunc(f.Options, func(o Option) bool { return !slices.Contains(sqlgen.Calendar, o.Value) })
	if len(f.Options) == 0 {
		f.Options = nil
		for _, period := range sqlgen.Calendar[:3] {
			f.Options = append(f.Options, Option{Value: period, Label: period})
		}
	}
	if !f.offers(f.Default) {
		f.Default = nil
	}
}

// offers tells whether a value is one of the options that the author wrote.
func (f *Filter) offers(value any) bool {
	return slices.ContainsFunc(f.Options, func(o Option) bool { return o.Value == scalarText(value) })
}

func (f *Filter) offersAll(value any) bool {
	return !slices.ContainsFunc(split(value, ","), func(v any) bool { return !f.offers(v) })
}

func parseOptions(object *ordered.Map) ([]Option, error) {
	values, err := list(object, "filters", "options", maxOptions)
	if err != nil {
		return nil, err
	}
	var options []Option
	for _, value := range values {
		label := value
		if object, ok := value.(*ordered.Map); ok {
			value, _ = object.Get("value")
			label, _ = object.Get("label")
		}
		option := Option{Value: scalarText(value), Label: scalarText(label)}
		if option.Label == "" {
			option.Label = option.Value
		}
		if option.Value != "" && !slices.ContainsFunc(options, func(o Option) bool { return o.Value == option.Value }) {
			options = append(options, option)
		}
	}

	return options, nil
}

func parseSource(filter *ordered.Map) *OptionsSource {
	object := get[*ordered.Map](filter, "optionsSource")
	if object == nil {
		return nil
	}
	source := &OptionsSource{
		Dataset: strings.ToLower(get[string](object, "dataset")),
		Field:   identifier(object, "field"),
		Limit:   between(object, "limit", maxOptionsRead, 1, maxOptionsRead),
	}
	if source.Field == "" || !ulid.MatchString(source.Dataset) {
		return nil
	}
	if by := get[*ordered.Map](object, "by"); by != nil {
		for key := range by.All() {
			if field := identifier(by, key); field != "" && model.IsIdentifier(key) && key != get[string](filter, "key") {
				if source.By == nil {
					source.By = map[string]string{}
				}
				source.By[key] = field
			}
		}
	}

	return source
}

func isDefault(value any) bool {
	if values, ok := value.([]any); ok {
		return len(values) > 0 && !slices.ContainsFunc(values, func(v any) bool { return !isScalar(v) })
	}

	return isScalar(value)
}

func find(filters []Filter, key string) *Filter {
	if i := slices.IndexFunc(filters, func(f Filter) bool { return f.Key == key }); i >= 0 {
		return &filters[i]
	}

	return nil
}

// ParseValues reads the values of filters or parameters from the URL.
func ParseValues(text string) (map[string]any, error) {
	if text == "" {
		return nil, nil
	}
	value, err := ordered.Decode([]byte(text))
	object, ok := asObject(value)
	if err != nil || !ok {
		return nil, failure.New(failure.InvalidParams, "The values must be a JSON object.", failure.Details("reason", "invalid_json"))
	}
	values := map[string]any{}
	for name, value := range object.All() {
		values[name] = value
	}

	return values, nil
}

// Values reads the values of filters that came in the body of a request. It is not ok with
// something that no filter could have.
func Values(written any) (values map[string]any, ok bool) {
	object, ok := asObject(written)
	values = map[string]any{}
	for key, value := range object.All() {
		ok = ok && model.IsIdentifier(key) && (value == "" || isDefault(value))
		values[key] = value
	}

	return values, ok
}

// Known leaves out the values of filters that are gone, and of the ones that changed into
// something that does not take them.
func (b *Board) Known(values map[string]any) map[string]any {
	known := map[string]any{}
	for key, value := range values {
		filter := find(b.Filters, key)
		if filter != nil && (filter.blank(value) || len(filter.Options) == 0 || filter.offersAll(value)) {
			known[key] = value
		}
	}
	if len(known) == 0 {
		return nil
	}

	return known
}

// blank tells that a value asks for nothing, in any of the ways the studio writes it.
func (f *Filter) blank(value any) bool {
	switch value := value.(type) {
	case nil:
		return true
	case string:
		return value == "" || f.Type == DateRange && value == ".."
	case []any:
		return !slices.ContainsFunc(value, func(v any) bool { return !f.blank(v) })
	}

	return false
}

// dated gives a filter of dates the days of a period. Where only one day fits, it is the
// first one.
func (f *Filter) dated(value any, today time.Time) any {
	switch f.Type {
	case Date:
		if text, ok := value.(string); ok {
			return period.First(text, today)
		}
	case DateRange:
		// What is not a range is refused where it is used.
		if from, to, ok := period.Range(scalarText(f.joined(value)), today); ok {
			return from + ".." + to
		}
	}

	return value
}

// joined is the value for a parameter, which holds only one.
func (f *Filter) joined(value any) any {
	values, ok := value.([]any)
	if !ok || slices.ContainsFunc(values, func(v any) bool { return v != nil && !isScalar(v) }) {
		return value
	}
	if f.blank(value) {
		return ""
	}
	texts := make([]string, len(values))
	for i, value := range values {
		texts[i] = scalarText(value)
	}
	if f.Type == DateRange {
		return strings.Join(texts, "..")
	}

	return strings.Join(texts, ",")
}

// listed is the value for a parameter that takes a list. Only a filter of several values writes
// them with commas: in another one, a comma is part of the value.
func (f *Filter) listed(value any) any {
	if f.blank(value) || !f.Multiple {
		return value
	}

	return split(value, ",")
}

func isScalar(value any) bool {
	switch value.(type) {
	case string, bool, int64, float64:
		return true
	}

	return false
}

// scalarText is empty for what is not a scalar.
func scalarText(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case int64:
		return strconv.FormatInt(value, 10)
	case float64:
		return ordered.FormatFloat(value)
	case bool:
		if value {
			return "1"
		}

		return "0"
	}

	return ""
}
