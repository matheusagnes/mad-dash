package models

import (
	"context"
	"crypto/rand"
	"strings"

	"go.laravel.com/model"
	"go.laravel.com/str"
)

// OrganizationSlug returns a slug nobody has, not even a deleted organization.
func OrganizationSlug(ctx context.Context, name string) (string, error) {
	base := str.Slug(str.ASCII(name))
	if base == "" {
		base = "org"
	}
	for slug := base; ; slug = base + "-" + strings.ToLower(rand.Text()[:4]) {
		taken, err := model.Query[Organization]().WhereEq("slug", slug).Exists(ctx)
		if err != nil || !taken {
			return slug, err
		}
	}
}
