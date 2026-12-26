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
	card, err := boards.Try(r, data.String("kind"), spec, dataset, source)
	if err != nil {
		return web.Fail(err)
	}
	request := boards.Request{Origin: "preview", Access: dashboard.Access{Studio: true}}
	if request.Sent.Params, err = values(data, "params"); err != nil {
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

// Render draws a widget by itself, or as it is on a dashboard with the values of its
// filters.
func Render(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	request := boards.Request{
		Origin: "render", Access: dashboard.Access{Studio: true},
		Fresh: truthy(data.String("refresh")) && tenant.Role(r).Includes(models.Editor),
	}
	card, err := placed(r, may, &request, r.PathValue("ulid"), data.String("dash"), data.String("mode") == "draft")
	if err != nil {
		return web.Fail(err)
	}

	type shown struct {
		boards.PublishedWidget
		Permissions models.Abilities `json:"permissions"`
	}

	return Answer(r, data, card, &request, usage.Studio,
		shown{named(card), models.Abilities{Edit: may.EditContent(place(card.Widget))}},
		func(ulid string) (bool, error) {
			return content.Query[models.Dashboard](r, may).WhereEq("ulid", ulid).WhereNotNull("published_version_id").Exists(r)
		})
}

func named(card *boards.Card) boards.PublishedWidget {
	return boards.PublishedWidget{ULID: card.Widget.ULID, Name: card.Name, Kind: string(card.Kind)}
}

// AnswerOutside is Answer to somebody without an account, whom a click takes nowhere.
func AnswerOutside(r *web.Request, data input.Data, card *boards.Card, request *boards.Request, reader usage.Reader) *web.Response {
	return Answer(r, data, card, request, reader, named(card), func(string) (bool, error) { return false, nil })
}

// Answer draws a card with the values that came in the request. The function open tells
// whether the person may open another dashboard.
func Answer(r *web.Request, data input.Data, card *boards.Card, request *boards.Request, reader usage.Reader,
	shown any, open func(ulid string) (bool, error),
) *web.Response {
	began := date.Now(r)
	var err error
	if request.Sent.Params, err = values(data, "params"); err != nil {
		return web.Fail(err)
	}
	if request.Sent.Filters, err = values(data, "filters"); err != nil {
		return web.Fail(err)
	}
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
