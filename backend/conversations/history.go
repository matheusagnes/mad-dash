package conversations

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"

	"go.laravel.com/db"

	"app/content"
	"app/engine/llm"
	"app/models"
	"app/permissions"
)

// What the model reads again of a conversation. The turn that is going on always fits: it
// has limits of its own.
const maxMessages, maxHistory = 200, 400 << 10

// unfinished is for a call that began and nobody knows how it ended.
const unfinished = `{"error":{"code":"interrupted","message":"It was interrupted, and may have been done. Check before trying again."}}`

func history(ctx context.Context, conversation *models.Conversation, page *Page) ([]llm.Message, error) {
	rows, err := Last(ctx, conversation, maxMessages)
	if err != nil {
		return nil, err
	}
	// Turns are left out whole: the answer of a tool means nothing without its call.
	from, size := len(rows), 0
	for i := len(rows) - 1; i >= 0; i-- {
		size += len(rows[i].Content) + len(rows[i].ToolCalls) + len(rows[i].ToolResults)
		if size > maxHistory && from < len(rows) {
			break
		}
		if rows[i].Role == string(llm.User) {
			from = i
		}
	}

	var told []llm.Message
	asked := -1
	for i := range rows[from:] {
		row := &rows[from+i]
		if row.Role == string(llm.User) {
			asked = len(told)
			told = append(told, llm.Message{Role: llm.User, Text: row.Content})
			continue
		}
		calls, err := Calls(row)
		if err != nil {
			return nil, err
		}
		results, err := Results(row)
		if err != nil {
			return nil, err
		}
		told = append(told, llm.Message{Role: llm.Assistant, Text: row.Content, Calls: calls})
		gave := map[string]string{}
		for _, result := range results {
			gave[result.ID] = string(result.Value)
		}
		for _, call := range calls {
			text, ok := gave[call.ID]
			if !ok {
				text = unfinished
			}
			told = append(told, llm.Message{Role: llm.Tool, Text: text, CallID: call.ID})
		}
	}
	if asked >= 0 {
		known, err := meanings(ctx, told[asked].Text)
		if err != nil {
			return nil, err
		}
		said, err := channels(ctx, told[asked].Text)
		if err != nil {
			return nil, err
		}
		told[asked].Text += known + said
		if page != nil {
			told[asked].Text += page.text()
		}
	}

	return told, nil
}

// Page is what the person has open. The names come from the database, where anybody who
// edits can write anything, so they go with the message and not with the instructions.
type Page struct {
	Route     string `json:"route,omitzero"`
	Dashboard *Named `json:"dashboard,omitzero"`
	Dataset   *Named `json:"dataset,omitzero"`
	Widget    *Named `json:"widget,omitzero"`
}

type Named struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

// PageOf leaves out what the person may not see.
func PageOf(ctx context.Context, route, dashboard, dataset, widget string) (*Page, error) {
	if route+dashboard+dataset+widget == "" {
		return nil, nil
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}
	page := &Page{Route: route}
	if page.Dashboard, err = named(ctx, may, dashboard, func(m *models.Dashboard) string { return m.Name }); err != nil {
		return nil, err
	}
	if page.Dataset, err = named(ctx, may, dataset, func(m *models.Dataset) string { return m.Name }); err != nil {
		return nil, err
	}
	page.Widget, err = named(ctx, may, widget, func(m *models.Widget) string { return m.Name })

	return page, err
}

func named[M any](ctx context.Context, may *permissions.Permissions, ulid string, name func(*M) string) (*Named, error) {
	if ulid == "" {
		return nil, nil
	}
	found, err := content.Find[M](ctx, may, ulid)
	if err != nil {
		if db.IsNotFound(err) {
			err = nil
		}

		return nil, err
	}

	return &Named{ulid, name(found)}, nil
}

func (p *Page) text() string {
	written, err := json.Marshal(p, jsontext.EscapeForHTML(true))
	if err != nil {
		return ""
	}

	return "\n\n<page>" + string(written) + "</page>"
}
