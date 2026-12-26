package tenant

import (
	"context"
	"fmt"
	"testing"

	"go.laravel.com/log"

	"app/models"
)

func TestEveryLineOfTheLogSaysForWhom(t *testing.T) {
	member := &models.Membership{UserID: 7, Organization: &models.Organization{ULID: "01abc"}}
	if got := fmt.Sprint(log.Attrs(WithMembership(context.Background(), member))); got != "[organization=01abc user=7]" {
		t.Error(got)
	}
}
