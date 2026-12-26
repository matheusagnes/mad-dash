package outside

import (
	"context"

	"app/doors"
	"app/models"
)

func door(link *models.PublicLink) doors.Door {
	return doors.Door{Kind: "public link", ID: link.ID, Password: link.Password}
}

// Unlock gives the key that opens a link with a password. Changing the password ends every key
// that was given for it.
func Unlock(ctx context.Context, token, password, network string) (string, error) {
	ctx, link, err := byToken(ctx, token)
	if err != nil {
		return "", err
	}

	return door(link).Unlock(ctx, password, network)
}
