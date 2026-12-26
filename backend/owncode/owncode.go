// Package owncode decides which code of the cards runs in the browser of who reads them. It runs in
// a frame without network and without the session of anybody, as studio/ and
// frontend/public/frame.html say, and still only after a person let that same text run: what came
// from a program, a file or a package waits for one.
package owncode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/api"
	"app/audit"
	"app/models"
	"app/tenant"
)

// Runs tells whether a code is sent to who asks.
func Runs(ctx context.Context, code string) (bool, error) {
	running, err := Running(ctx, code)

	return running[code], err
}

// Running are the codes that are sent to who asks.
func Running(ctx context.Context, codes ...string) (map[string]bool, error) {
	if channel := audit.Channel(ctx); !tenant.Organization(ctx).OwnCode || channel == models.AgentChannel || channel == models.AssistantChannel {
		return nil, nil // an agent reads the rows, and draws nothing
	}
	allowed, err := Allowed(ctx, codes...)
	running := map[string]bool{}
	for code := range allowed {
		running[code] = true
	}

	return running, err
}

// Allowed gives who let each code run, and nothing for the ones that nobody did.
func Allowed(ctx context.Context, codes ...string) (map[string]models.OwnCode, error) {
	by := map[string]string{}
	hashes := make([]string, len(codes))
	for i, code := range codes {
		hashes[i] = hash(code)
		by[hashes[i]] = code
	}
	found, err := tenant.Query[models.OwnCode](ctx).WhereIn("hash", hashes).Get(ctx)
	allowed := map[string]models.OwnCode{}
	for _, one := range found {
		allowed[by[one.Hash]] = one
	}

	return allowed, err
}

// Allow lets a code run, when a person asks for it in the studio.
func Allow(ctx context.Context, code string, by *models.User) error {
	if by.Service || audit.Channel(ctx) != models.StudioChannel {
		return api.Fail(http.StatusForbidden, api.AuthForbidden, "Only a person lets the code of a card run, in the studio.", nil)
	}
	if !tenant.Organization(ctx).OwnCode {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This organization does not run code in its cards.",
			map[string]string{"field": "html", "reason": "own_code_off"})
	}
	if allowed, err := Allowed(ctx, code); err != nil || len(allowed) > 0 {
		return err
	}
	one := &models.OwnCode{Hash: hash(code), UserID: &by.ID, UserName: by.Name, CreatedAt: date.Now(ctx)}
	// Whoever has the code knows which one it was, and the trail does not have it.
	err := audit.Change(ctx, models.CodeAllowed, audit.OfOrganization(ctx), audit.Details{"code": one.Hash[:12]}, func(ctx context.Context) error {
		return tenant.Create(ctx, one)
	})
	if db.IsUniqueViolation(err) {
		return nil // somebody did it at the same time
	}

	return err
}

func hash(code string) string {
	// What is saved with a card loses the spaces around it.
	sum := sha256.Sum256([]byte(strings.TrimSpace(code)))

	return hex.EncodeToString(sum[:])
}
