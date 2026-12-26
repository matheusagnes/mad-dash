package dashboard

import (
	"net/http"

	"app/engine/failure"
)

// UsesDraft tells if a member of the organization gets the draft of a dashboard, or what
// was published. The board and the widgets of one answer have to come from the same.
func UsesDraft(editor, asked, published bool) (bool, error) {
	if !published && !editor {
		return false, &failure.Error{
			Status:  http.StatusConflict,
			Code:    failure.NotPublished,
			Message: "This dashboard has no published version.",
		}
	}

	return editor && (asked || !published), nil
}
