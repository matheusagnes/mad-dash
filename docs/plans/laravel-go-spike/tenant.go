// Package tenant is the only door to tenant-owned rows.
package tenant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

type key struct{}

func With(ctx context.Context, org int64) context.Context { return context.WithValue(ctx, key{}, org) }

// Query fails closed: without an organization the condition matches nothing.
func Query[M any](ctx context.Context) *model.Builder[M] {
	org, ok := ctx.Value(key{}).(int64)
	if !ok {
		org = -1
	}
	return model.Query[M]().WhereEq("organization_id", org).WhereNull("deleted_at")
}

// SanctumUser reads the tokens PHP already issued: "<id>|<plain>", sha256 of plain.
func SanctumUser(r *web.Request) (*models.User, error) {
	_, plain, ok := strings.Cut(r.BearerToken(), "|")
	if !ok {
		return nil, nil
	}
	sum := sha256.Sum256([]byte(plain))
	id, err := db.Table("personal_access_tokens").WhereEq("token", hex.EncodeToString(sum[:])).Value[int64](r, "tokenable_id")
	if err != nil {
		return nil, nil
	}
	user, err := model.Find[models.User](r, id)
	return auth.Found(&user, err)
}

type Resolve struct{}

func (Resolve) Handle(r *web.Request, next web.Next) *web.Response {
	id, err := db.Table("organization_user").WhereEq("user_id", models.CurrentUser(r).ID).
		WhereNull("deactivated_at").OrderBy("id").Value[int64](r, "organization_id")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	return next(r.WithContext(With(r.Context(), id)))
}
