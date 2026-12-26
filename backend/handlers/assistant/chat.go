package assistant

import (
	"errors"
	"net/http"

	"go.laravel.com/web"

	"app/aikeys"
	"app/api"
	"app/conversations"
	"app/engine/failure"
	"app/engine/llm"
	"app/input"
	"app/tenant"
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
		input.F("channel", "sometimes|nullable|string", input.In(conversations.Channels...)),
		input.F("provider", "sometimes|nullable|string", input.In(aikeys.Names(r)...)),
		input.F("model", "sometimes|nullable|string|max:120"),
		input.F("told", "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	chosen, err := aikeys.ForMember(r, data.String("provider"), data.String("model"))
	if err != nil {
		return web.Fail(err)
	}

	id := data.String("conversationId")
	turn := &conversations.Turn{
		Chosen: chosen, Reserved: aikeys.Continue(r, chosen.Surface()),
		// A page that was open may still say that nobody reads it.
		Told: data.Bool("told") && tenant.Organization(r).Assistant().ReadableSince != nil,
	}
	var decisions map[string]conversations.Decision
	if data.Has("decisions") {
		decisions = decisionsOf(data)
		if len(decisions) == 0 {
			return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "No usable approval decisions were sent.",
				map[string]string{"field": "decisions"}))
		}
		if id == "" {
			return web.Fail(api.Fail(http.StatusNotFound, api.AIConversationNotFound,
				"Approval decisions must be sent with the conversationId they belong to."))
		}
	}
	if id != "" {
		if turn.Conversation, err = conversations.Find(r, id); err != nil {
			return web.Fail(err)
		}
	}
	if decisions == nil {
		// What a person decides goes on with a question that was counted.
		if turn.Reserved, err = aikeys.Reserve(r, chosen.Surface()); err != nil {
			return web.Fail(limited(err))
		}
	}
	if err := prepare(r, turn, data, decisions); err != nil {
		return web.Fail(errors.Join(err, turn.Reserved.Settle(r, llm.Usage{}, false)))
	}

	return stream(r, turn).WithHeader(conversationHeader, turn.Conversation.ID).
		WithHeader("Access-Control-Expose-Headers", conversationHeader).
		WithHeader("Cache-Control", "no-cache, no-transform, private").
		WithHeader("X-Accel-Buffering", "no") // a proxy would keep the text to itself
}

// limited tells who asks which of the limits ended.
func limited(err error) error {
	over, ok := errors.AsType[*aikeys.Exhausted](err)
	if !ok {
		return err
	}

	return api.Fail(http.StatusTooManyRequests, api.AILimitReached, "The questions of this month are used up.",
		failure.Details("limit", over.Quota.Limit, "period", over.Period, "whose", over.Whose))
}

// prepare stores what the person said.
func prepare(r *web.Request, turn *conversations.Turn, data input.Data, decisions map[string]conversations.Decision) (err error) {
	message := data.String("message")
	switch {
	case decisions != nil:
		turn.Decided, err = conversations.Decide(r, turn.Conversation, decisions)
	case turn.Conversation == nil:
		turn.Opening = message
		if turn.Conversation, err = conversations.Start(r, message, data.String("channel"), turn.Told); err == nil {
			err = conversations.Ask(r, turn.Conversation, message, turn.Told)
		}
	default:
		err = conversations.Ask(r, turn.Conversation, message, turn.Told)
	}
	if err != nil {
		return err
	}
	turn.Page, err = conversations.PageOf(r, data.String("context.route"), data.String("context.dashboardUlid"),
		data.String("context.datasetUlid"), data.String("context.widgetUlid"))

	return err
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
		if err := turn.Emit(conversations.Frame{Type: "finish", MessageID: turn.Answer()}); err != nil {
			return err
		}
		turn.Name(r)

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
