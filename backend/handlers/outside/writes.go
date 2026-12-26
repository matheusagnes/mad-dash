package outside

import (
	"go.laravel.com/web"

	members "app/handlers/writes"
	"app/outside"
	"app/writes"
)

func writing(answer func(*web.Request, *writes.Access) *web.Response) web.Handler {
	return func(r *web.Request) *web.Response {
		access, err := outside.Of(r).Writing(r, r.PathValue("ulid"))
		if err != nil {
			return web.Fail(err)
		}

		return answer(r, access)
	}
}

// What the visitor of an embed writes, when its token says so.
var (
	ShowWriting = writing(members.Answer)
	Records     = writing(members.AnswerRecords)
	Change      = writing(members.AnswerChange)
	Call        = writing(members.AnswerCall)
	Undo        = writing(members.AnswerUndo)
	PastChanges = writing(members.AnswerPast)
)
