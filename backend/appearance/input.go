package appearance

import (
	"net/http"

	"app/api"
	"app/engine/look"
)

func Unreadable(problems []look.Problem) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ThemeUnreadable, "People could not read what is written with these colors.",
		map[string]any{"problems": problems})
}
