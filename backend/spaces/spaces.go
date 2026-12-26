// Package spaces copies the content of an organization to another one, where it is changed without
// anybody seeing it, and brings the changes from one to the other. The copy reads with the same
// connections until somebody points them at others.
package spaces

import (
	"context"
	"crypto/rand"
	"maps"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/contentcode"
	"app/engine/modelcode"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/services"
	"app/tenant"
)

// Most is how many an organization has at a time.
const Most = 10

// Create copies what there is here now. What cannot be copied is left out, and said: a spreadsheet that
// people sent, an account of another service, the lake, and what reads any of them.
func Create(ctx context.Context, name string) (*models.Space, error) {
	home := tenant.Organization(ctx)
	if home.SpaceOf != nil {
		return nil, refuse("space_in_space", "This is a space already.")
	}
	var space models.Space
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		count, err := tenant.Query[models.Space](ctx).Count(ctx)
		if err != nil {
			return err
		}
		if count >= Most {
			return refuse("too_many_spaces", "There are too many spaces. Erase one first.")
		}
		files, leftOut, err := written(ctx)
		if err != nil {
			return err
		}

		organization := models.Organization{
			Name: home.Name + " · " + name, Slug: "space-" + strings.ToLower(rand.Text()), SpaceOf: &home.ID,
			Settings: home.Settings, Timezone: home.Timezone, CachePolicy: home.CachePolicy,
		}
		if err := model.Create(ctx, &organization); err != nil {
			return err
		}
		if err := let(ctx, organization.ID); err != nil {
			return err
		}
		there := inside(ctx, &organization)
		without, err := connect(ctx, there)
		if err != nil {
			return err
		}
		copied := maps.Clone(files)
		if err := fill(there, copied); err != nil {
			return err
		}
		for file := range files {
			if _, ok := copied[file]; !ok {
				leftOut = append(leftOut, file)
			}
		}
		slices.Sort(leftOut)
		started, _, err := written(there)
		if err != nil {
			return err
		}
		space = models.Space{
			CopyID: organization.ID, Name: name, CreatedBy: tenant.Author(ctx),
			Started: db.JSON[models.SpaceStart]{V: models.SpaceStart{Home: files, Copy: started}},
			LeftOut: db.JSON[[]string]{V: append(append([]string{}, without...), leftOut...)},
		}
		if err := tenant.Create(ctx, &space); err != nil {
			return err
		}

		return audit.Record(ctx, models.SpaceCreated, audit.OfOrganization(ctx), audit.Details{"space": name})
	})

	return &space, err
}

// let gives the person a place in the copy. Whether they are still an administrator of the first one is
// looked at each time that they enter.
func let(ctx context.Context, organization int64) error {
	there, err := tenant.Unscoped[models.Membership]("the place of the person in a space of theirs").
		WhereEq("organization_id", organization).WhereEq("user_id", tenant.UserID(ctx)).Exists(ctx)
	if there || err != nil {
		return err
	}
	now := date.Now(ctx)

	return model.Create(ctx, &models.Membership{OrganizationID: organization, UserID: tenant.UserID(ctx), Role: models.Owner, JoinedAt: &now})
}

// inside is the same person in the copy.
func inside(ctx context.Context, organization *models.Organization) context.Context {
	return tenant.WithMembership(ctx, &models.Membership{
		Organization: organization, OrganizationID: organization.ID, UserID: tenant.UserID(ctx), Role: models.Owner,
	})
}

// connect copies the connections, with their secrets as they are stored, and names the ones that only
// work in the first organization. The login that writes is not copied: nothing is written from a space.
func connect(ctx, there context.Context) (without []string, err error) {
	connections, err := tenant.Query[models.DataSource](ctx).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, from := range connections {
		source := models.DataSource{
			Name: from.Name, Engine: from.Engine, Mode: from.Mode, Host: from.Host, Port: from.Port, Database: from.Database,
			Username: from.Username, Password: from.Password, Credentials: from.Credentials, SSHHost: from.SSHHost, SSHPort: from.SSHPort,
			SSHUser: from.SSHUser, SSHPassword: from.SSHPassword, SSHPrivateKey: from.SSHPrivateKey, SSHUseKey: from.SSHUseKey,
			ReadOnly: from.ReadOnly, Options: from.Options, CachePolicy: from.CachePolicy, TableFilter: from.TableFilter,
			Status: "unknown", CreatedBy: tenant.Author(ctx),
		}
		if from.Engine == models.LakeEngine || services.From(ctx).Databases.Check(there, &source) != nil {
			without = append(without, from.Name)

			continue
		}
		if err := tenant.Create(there, &source); err != nil {
			return nil, err
		}
	}

	return without, nil
}

// fill puts the files in the copy, without the ones that lack something that is not there.
func fill(there context.Context, files modelcode.Files) error {
	may, err := permissions.Of(there)
	if err != nil {
		return err
	}
	for len(files) > 0 {
		plan, err := contentcode.NewPlan(there, may, files, false)
		if err != nil {
			return err
		}
		if plan.CanApply {
			_, err := contentcode.Apply(there, may, files, contentcode.Options{Publish: true, Review: plan.Review})

			return err
		}
		before := len(files)
		for _, entry := range plan.Entries {
			if entry.Error != nil {
				delete(files, entry.File)
			}
		}
		if len(files) == before {
			return refuse("space_unreadable", "Something in the content cannot be copied.")
		}
	}

	return nil
}

// written gives the content as files, and the ones that cannot be written.
func written(ctx context.Context) (modelcode.Files, []string, error) {
	if err := rowaccess.MustNotBeRuled(ctx); err != nil {
		return nil, nil, err
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, nil, err
	}
	content, err := contentcode.Read(ctx, may)
	if err != nil {
		return nil, nil, err
	}

	return content.Files(ctx, nil)
}

// Enter lets another administrator in.
func Enter(ctx context.Context, space *models.Space) (*models.Organization, error) {
	organization, err := model.Find[models.Organization](ctx, space.CopyID)
	if err != nil {
		return nil, err
	}

	return &organization, let(ctx, organization.ID)
}

// Erase deletes a space with everything that is in it. What was brought from it stays.
func Erase(ctx context.Context, space *models.Space) error {
	organization, err := model.Find[models.Organization](ctx, space.CopyID)
	if err != nil {
		return err
	}
	err = audit.Change(ctx, models.SpaceErased, audit.OfOrganization(ctx), audit.Details{"space": space.Name}, func(ctx context.Context) error {
		// The history has no link to the organization in the database.
		if _, err := tenant.Unscoped[models.QueryRun]("the history of a space that is erased").WhereEq("organization_id", organization.ID).Delete(ctx); err != nil {
			return err
		}
		_, err := db.Table("organizations").WhereEq("id", organization.ID).Delete(ctx)

		return err
	})
	if err != nil {
		return err
	}

	return services.From(ctx).Databases.EraseFiles(tenant.WithOrganization(ctx, &organization))
}

func refuse(reason, message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, message, map[string]string{"reason": reason})
}

// Of is the organization that a space is.
func Of(ctx context.Context, space *models.Space) (*models.Organization, error) {
	organization, err := model.Find[models.Organization](ctx, space.CopyID)

	return &organization, err
}

// Author is the name of who made a space, or nil when they are gone.
func Author(ctx context.Context, id int64) (*string, error) {
	user, err := model.Query[models.User]().WhereEq("id", id).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &user.Name, err
}
