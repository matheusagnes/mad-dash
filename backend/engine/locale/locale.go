// Package locale writes numbers and dates for a reader, as the studio does in the browser
// (frontend/src/shared/blocks/format.ts).
package locale

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/model"
	"app/engine/result"
)

type Locale struct {
	decimal, thousand string
	// alone is for languages that write 1234 without a separator.
	alone bool
	// after puts the symbols after the number, and apart leaves a space when they are before it.
	after   bool
	apart   bool
	symbols map[string]string
	day     string
	month   string
	moment  string
	months  []string
	days    []string // from Monday
	short   []string // the months in few letters
	// The other ways to write a date, as the browser does. %s is the month.
	styles  map[model.DateStyle]string
	quarter string
}

var (
	english = Locale{
		decimal: ".", thousand: ",",
		symbols: map[string]string{
			"USD": "$", "BRL": "R$", "EUR": "€", "GBP": "£", "JPY": "¥", "CNY": "CN¥", "INR": "₹", "MXN": "MX$", "CAD": "CA$", "AUD": "A$",
		},
		day: "Jan 2, 2006", month: "Jan 2006", moment: "Mon, Jan 2, 2006 3:04 PM",
		months: strings.Fields("January February March April May June July August September October November December"),
		days:   strings.Fields("Monday Tuesday Wednesday Thursday Friday Saturday Sunday"),
		short:  strings.Fields("Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec"),
		styles: map[model.DateStyle]string{
			"short": "01/02/2006", "medium": "%s 2, 2006", "long": "%s 2, 2006", "weekday": "%s, 01/02", "day_month": "%s 02",
			"month": "%s 2006", "month_long": "%s 2006", "year": "2006",
		},
		quarter: "Q",
	}
	portuguese = Locale{
		decimal: ",", thousand: ".", apart: true,
		symbols: map[string]string{
			"USD": "US$", "BRL": "R$", "EUR": "€", "GBP": "£", "JPY": "JP¥", "CNY": "CN¥", "INR": "₹", "MXN": "MX$", "CAD": "CA$", "AUD": "AU$",
		},
		day: "02/01/2006", month: "01/2006", moment: "02/01/2006 15:04",
		months: strings.Fields("janeiro fevereiro março abril maio junho julho agosto setembro outubro novembro dezembro"),
		days:   strings.Fields("segunda-feira terça-feira quarta-feira quinta-feira sexta-feira sábado domingo"),
		short:  strings.Fields("jan fev mar abr mai jun jul ago set out nov dez"),
		styles: map[model.DateStyle]string{
			"short": "02/01/2006", "medium": "2 %s 2006", "long": "2 de %s de 2006", "weekday": "%s., 02/01", "day_month": "02 %s",
			"month": "%s 2006", "month_long": "%s de 2006", "year": "2006",
		},
		quarter: "T",
	}
	spanish = Locale{
		decimal: ",", thousand: ".", alone: true, after: true,
		symbols: map[string]string{"USD": "US$", "EUR": "€"},
		day:     "02/01/2006", month: "01/2006", moment: "02/01/2006 15:04",
		months: strings.Fields("enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre"),
		days:   strings.Fields("lunes martes miércoles jueves viernes sábado domingo"),
		short:  strings.Fields("ene feb mar abr may jun jul ago sept oct nov dic"),
		styles: map[model.DateStyle]string{
			"short": "02/01/2006", "medium": "2 %s 2006", "long": "2 de %s de 2006", "weekday": "%s, 02/01", "day_month": "02 %s",
			"month": "%s 2006", "month_long": "%s de 2006", "year": "2006",
		},
		quarter: "T",
	}
	french = Locale{
		decimal: ",", thousand: "\u202f", after: true,
		symbols: map[string]string{
			"USD": "$US", "BRL": "R$", "EUR": "€", "GBP": "£GB", "INR": "₹", "MXN": "$MX", "CAD": "$CA", "AUD": "$AU", "XOF": "F\u202fCFA", "XAF": "FCFA",
		},
		day: "02/01/2006", month: "01/2006", moment: "02/01/2006 15:04",
		months: strings.Fields("janvier février mars avril mai juin juillet août septembre octobre novembre décembre"),
		days:   strings.Fields("lundi mardi mercredi jeudi vendredi samedi dimanche"),
		short:  strings.Fields("janv févr mars avr mai juin juil août sept oct nov déc"),
		styles: map[model.DateStyle]string{
			"short": "02/01/2006", "medium": "2 %s 2006", "long": "2 %s 2006", "weekday": "%s. 02/01", "day_month": "02 %s",
			"month": "%s 2006", "month_long": "%s 2006", "year": "2006",
		},
		quarter: "T",
	}
)

// Of takes pt-BR or pt_BR, en, es or fr. Any other is read as English.
func Of(language string) Locale {
	switch language, _, _ = strings.Cut(strings.ReplaceAll(language, "_", "-"), "-"); language {
	case "pt":
		return portuguese
	case "es":
		return spanish
	case "fr":
		return french
	}

	return english
}

// whole are the currencies without cents.
var whole = []string{"BIF", "CLP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF"}

// Number shortens nothing, even when the format of a chart says so: who reads a message
// has no chart to point at for the rest of the number.
func (l Locale) Number(value float64, f *model.Format) string {
	if f.IsName() {
		return l.Name(strconv.FormatFloat(value, 'f', -1, 64), f)
	}
	format := model.Format{}
	if f != nil {
		format = *f
	}
	if format.Scale != nil {
		value = result.Tidy(value * *format.Scale)
	}

	return format.Prefix + l.number(value, format) + format.Suffix
}

// Decimals is how many a number takes when it is alone and nobody chose. It is not ok for what
// always has the same ones, or none: amounts of a currency, durations and names.
func Decimals(value float64, f *model.Format) (decimals int, ok bool) {
	if f == nil {
		return wanted(value), true
	}
	if f.Scale != nil {
		value = result.Tidy(value * *f.Scale)
	}
	switch isChosen := f.Decimals != nil; {
	case f.Kind == "percent" && !isChosen:
		if math.Mod(math.Round(result.Tidy(value*1000)), 10) != 0 {
			return 1, true
		}

		return 0, true
	case f.Kind == "percent", f.Kind == "number", f.Kind == "currency" && (isChosen || f.Currency == ""):
		if isChosen {
			return *f.Decimals, true
		}

		return wanted(value), true
	}

	return 0, false
}

func wanted(value float64) int {
	if value == math.Trunc(value) {
		return 0
	}

	return 2
}

func (l Locale) number(value float64, format model.Format) string {
	if format.Kind == "duration" {
		return l.duration(value * format.Unit.Seconds())
	}
	if format.Kind == "percent" {
		if format.Decimals != nil {
			return l.sign(l.write(value, 2, *format.Decimals, *format.Decimals))
		}

		return l.sign(l.write(value, 2, 0, 1))
	}
	decimals, symbol := wanted(value), ""
	if format.Kind == "currency" && format.Currency != "" {
		decimals, symbol = 2, format.Currency
		if slices.Contains(whole, symbol) {
			decimals = 0
		}
	}
	if format.Decimals != nil && (format.Kind == "currency" || format.Kind == "number") {
		decimals = *format.Decimals
	}
	number := l.write(value, 0, decimals, decimals)
	if symbol == "" {
		return number
	}

	const space = "\u00a0"
	short, known := l.symbols[symbol]
	if !known {
		short = symbol
	}
	if l.after {
		return number + space + short
	}
	if !known || l.apart {
		short += space
	}
	number, isNegative := strings.CutPrefix(number, "-")
	if isNegative {
		short = "-" + short
	}

	return short + number
}

// Name writes a number that stands for a name: the first month is January, and with a step
// of 10 the range of 20 is "20 – 30". Any other text stays as it is.
func (l Locale) Name(text string, f *model.Format) string {
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || !f.IsName() {
		return text
	}
	names, at := l.months, int(value)-1
	switch f.Kind {
	case model.Hour:
		return fmt.Sprintf("%02d:00", int(value))
	case model.Range:
		return l.Exact(value) + " – " + l.Exact(value+f.Step)
	case model.Weekday:
		names = l.days
	}
	if at < 0 || at >= len(names) {
		return text
	}

	return names[at]
}

// duration has the two largest units: nobody reads the seconds of a day.
func (l Locale) duration(seconds float64) string {
	sign := ""
	if seconds < 0 {
		sign, seconds = "-", -seconds
	}
	units := []struct {
		name  string
		size  float64
		parts float64 // of the next one, that make one of these
	}{{"d", 86400, 24}, {"h", 3600, 60}, {"min", 60, 60}}
	for _, unit := range units {
		small := unit.size / unit.parts
		// Rounded first, so that 59.7 seconds are 1 minute and not 60 seconds.
		count := math.Round(seconds / small)
		if count < unit.parts {
			continue
		}
		written := l.write(math.Floor(count/unit.parts), 0, 0, 0) + " " + unit.name
		if rest := math.Mod(count, unit.parts); rest > 0 {
			next := map[string]string{"d": "h", "h": "min", "min": "s"}[unit.name]
			written += " " + l.write(rest, 0, 0, 0) + " " + next
		}

		return sign + written
	}
	if seconds > 0 && seconds < 1 {
		return sign + l.write(seconds*1000, 0, 0, 0) + " ms"
	}

	return sign + l.write(seconds, 0, 0, 1) + " s"
}

// Percent is Exact for a value already in percent: 25 for 25%.
func (l Locale) Percent(value float64) string { return l.sign(l.Exact(value)) }

func (l Locale) sign(number string) string {
	if l.after {
		number += "\u00a0"
	}

	return number + "%"
}

// Exact is for a number that is compared with another: rounding could make them equal.
func (l Locale) Exact(value float64) string { return l.write(value, 0, 0, 6) }

// write rounds the number as it is seen, so 1.005 is 1.01, although the float64 closest to
// it is a little less. For the same reason the point is moved in the text, and the number
// is not multiplied.
func (l Locale) write(value float64, move, least, most int) string {
	digits := strconv.FormatFloat(math.Abs(value), 'f', -1, 64)
	integer, fraction, _ := strings.Cut(digits, ".")
	if move > 0 {
		fraction += strings.Repeat("0", move)
		integer, fraction = strings.TrimLeft(integer+fraction[:move], "0"), fraction[move:]
		if integer == "" {
			integer = "0"
		}
	}
	if len(fraction) > most {
		up := fraction[most] >= '5'
		fraction = fraction[:most]
		if up {
			all := []byte(integer + fraction)
			i := len(all) - 1
			for ; i >= 0 && all[i] == '9'; i-- {
				all[i] = '0'
			}
			if i >= 0 {
				all[i]++
			} else {
				all = append([]byte("1"), all...)
			}
			integer, fraction = string(all[:len(all)-most]), string(all[len(all)-most:])
		}
	}
	for len(fraction) > least && strings.HasSuffix(fraction, "0") {
		fraction = fraction[:len(fraction)-1]
	}
	fraction += strings.Repeat("0", max(0, least-len(fraction)))

	if len(integer) > 4 || !l.alone {
		for i := len(integer) - 3; i > 0; i -= 3 {
			integer = integer[:i] + l.thousand + integer[i:]
		}
	}
	if fraction != "" {
		integer += l.decimal + fraction
	}
	if math.Signbit(value) && value != 0 {
		integer = "-" + integer
	}

	return integer
}

// Moment is a time on the clocks of its own zone, with the name of the zone.
func (l Locale) Moment(at time.Time) string {
	zone := at.Format("MST")
	if strings.ContainsAny(zone, "+-") {
		zone = "UTC" + zone // most zones have a number for a name
	}

	return at.Format(l.moment) + " " + zone
}

var date = regexp.MustCompile(`^(\d{4}-\d{2}(?:-\d{2})?)(?:[T ](\d{2}:\d{2}:\d{2}.*))?$`)

// Date writes a date that comes as text from a database, and leaves any other text as it
// is. A midnight is not said.
func (l Locale) Date(text string) string {
	parts := date.FindStringSubmatch(text)
	if parts == nil {
		return text
	}
	layout, short := time.DateOnly, l.day
	if len(parts[1]) == len("2006-01") {
		layout, short = "2006-01", l.month
	}
	day, err := time.Parse(layout, parts[1])
	if err != nil {
		return text
	}
	if parts[2] == "" || parts[2] == "00:00:00" {
		return day.Format(short)
	}

	return day.Format(short) + " " + parts[2]
}

// Styled writes a date of a table in the way that its column asks for, as the screen does.
// Any other text stays as it is.
func (l Locale) Styled(text string, style model.DateStyle) string {
	parts := date.FindStringSubmatch(text)
	if parts == nil {
		return text
	}
	day, err := time.Parse(time.DateOnly, (parts[1] + "-01")[:len(time.DateOnly)])
	if err != nil {
		return text
	}
	if style == "quarter" {
		return fmt.Sprintf("%s%d %d", l.quarter, (day.Month()+2)/3, day.Year())
	}
	layout, known := l.styles[style]
	if !known {
		style, layout = "short", l.styles["short"]
	}
	name := l.months[day.Month()-1]
	switch style {
	case "medium", "day_month", "month":
		name = l.short[day.Month()-1]
	case "weekday":
		name = string([]rune(l.days[(day.Weekday()+6)%7])[:3])
	}
	// The name goes in last: it may have the letters of a layout.
	written := strings.Replace(day.Format(layout), "%s", name, 1)
	clock := parts[2]
	if len(clock) < len("15:04") || clock[:5] == "00:00" || style != "short" && style != "medium" && style != "long" {
		return written
	}

	return written + " " + clock[:5]
}
