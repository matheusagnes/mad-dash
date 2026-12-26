package widgets

import (
	"encoding/base64"
	"net/http"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/boards"
	"app/content"
	"app/engine/block"
	"app/engine/dashboard"
	"app/engine/locale"
	"app/engine/widget"
	"app/exports"
	files "app/handlers/exports"
	"app/input"
	"app/models"
	"app/permissions"
	"app/prints"
	"app/services"
	"app/tenant"
	"app/timelines"
	"app/usage"
)

// tried reads a widget that was not saved, over a model or over a table. Whoever only reads has
// the models: the rest takes SQL, or knowing the tables.
func tried(r *web.Request) (*boards.Card, *boards.Request, input.Data, error) {
	data, may, err := read(r,
		input.F("dataSourceUlid", "required_without:datasetUlid|string|max:26"),
		input.F("datasetUlid", "sometimes|nullable|string|max:26"),
		input.F("table", "sometimes|nullable|string|max:128"),
		input.F("kind", "required|string", kinds),
		input.F("spec", "required|array"),
		input.F("params", "sometimes|array"),
		input.F("reading", "sometimes|nullable"),
		input.F("name", "sometimes|nullable|string|max:255"),
		input.F("locale", "sometimes|nullable|string", input.In(files.Locales...)),
		input.F("points", "sometimes|nullable"),
	)
	if err != nil {
		return nil, nil, data, err
	}
	spec, _ := data.Get("spec")
	reads := data.String("datasetUlid") != "" || data.String("table") == "" && widget.AsksQuestion(spec)
	if !tenant.Role(r).Includes(models.Editor) && (!reads || data.String("kind") == string(widget.SQL)) {
		return nil, nil, data, api.Fail(http.StatusForbidden, api.AuthForbidden, "Insufficient role.", map[string]models.Role{"requiredRole": models.Editor})
	}
	dataset, source, err := readBy(r, may, data)
	if err != nil {
		return nil, nil, data, err
	}
	if err := may.MustAsk(source.ID, data.String("kind") == string(widget.SQL)); err != nil {
		return nil, nil, data, err
	}
	if table := data.String("table"); dataset == nil && table != "" {
		if dataset, err = boards.OfTable(r, source, table); err != nil {
			return nil, nil, data, err
		}
	}
	card, err := boards.Try(r, data.String("kind"), spec, dataset, source)
	if err != nil {
		return nil, nil, data, err
	}
	request := &boards.Request{Origin: "preview", Access: dashboard.Access{Studio: true}}

	return card, request, data, request.Read(data)
}

// PreviewReport draws the first page of a report that was not saved, after its cover.
func PreviewReport(r *web.Request) *web.Response {
	card, request, data, err := tried(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := card.MustBeTable(); err != nil {
		return web.Fail(err)
	}
	request.Table = boards.FirstPage()
	images, err := exports.FirstPage(r, card, request, data.String("name"), *files.Reader(r, data))
	if err != nil {
		return web.Fail(err)
	}
	pages := make([]string, len(images))
	for i, image := range images {
		pages[i] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(image)
	}

	return api.OK(struct {
		Pages []string `json:"pages"`
	}{pages})
}

// Preview draws a widget that was not saved.
func Preview(r *web.Request) *web.Response {
	card, request, _, err := tried(r)
	if err != nil {
		return web.Fail(err)
	}
	began := date.Now(r)
	drawing, err := card.Draw(r, request)
	if err != nil {
		return web.Fail(err)
	}
	services.From(r).Metrics.Rendered("preview", drawing.Meta.Cache == "hit", date.Now(r).Sub(began))

	return api.WithMeta(struct {
		Block   block.Block `json:"block"`
		Columns any         `json:"columns"`
	}{drawing.Block, drawing.Columns}, drawing.Meta)
}

// Written gives the SQL of a question that was not saved. It asks for the same as writing it
// by hand: an editor, who sees the data source and every row of it.
func Written(r *web.Request) *web.Response {
	card, _, _, err := tried(r)
	if err != nil {
		return web.Fail(err)
	}
	if card.Kind == widget.SQL {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This is SQL already.", map[string]string{"field": "kind"}))
	}
	if err := permissions.MayAsk(r, card.Source.ID, true); err != nil {
		return web.Fail(err)
	}
	written, err := card.Write(r)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(written)
}

// Asked finds the widget of a request where the member sees it: by itself, or as it is on a
// dashboard with the values of its filters.
func Asked(r *web.Request, origin string) (*boards.Card, *boards.Request, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, nil, err
	}
	data, err := input.Read(r)
	if err != nil {
		return nil, nil, nil, err
	}
	request := &boards.Request{
		Origin: origin, Access: dashboard.Access{Studio: true},
		Fresh: truthy(data.String("refresh")) && tenant.Role(r).Includes(models.Editor),
	}
	card, err := boards.Find(r, may, request, r.PathValue("ulid"), data.String("dash"), data.String("mode") == "draft")
	if err != nil {
		return nil, nil, nil, err
	}

	return card, request, may, request.Read(data)
}

// Render draws a widget.
func Render(r *web.Request) *web.Response {
	card, request, may, err := Asked(r, "render")
	if err != nil {
		return web.Fail(err)
	}

	type shown struct {
		boards.PublishedWidget
		Permissions models.Abilities `json:"permissions"`
	}

	if request.Dashboard == nil { // the one of a dashboard is a part of it
		audit.Viewed(r, audit.Subject{Kind: audit.Widget, Ref: card.Widget.ULID, Name: card.Name}, "", nil)
	}

	return answer(r, card, request, usage.Studio,
		shown{named(card), models.Abilities{Edit: may.EditContent(place(card.Widget))}},
		func(ulid string) (bool, error) {
			return content.Query[models.Dashboard](r, may).WhereEq("ulid", ulid).WhereNotNull("published_version_id").Exists(r)
		})
}

func named(card *boards.Card) boards.PublishedWidget {
	return boards.PublishedWidget{ULID: card.Widget.ULID, Name: card.Name, Kind: string(card.Kind)}
}

// Figures are the numbers that a text could tell of a widget, for who writes one to choose.
func Figures(r *web.Request) *web.Response {
	card, request, _, err := Asked(r, "render")
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("locale", "sometimes|nullable|string", input.In(files.Locales...))); err != nil {
		return web.Fail(err)
	}
	request.Table = prints.Reading()
	drawing, err := card.Draw(r, request)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(boards.FiguresOf(drawing, locale.Of(*files.Reader(r, data))))
}

// Summary sums up one column of a table, over all its rows.
func Summary(r *web.Request) *web.Response {
	card, request, _, err := Asked(r, "render")
	if err != nil {
		return web.Fail(err)
	}

	return Summarize(r, card, request)
}

// Summarize sums up the column that the request names.
func Summarize(r *web.Request, card *boards.Card, request *boards.Request) *web.Response {
	summary, err := card.Summarize(r, request, r.URL.Query().Get("column"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(summary)
}

// Question gives what a card asks, as the person is reading it, for them to go on in the
// explorer.
func Question(r *web.Request) *web.Response {
	card, request, _, err := Asked(r, "render")
	if err != nil {
		return web.Fail(err)
	}
	explored, err := card.Explore(r, request)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(explored)
}

// AnswerOutside draws a card for somebody without an account, whom a click takes nowhere.
func AnswerOutside(r *web.Request, card *boards.Card, request *boards.Request, reader usage.Reader) *web.Response {
	return answer(r, card, request, reader, named(card), nil)
}

// Sent reads what somebody without an account sent.
func Sent(r *web.Request, request *boards.Request) error {
	data, err := input.Read(r)
	if err != nil {
		return err
	}

	return request.Read(data)
}

// answer draws a card. The function open tells whether the person may open another
// dashboard, and it is nil for a visitor. Whoever is not of the organization does not get the
// columns of the answer: the card may leave some of them out.
func answer(r *web.Request, card *boards.Card, request *boards.Request, reader usage.Reader,
	shown any, open func(ulid string) (bool, error),
) *web.Response {
	began := date.Now(r)
	drawing, err := card.Draw(r, request)
	if err != nil {
		return web.Fail(err)
	}
	if !request.Access.Studio {
		drawing.Columns = nil
	}
	if open == nil {
		open = func(string) (bool, error) { return false, nil }
	}

	click, warnings, err := dashboard.OnClick(drawing.Drill, drawing.Emit, request.Board.Filters, open)
	if err != nil {
		return web.Fail(err)
	}
	drawing.Meta.Warnings = append(drawing.Meta.Warnings, warnings...)
	// What happened is not kept with the answer: it shows as soon as somebody writes it.
	if drawing.Block, err = timelines.Annotate(r, drawing.Block, request.Dashboard, card.DatasetID()); err != nil {
		return web.Fail(err)
	}
	notes := widget.ReaderNotes{}
	if written := card.Spec.Display.Style.ReaderNotes; written != nil {
		notes = *written
	}
	usage.Rendered(r, card.Widget, request.Dashboard, reader, drawing.Meta.Cache == "hit", date.Now(r).Sub(began))

	return api.WithMeta(struct {
		Widget  any         `json:"widget"`
		Block   block.Block `json:"block"`
		Columns any         `json:"columns,omitzero"`
	}{shown, drawing.Block, drawing.Columns}, struct {
		boards.Meta
		Drill       *dashboard.Click   `json:"drill,omitzero"`
		ReaderNotes widget.ReaderNotes `json:"readerNotes"`
	}{drawing.Meta, click, notes})
}

func truthy(text string) bool {
	switch strings.ToLower(text) {
	case "1", "true", "on", "yes":
		return true
	}

	return false
}
