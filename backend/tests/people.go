package tests

import (
	"testing"

	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/tokens"
)

// Person is someone signed in, and the organization they work in.
type Person struct {
	User         models.User
	Organization models.Organization
	Membership   models.Membership
	Token        string
}

// Password is the one of every person.
const Password = "correct horse"

// Join creates a user in an organization, or in a new one when it is nil.
func Join(t testing.TB, client *laraveltest.Client, email string, role models.Role, organization *models.Organization) Person {
	t.Helper()
	ctx := client.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	if organization == nil {
		slug, err := models.OrganizationSlug(ctx, "Work of "+email)
		must(err)
		organization = &models.Organization{Name: "Work of " + email, Slug: slug}
		must(model.Create(ctx, organization))
	}
	password, err := hash.Make(ctx, Password)
	must(err)
	person := Person{Organization: *organization}
	person.User = models.User{Name: email, Email: email, Password: password, Locale: "en", CurrentOrganizationID: &organization.ID}
	must(model.Create(ctx, &person.User))
	person.Membership = models.Membership{OrganizationID: organization.ID, UserID: person.User.ID, Role: role}
	must(model.Create(ctx, &person.Membership))
	person.Token, err = tokens.Issue(ctx, &person.User, tokens.Session{Method: models.ByPassword})
	must(err)

	return person
}
