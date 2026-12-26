package widgets

import (
	"context"
	"net/http"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/content"
	"app/engine/block"
	"app/engine/dashboard"
	"app/engine/ordered"
	"app/engine/widget"
	"app/input"
	"app/models"
	"app/permissions"
	"app/services"
	"app/tenant"
	"app/timelines"
	"app/usage"
)

// Preview draws a widget that was not saved, over a model or over a table.
func Preview(r *web.Request) *web.Response {
	data, may, err := read(r,
		input.F("dataSourceUlid", "required_without:datasetUlid|string|max:26"),
		input.F("datasetUlid", "sometimes|nullable|string|max:26"),
		input.F("table", "sometimes|nullable|string|max:128"),
		input.F("kind", "required|string", kinds),
		input.F("spec", "required|array"),
		input.F("params", "sometimes|array"),
		input.F("reading", "sometimes|nullable"),
	)
	if err != nil {
		return web.Fail(err)
	}
	dataset, source, err := reads(r, may, data)
	if err != nil {
		return web.Fail(err)
	}
	if table := data.String("table"); dataset == nil && table != "" {
		if dataset, err = boards.OfTable(r, source, table); err != nil {
			return web.Fail(err)
		}
	}
	spec, _ := data.Get("spec")
	card, err := boards.Try(data.String("kind"), spec, dataset, source)
	if err != nil {
		return web.Fail(err)
	}
	request := boards.Request{Origin: "preview", Access: dashboard.Access{Studio: true}}
	if err := sent(data, &request); err != nil {
		return web.Fail(err)
	}
	began := date.Now(r)
	drawing, err := card.Draw(r, &request)
	if err != nil {
		return web.Fail(err)
	}
	services.From(r).Metrics.Rendered("preview", drawing.Meta.Cache == "hit", date.Now(r).Sub(began))

	return api.WithMeta(struct {
		Block   block.Block `json:"block"`
		Columns any         `json:"columns"`
	}{drawing.Block, drawing.Columns}, drawing.Meta)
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
	card, err := placed(r, may, request, r.PathValue("ulid"), data.String("dash"), data.String("mode") == "draft")
	if err != nil {
		return nil, nil, nil, err
	}

	return card, request, may, sent(data, request)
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

	return answer(r, card, request, usage.Studio,
		shown{named(card), models.Abilities{Edit: may.EditContent(place(card.Widget))}},
		func(ulid string) (bool, error) {
			return content.Query[models.Dashboard](r, may).WhereEq("ulid", ulid).WhereNotNull("published_version_id").Exists(r)
		})
}

func named(card *boards.Card) boards.PublishedWidget {
	return boards.PublishedWidget{ULID: card.Widget.ULID, Name: card.Name, Kind: string(card.Kind)}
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

// sent reads the values of the request, and how it reads a table.
func sent(data input.Data, request *boards.Request) (err error) {
	if request.Sent.Params, err = values(data, "params"); err != nil {
		return err
	}
	if request.Sent.Filters, err = values(data, "filters"); err != nil {
		return err
	}
	if _, isRead := data.Get("reading"); !isRead {
		return nil
	}
	written, err := values(data, "reading")
	if err != nil {
		return err
	}
	request.Table, err = boards.ParseReading(written)

	return err
}

// AnswerOutside draws a card for somebody without an account, whom a click takes nowhere.
func AnswerOutside(r *web.Request, card *boards.Card, request *boards.Request, reader usage.Reader) *web.Response {
	return answer(r, card, request, reader, named(card), func(string) (bool, error) { return false, nil })
}

// Sent reads what somebody without an account sent.
func Sent(r *web.Request, request *boards.Request) error {
	data, err := input.Read(r)
	if err != nil {
		return err
	}

	return sent(data, request)
}

// answer draws a card. The function open tells whether the person may open another
// dashboard.
func answer(r *web.Request, card *boards.Card, request *boards.Request, reader usage.Reader,
	shown any, open func(ulid string) (bool, error),
) *web.Response {
	began := date.Now(r)
	drawing, err := card.Draw(r, request)
	if err != nil {
		return web.Fail(err)
	}

	click, warnings, err := dashboard.OnClick(card.Spec.Display.Drill, drawing.Emit, request.Board.Filters, open)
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
		Columns any         `json:"columns"`
	}{shown, drawing.Block, drawing.Columns}, struct {
		boards.Meta
		Drill       *dashboard.Click   `json:"drill,omitzero"`
		ReaderNotes widget.ReaderNotes `json:"readerNotes"`
	}{drawing.Meta, click, notes})
}

// placed finds the widget where the member sees it. On a dashboard they may see, a widget
// they may not is refused and not missing: its place on the page is there for all to see.
func placed(ctx context.Context, may *permissions.Permissions, request *boards.Request, ulid, board string, draft bool) (*boards.Card, error) {
	if board == "" {
		w, err := content.Find[models.Widget](ctx, may, ulid)
		if err != nil {
			return nil, err
		}

		return boards.Live(ctx, w)
	}

	shown, err := content.Find[models.Dashboard](ctx, may, board)
	if err != nil {
		return nil, err
	}
	document, err := boards.Open(ctx, shown, draft)
	if err != nil {
		return nil, err
	}
	request.Dashboard, request.Board = shown, document.Board
	card, err := document.Card(ctx, ulid)
	if card != nil {
		if !card.Seen(may) {
			return nil, api.Fail(http.StatusForbidden, api.AuthForbidden, "You do not have access to this content.")
		}
	}

	return card, err
}

// values reads an object from a field, which may also be written as JSON in one text.
func values(data input.Data, field string) (map[string]any, error) {
	sent, _ := data.Get(field)
	if text, isText := sent.(string); isText || sent == nil {
		return dashboard.ParseValues(text)
	}
	found := map[string]any{}
	for name, value := range ordered.Entries(sent) {
		found[name] = value
	}

	return found, nil
}

func truthy(text string) bool {
	switch strings.ToLower(text) {
	case "1", "true", "on", "yes":
		return true
	}

	return false
}
