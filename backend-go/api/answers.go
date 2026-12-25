package api

import (
	"net/http"
	"time"

	"go.laravel.com/pagination"
	"go.laravel.com/web"
)

type data struct {
	Data any `json:"data"`
}

type dataAndMeta struct {
	Data any `json:"data"`
	Meta any `json:"meta"`
}

func OK(value any) *web.Response { return web.JSON(data{value}) }

// WithMeta also says something about the answer itself, such as its age.
func WithMeta(value, meta any) *web.Response { return web.JSON(dataAndMeta{value, meta}) }

// Page is a part of a list that the client asks for page by page.
func Page[T, U any](page *pagination.Paginator[T], items []U) *web.Response {
	return WithMeta(items, struct {
		Page    int `json:"page"`
		PerPage int `json:"perPage"`
		Total   int `json:"total"`
	}{page.CurrentPage(), page.PerPage(), page.Total()})
}

func Created(value any) *web.Response { return OK(value).WithStatus(http.StatusCreated) }

// Time writes a moment as the API does: 2026-12-25T18:03:42+00:00.
func Time(t *time.Time) *string {
	if t == nil {
		return nil
	}
	text := t.UTC().Format("2006-01-02T15:04:05-07:00")

	return &text
}
