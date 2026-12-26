package assistant

import (
	"net/http"

	"go.laravel.com/web"

	"app/aikeys"
	"app/api"
	"app/conversations"
	"app/input"
	"app/models"
)

// conversationHeader tells the studio which conversation a first message began.
const conversationHeader = "X-Conversation-Id"

// Chat takes a message, or what the person decided about the actions that wait for them,
// and streams the answer. What is wrong before it starts is a common error.
func Chat(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("message", "required_without:decisions|string|max:8000"),
		input.F("decisions", "required_without:message|array|min:1"),
		input.F("conversationId", "sometimes|nullable|string|max:36"),
		input.F("context", "sometimes|nullable|array"),
		input.F("context.route", "sometimes|nullable|string|max:200"),
		input.F("context.dashboardUlid", "sometimes|nullable|string|max:26"),
		input.F("context.datasetUlid", "sometimes|nullable|string|max:26"),
		input.F("context.widgetUlid", "sometimes|nullable|string|max:26"),
		input.F("provider", "sometimes|nullable|string", input.In(aikeys.Names(r)...)),
		input.F("model", "sometimes|nullable|string|max:120"),
	)
	if err != nil {
		return web.Fail(err)
	}
	chosen, err := aikeys.Personal(r, r.User[models.User]().ID, data.String("provider"), data.String("model"))
	if err != nil {
		return web.Fail(err)
	}

	turn := &conversations.Turn{Chosen: chosen}
	id := data.String("conversationId")
	message := data.String("message")
	switch {
	case data.Has("decisions"):
		decisions := decisionsOf(data)
		if len(decisions) == 0 {
			return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "No usable approval decisions were sent.",
				map[string]string{"field": "decisions"}))
		}
		if id == "" {
			return web.Fail(api.Fail(http.StatusNotFound, api.AIConversationNotFound,
				"Approval decisions must be sent with the conversationId they belong to."))
		}
		if turn.Conversation, err = conversations.Find(r, id); err != nil {
			return web.Fail(err)
		}
		turn.Decided, err = conversations.Decide(r, turn.Conversation, decisions)
	case id != "":
		if turn.Conversation, err = conversations.Find(r, id); err != nil {
			return web.Fail(err)
		}
		err = conversations.Ask(r, turn.Conversation, message)
	default:
		if turn.Conversation, err = conversations.Start(r, message); err != nil {
			return web.Fail(err)
		}
		err = conversations.Ask(r, turn.Conversation, message)
	}
	if err != nil {
		return web.Fail(err)
	}
	turn.Page, err = conversations.PageOf(r, data.String("context.route"), data.String("context.dashboardUlid"),
		data.String("context.datasetUlid"), data.String("context.widgetUlid"))
	if err != nil {
		return web.Fail(err)
	}

	return stream(r, turn).WithHeader(conversationHeader, turn.Conversation.ID).
		WithHeader("Access-Control-Expose-Headers", conversationHeader).
		WithHeader("Cache-Control", "no-cache, no-transform, private").
		WithHeader("X-Accel-Buffering", "no") // a proxy would keep the text to itself
}

func stream(r *web.Request, turn *conversations.Turn) *web.Response {
	return web.EventStream{WithoutEndEvent: true, Stream: func(send func(web.Event) error) error {
		turn.Emit = func(frame conversations.Frame) error { return send(web.Event{OmitName: true, Data: frame}) }
		if err := turn.Go(r); err != nil {
			problem := conversations.Problem(r, err)
			if problem == "" {
				return nil
			}
			if err := turn.Emit(conversations.Frame{Type: "error", ErrorText: problem}); err != nil {
				return err
			}
		}
		if err := turn.Emit(conversations.Frame{Type: "finish"}); err != nil {
			return err
		}

		return send(web.Event{OmitName: true, Data: "[DONE]"})
	}}.Response()
}

// decisionsOf reads {id: true} and {id: {approved, reason}}. Anything else decides nothing.
func decisionsOf(data input.Data) map[string]conversations.Decision {
	decisions := map[string]conversations.Decision{}
	for id, value := range data.Map("decisions") {
		if approved, ok := value.(bool); ok {
			decisions[id] = conversations.Decision{Approved: approved}
			continue
		}
		said := input.NewData(value)
		answer, _ := said.Get("approved")
		if approved, ok := answer.(bool); ok {
			reason := []rune(said.String("reason"))
			decisions[id] = conversations.Decision{Approved: approved, Reason: string(reason[:min(len(reason), 500)])}
		}
	}

	return decisions
}
