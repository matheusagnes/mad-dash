package connector

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Destination is a service that takes rows. It only writes in a place that was made for them, and
// each time puts all of them in the place of the ones from before: whoever reads it never sees half
// of the new ones.
type Destination interface {
	Connector
	Put(ctx context.Context, s *Session, rows *Rows) error
}

// Rows are what goes to a destination.
type Rows struct {
	Title   string
	Columns []Column // by name, with the title in Label
	Count   int
	// Each gives every row, with a value for each column: nil, string, int64 or float64.
	Each func(func([]any) error) error
	// Place is where the rows are kept, as Keep wrote it down the last time.
	Place Place
	// Keep writes down a place as soon as it is made, so that another try does not make a second one.
	Keep func(Place) error
	// Mark tells the tables made for these rows from the ones of somebody else.
	Mark string
}

// Place is where the rows of somebody are at a destination.
type Place map[string]string

// PlaceURL is the page that a person opens to see the rows.
const PlaceURL = "url"

// takesOnly is the part of a connector that a destination does not have.
type takesOnly struct{}

func (takesOnly) Accounts(context.Context, *Session) ([]Account, error) { return nil, nil }
func (takesOnly) Tables(*Account) ([]Table, error)                      { return nil, nil }
func (takesOnly) Read(context.Context, *Session, *Request, func([]any) error) (*Next, error) {
	return nil, fail(Rejected, "writes")
}

// Shape finds out what the columns of some rows are from all of their values.
type Shape struct{ seen []kinds }

type kinds struct{ integers, numbers, days, moments, texts bool }

var (
	dayText    = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	momentText = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}(:\d{2}(\.\d+)?)?$`)
)

func (s *Shape) See(row []any) {
	if s.seen == nil {
		s.seen = make([]kinds, len(row))
	}
	for i, value := range row {
		kind := &s.seen[i]
		switch value := value.(type) {
		case int64:
			kind.integers = true
		case float64:
			kind.numbers = true
		case string:
			if _, isDay := dateAlone(value); isDay {
				kind.days = true
			} else if _, isMoment := clockOf(value); isMoment {
				kind.moments = true
			} else {
				kind.texts = true
			}
		}
	}
}

func dateAlone(text string) (time.Time, bool) {
	if !dayText.MatchString(text) {
		return time.Time{}, false
	}
	at, err := time.Parse(time.DateOnly, text)

	return at, err == nil
}

// clockOf reads a time as the clock on the wall showed it: the rows do not say where the wall is.
func clockOf(text string) (time.Time, bool) {
	if at, ok := dateAlone(text); ok {
		return at, true
	}
	if !momentText.MatchString(text) {
		return time.Time{}, false
	}
	text = strings.Replace(text, "T", " ", 1)
	if len(text) == len("2006-01-02 15:04") {
		text += ":00"
	}
	at, err := time.Parse(time.DateTime, text)

	return at, err == nil
}

// Columns are the ones of the rows that were seen. Who reads them on the other side counts on the
// type of each one, so a column that is empty today is still what it was the last time.
func (s *Shape) Columns(titles []string, was map[string]Type) []Column {
	columns := make([]Column, len(titles))
	for i, name := range names(titles) {
		column := Column{Name: name, Label: titles[i], Type: Text}
		if s.seen != nil {
			column.Type = s.seen[i].as(was[name])
		} else if was[name] != "" {
			column.Type = was[name]
		}
		columns[i] = column
	}

	return columns
}

// Types are what Columns wants to know the next time.
func Types(columns []Column) map[string]Type {
	types := map[string]Type{}
	for _, column := range columns {
		types[column.Name] = column.Type
	}

	return types
}

func (k kinds) as(before Type) Type {
	isNumber, isTime := k.integers || k.numbers, k.days || k.moments
	switch {
	case k.texts || isNumber && isTime:
		return Text
	case k.numbers || k.integers && before == Number:
		return Number
	case k.integers:
		return Integer
	case k.moments || k.days && before == Moment:
		return Moment
	case k.days:
		return Date
	case before != "":
		return before
	}

	return Text
}

// exactly is the largest whole number that every program keeps as it is.
const exactly = 1 << 53

// written is a value as text, for a column of texts.
func written(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case int64:
		return strconv.FormatInt(value, 10)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	}

	return ""
}
