package posting

import (
	"context"

	"app/engine/connector"
	"app/models"
)

// What package adchanges has in common with the posts: the logins that may write, who may confirm, and
// who is told when something goes wrong.

// Enter gives the way into the service of a login. The reference is who its limits count.
func Enter(ctx context.Context, login *models.PostLogin, reference string) (*connector.Session, error) {
	s, _, err := enter(ctx, login, reference)

	return s, err
}

var (
	// Explained is an error of a service as the API says it. A login that is over is written down.
	Explained = explained
	Problem   = problem
	StillMay  = stillMay
	Within    = within
	Admins    = admins
)
