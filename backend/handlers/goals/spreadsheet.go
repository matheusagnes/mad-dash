package goals

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"go.laravel.com/web"

	"app/api"
	"app/engine/intake"
	"app/engine/period"
	"app/engine/target"
	"app/input"
	"app/models"
	"app/services"
)

// skipped is a row of the spreadsheet that has no goal in it.
type skipped struct {
	Text   string `json:"text"` // its first two cells
	Reason string `json:"reason"`
}

// Why a row is left out. The studio has the words.
const (
	noPeriod = "period"
	noNumber = "number"
	repeated = "repeated"
)

type sheet struct {
	Values  []Value   `json:"values"`
	Skipped []skipped `json:"skipped"`
}

// Read finds the goals of a spreadsheet, with the period in the first column, the number in the
// second one, and in the third one whose it is, for a goal with parts. It keeps nothing: somebody looks at them and saves them as if they had been
// typed.
func Read(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	settings := services.From(r).Settings
	data, err = data.Validate(r,
		input.F("file", fmt.Sprintf("required|file|max:%d", settings.UploadKB)),
		input.F("unit", "required|string", input.In(target.Units...)),
		input.F("locale", "sometimes|nullable|string", input.In(models.Locales...)),
		input.F("parts", "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	sent := data.File("file")
	var format intake.Format
	switch strings.ToLower(filepath.Ext(sent.Name)) {
	case ".csv", ".txt":
		format = intake.CSV
	case ".xlsx":
		format = intake.XLSX
	default:
		return web.Fail(invalid("file", "mimes"))
	}
	file, err := sent.Open()
	if err != nil {
		return web.Fail(err)
	}
	defer file.Close()
	limits := settings.Upload
	most := maxValues
	if data.Bool("parts") {
		most = maxParts
	}
	limits.Rows = min(limits.Rows, most)
	book, err := intake.Open(r, file, sent.Size, format, limits)
	if err != nil {
		return web.Fail(err)
	}
	found, err := readSheet(r, book, data.String("unit"), format, data.String("locale"), data.Bool("parts"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(found)
}

func readSheet(r *web.Request, book *intake.Book, unit string, format intake.Format, locale string, hasParts bool) (*sheet, error) {
	review, err := book.Review(r, "", nil)
	if err != nil {
		return nil, err
	}
	if len(review.Headers) < 2 {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The first column has the period, and the second one the number.",
			map[string][]string{"file": {"columns"}})
	}
	// As they were written: the type of a column does not say what a comma is.
	for i := range review.Types {
		review.Types[i] = intake.Text
	}
	mark, monthFirst := ".", locale == "en"
	if format == intake.CSV && locale != "en" {
		mark = ","
	}

	found := &sheet{Values: []Value{}, Skipped: []skipped{}}
	seen := map[[2]string]bool{}
	for cells, err := range review.Cells(r) {
		if err != nil {
			return nil, err
		}
		when, _ := cells[0].(string)
		amount, _ := cells[1].(string)
		if strings.TrimSpace(when) == "" && strings.TrimSpace(amount) == "" {
			continue
		}
		skip := func(reason string) {
			text := []rune(strings.TrimSpace(when + " · " + amount))
			found.Skipped = append(found.Skipped, skipped{string(text[:min(len(text), 80)]), reason})
		}
		day, ok := target.Day(when, monthFirst)
		if !ok {
			skip(noPeriod)
			continue
		}
		number, ok := target.Number(amount, mark)
		if !ok || number < 0 {
			skip(noNumber)
			continue
		}
		value := Value{Unit: unit, StartsOn: period.Week(0).Start(day, unit).Format(time.DateOnly), Value: number}
		if hasParts && len(cells) > 2 {
			part, _ := cells[2].(string)
			value.Part = strings.TrimSpace(part)
		}
		if seen[[2]string{value.Part, value.StartsOn}] {
			skip(repeated)
			continue
		}
		seen[[2]string{value.Part, value.StartsOn}] = true
		found.Values = append(found.Values, value)
	}

	return found, nil
}
