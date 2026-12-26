package assistant

import (
	"encoding/json/jsontext"

	"go.laravel.com/web"

	"app/api"
	"app/conversations"
	"app/engine/llm"
	"app/models"
)

type summary struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Channel   string  `json:"channel,omitzero"`
	UpdatedAt *string `json:"updatedAt"`
}

func summaryOf(c *models.Conversation) summary {
	return summary{c.ID, c.Title, c.Channel, api.Time(&c.UpdatedAt)}
}

func IndexConversations(r *web.Request) *web.Response {
	found, err := conversations.Mine(r).OrderByDesc("updated_at").OrderByDesc("id").Limit(50).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	all := make([]summary, len(found))
	for i := range found {
		all[i] = summaryOf(&found[i])
	}

	return api.OK(all)
}

func ShowConversation(r *web.Request) *web.Response {
	conversation, err := conversations.Find(r, r.PathValue("conversation"))
	if err != nil {
		return web.Fail(err)
	}
	rows, err := conversations.Last(r, conversation, 200)
	if err != nil {
		return web.Fail(err)
	}
	type output struct {
		ID     string         `json:"id"`
		Output jsontext.Value `json:"output"`
	}
	type message struct {
		ID        string         `json:"id"`
		Role      string         `json:"role"`
		Content   string         `json:"content"`
		Calls     []llm.Call     `json:"toolCalls"`
		Results   []output       `json:"toolResults"`
		Rating    *models.Rating `json:"rating"`
		CreatedAt *string        `json:"createdAt"`
	}
	messages := make([]message, len(rows))
	for i := range rows {
		row := &rows[i]
		calls, err := conversations.Calls(row)
		if err != nil {
			return web.Fail(err)
		}
		results, err := conversations.Results(row)
		if err != nil {
			return web.Fail(err)
		}
		for j := range calls {
			calls[j].Signature = "" // it is between the provider and this server
		}
		messages[i] = message{row.ID, row.Role, row.Content, append([]llm.Call{}, calls...), []output{}, row.Rating, api.Time(&row.CreatedAt)}
		for _, result := range results {
			messages[i].Results = append(messages[i].Results, output{result.ID, result.Value})
		}
	}

	waiting, err := conversations.Waits(r, rows)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		summary
		Messages []message               `json:"messages"`
		Waiting  []conversations.Waiting `json:"pendingApprovals,omitzero"`
	}{summaryOf(conversation), messages, waiting})
}
