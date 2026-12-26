package assistant

import (
	"go.laravel.com/web"

	"app/api"
	"app/conversations"
	"app/input"
)

// Ask gives the whole answer at once, to a program. Its model only reads.
func Ask(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("question", "required|string|max:8000"),
		input.F("conversationId", "sometimes|nullable|string|max:36"),
	)
	if err != nil {
		return web.Fail(err)
	}
	reply, err := conversations.Answer(r, data.String("question"), data.String("conversationId"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		Answer         string               `json:"answer"`
		ConversationID string               `json:"conversationId"`
		Steps          []conversations.Step `json:"steps"`
	}{reply.Text, reply.Conversation.ID, reply.Steps})
}
