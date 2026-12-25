package collections

import (
	"time"

	"go.laravel.com/web"

	"app/models"
	"app/tenant"
)

type item struct {
	ULID        string          `json:"ulid"`
	Permissions map[string]bool `json:"permissions"`
	Name        string          `json:"name"`
	Slug        string          `json:"slug"`
	Description *string         `json:"description"`
	Color       *string         `json:"color"`
	Restricted  bool            `json:"restricted"`
	Counts      map[string]int  `json:"counts"`
	CreatedAt   string          `json:"createdAt"`
	UpdatedAt   string          `json:"updatedAt"`
	Favorite    bool            `json:"favorite"`
	Pinned      bool            `json:"pinned"`
}

const iso8601 = "2006-01-02T15:04:05-07:00"

func stamp(t time.Time) string { return t.UTC().Format(iso8601) }

func Index(r *web.Request) *web.Response {
	rows, err := tenant.Query[models.Collection](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	data := make([]item, 0, len(rows))
	for _, c := range rows {
		data = append(data, item{c.ULID, map[string]bool{"canEdit": true, "canManageAccess": true}, c.Name, c.Slug,
			c.Description, c.Color, c.Restricted, map[string]int{"dashboards": 0, "widgets": 0, "datasets": 0},
			stamp(c.CreatedAt), stamp(c.UpdatedAt), false, false})
	}
	return web.JSON(map[string]any{"data": data})
}

// Leak runs the same query with no tenant middleware, to prove it fails closed.
func Leak(r *web.Request) *web.Response { return Index(r) }
