package sso

import (
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/api"
	"app/directory"
	"app/models"
)

type member struct {
	ULID          string        `json:"ulid"`
	Name          string        `json:"name"`
	Email         string        `json:"email"`
	Role          models.Role   `json:"role"`
	Source        models.Source `json:"source"`
	ExternalID    *string       `json:"externalId"`
	Active        bool          `json:"active"`
	DeactivatedAt *string       `json:"deactivatedAt"`
	JoinedAt      *string       `json:"joinedAt"`
}

// IndexMembers tells who put each member here, including the ones that lost the access.
func IndexMembers(r *web.Request) *web.Response {
	number := func(name string, missing int) int {
		if n, err := strconv.ParseInt(r.URL.Query().Get(name), 10, 32); err == nil {
			return int(n)
		}

		return missing
	}
	size, page := min(100, max(5, number("perPage", 25))), max(1, number("page", 1))

	query := directory.Members(r)
	total, err := query.Count(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := query.
		OrderBySub(db.Table("users").WhereColumn("users.id", "=", "organization_user.user_id").Select("name")).
		OrderBy("user_id").Offset((page - 1) * size).Limit(size).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]member, len(found))
	for i, m := range found {
		shown[i] = member{
			m.User.ULID, m.User.Name, m.User.Email, m.Role, m.ProvisionSource, m.ExternalID,
			m.DeactivatedAt == nil, api.Time(m.DeactivatedAt), api.Time(m.JoinedAt),
		}
	}

	return api.WithMeta(shown, struct {
		Page    int `json:"page"`
		PerPage int `json:"perPage"`
		Total   int `json:"total"`
	}{page, size, total})
}
