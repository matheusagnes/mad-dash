package directory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/appearance"
	"app/attributes"
	"app/ldap"
	"app/mails"
	"app/models"
	"app/services"
	"app/tenant"
)

// Losing more people than both at once looks like a mistake of the directory, such as a moved
// branch or a renamed group, and not like people who left.
const (
	fewPeople = 5
	fewShare  = 5 // one in five
)

// remindEvery is how often administrators are told that a review was held.
const remindEvery = 24 * time.Hour

// Review is what reading the people of the directory again did.
type Review struct {
	All, Lost, Back int
	// Held is when so many would lose the access that nothing was changed.
	Held bool
}

// ReviewLDAP reads again the people that the LDAP directory put in the organization: who is not
// in it any more, was turned off or is in no group with access loses the access, and who came
// back has it again. Members that somebody invited are not of the directory, and stay. When it
// does not answer nothing changes. With all it goes on whatever the number of people.
func ReviewLDAP(ctx context.Context, client *ldap.Client, all bool) (Review, error) {
	members, err := Members(ctx).WhereEq("provision_source", models.LDAP).WhereNe("role", models.Owner).
		WhereRaw("(deactivated_at IS NULL OR awaits_directory = ?)", true).OrderBy("id").Get(ctx)
	if err != nil || len(members) == 0 {
		return Review{}, err
	}
	logins := make([]string, len(members))
	for i := range members {
		logins[i] = members[i].User.Email
	}
	// Before the transactions: a slow directory must not keep the organization locked.
	found, err := client.Look(logins)
	if err != nil {
		return Review{}, err
	}

	var review Review
	for i := range members {
		if members[i].DeactivatedAt != nil {
			continue
		}
		review.All++
		if person, said := found[logins[i]]; said && roleIn(client, person) == "" {
			review.Lost++
		}
	}
	if !all && review.Lost > fewPeople && review.Lost*fewShare > review.All {
		review.Held = true

		return review, tellHeld(ctx, review)
	}

	review.Lost = 0
	var failed []error
	for i := range members {
		person, said := found[logins[i]]
		if !said {
			continue
		}
		// One that fails does not keep the access of the ones after it.
		change, err := Change(ctx, func(ctx context.Context) (int, error) {
			return follow(ctx, members[i].ID, client, person)
		})
		if err != nil {
			failed = append(failed, fmt.Errorf("member %d: %w", members[i].ID, err))

			continue
		}
		if change < 0 {
			review.Lost++
		} else if change > 0 {
			review.Back++
		}
	}

	return review, errors.Join(failed...)
}

func roleIn(client *ldap.Client, person *ldap.Person) models.Role {
	if person == nil {
		return ""
	}

	return client.Role(person.Groups)
}

// follow makes a member what the directory says: -1 when they lost the access, 1 when they have
// it back. They are read again, for somebody could have changed them while it was asked.
func follow(ctx context.Context, id int64, client *ldap.Client, person *ldap.Person) (int, error) {
	m, err := Members(ctx).WhereEq("id", id).First(ctx)
	if db.IsNotFound(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if m.ProvisionSource != models.LDAP || m.Role == models.Owner || m.DeactivatedAt != nil && !m.AwaitsDirectory {
		return 0, nil
	}
	role := roleIn(client, person)
	if role == "" {
		if m.DeactivatedAt != nil {
			return 0, nil
		}
		if err := Deactivate(ctx, &m); err != nil {
			return 0, err
		}

		return -1, model.Update(ctx, &m, db.Values{"awaits_directory": true})
	}

	change := 0
	if m.DeactivatedAt != nil {
		if err := Reactivate(ctx, &m); err != nil {
			return 0, err
		}
		change = 1
	}
	if role != m.Role {
		if err := ranked(ctx, &m, role); err != nil {
			return 0, err
		}
	}

	return change, attributes.Set(ctx, m.UserID, models.LDAP, person.Attributes)
}

// tellHeld writes to the owners and administrators, who may be the only ones to notice.
func tellHeld(ctx context.Context, review Review) error {
	organization, settings := tenant.Organization(ctx), services.From(ctx).Settings
	if !settings.SendsEmail {
		return nil
	}
	first, err := cache.Add(ctx, fmt.Sprintf("directory-held:%d", organization.ID), true, remindEvery)
	if err != nil || !first {
		return err
	}
	members, err := tenant.People(ctx).WhereNull("deactivated_at").WhereIn("role", []models.Role{models.Owner, models.Admin}).With("user").Get(ctx)
	if err != nil {
		return err
	}
	brand, err := appearance.Mail(ctx, organization, nil)
	if err != nil {
		return err
	}
	var failed []error
	for _, member := range members {
		if member.User.DeactivatedAt == nil {
			failed = append(failed, mails.DirectoryHeld(ctx, brand, member.User, organization.Name, review.Lost, review.All, settings.StudioURL))
		}
	}

	return errors.Join(failed...)
}
