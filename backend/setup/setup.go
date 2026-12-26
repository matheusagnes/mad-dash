// Package setup makes the first organizations of an installation from a file: their people, the
// connections to their databases and their content. It only makes what is not there. An
// organization that exists is left alone, so that what somebody removed does not come back each
// time that the server starts.
package setup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/contentcode"
	"app/engine/modelcode"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/passwords"
	"app/permissions"
	"app/services"
	"app/sources"
	"app/tenant"
)

// Done is what a file made in one organization.
type Done struct {
	Slug                         string
	Existed                      bool
	People, Connections, Content int
}

// Run applies the file. Each organization is made whole or not at all.
func Run(ctx context.Context, path string, lookup func(string) (string, bool)) ([]Done, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(path)
	document, err := modelcode.ReadDocument(name, string(text), "organizations")
	if err != nil {
		return nil, err
	}
	listed, _ := document.Get("organizations")
	organizations, ok := listed.([]any)
	if !ok || len(organizations) == 0 {
		return nil, fmt.Errorf("%s: organizations must be a list with at least one", name)
	}
	var all []Done
	for i, value := range organizations {
		at := fmt.Sprintf("organizations[%d]", i)
		one, err := newSection(at, value, "slug", "name", "people", "connections", "content")
		if err != nil {
			return all, fmt.Errorf("%s: %w", name, err)
		}
		one.lookup, one.folder = lookup, filepath.Dir(path)
		done, err := one.organization(ctx)
		if err != nil {
			return all, fmt.Errorf("%s: %w", name, err)
		}
		all = append(all, done)
	}

	return all, nil
}

// section is a part of the file, that knows its place to say what is wrong.
type section struct {
	at, folder string
	values     *ordered.Map
	lookup     func(string) (string, bool)
}

func newSection(at string, value any, known ...string) (*section, error) {
	values, ok := value.(*ordered.Map)
	if !ok {
		return nil, fmt.Errorf("%s must have names and values", at)
	}
	for name := range values.All() {
		if !slices.Contains(known, name) {
			return nil, fmt.Errorf("%s: %q is not known. Use %s", at, name, strings.Join(known, ", "))
		}
	}

	return &section{at: at, values: values}, nil
}

func (s *section) list(name string, known ...string) ([]*section, error) {
	value, ok := s.values.Get(name)
	if !ok || value == nil {
		return nil, nil
	}
	listed, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("%s.%s must be a list", s.at, name)
	}
	found := make([]*section, len(listed))
	for i, value := range listed {
		one, err := newSection(fmt.Sprintf("%s.%s[%d]", s.at, name, i), value, known...)
		if err != nil {
			return nil, err
		}
		one.lookup, one.folder = s.lookup, s.folder
		found[i] = one
	}

	return found, nil
}

var reference = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// data gives the values with each ${NAME} changed for the variable. The answers of the rules
// name fields and never say what is in them, which may be a secret.
func (s *section) data(ctx context.Context, fields ...input.Field) (input.Data, error) {
	filled := &ordered.Map{}
	for name, value := range s.values.All() {
		if text, ok := value.(string); ok {
			var missing string
			value = reference.ReplaceAllStringFunc(text, func(found string) string {
				variable := found[2 : len(found)-1]
				text, ok := s.lookup(variable)
				if !ok {
					missing = variable
				}

				return text
			})
			if missing != "" {
				return input.Data{}, fmt.Errorf("%s.%s: the variable %s is not set", s.at, name, missing)
			}
		}
		filled.Set(camel(name), value)
	}
	data := input.NewData(filled)
	if _, err := data.Validate(ctx, fields...); err != nil {
		return data, fmt.Errorf("%s: %w", s.at, explained(err))
	}

	return data, nil
}

// explained lists the fields and the rules that they broke.
func explained(err error) error {
	refused, ok := errors.AsType[*api.Error](err)
	if !ok || refused.Code != api.ValidationFailed {
		return err
	}
	broken, ok := refused.Details.(*ordered.Map)
	if !ok {
		return err
	}
	var parts []string
	for field, rules := range broken.All() {
		parts = append(parts, fmt.Sprintf("%s broke %v", field, rules))
	}

	return errors.New(strings.Join(parts, "; "))
}

// camel is the name that the API gives to a field: ssh_host is sshHost.
func camel(name string) string {
	parts := strings.Split(name, "_")
	for i, part := range parts[1:] {
		if part != "" {
			parts[i+1] = strings.ToUpper(part[:1]) + part[1:]
		}
	}

	return strings.Join(parts, "")
}

func (s *section) organization(ctx context.Context) (Done, error) {
	data, err := s.data(ctx,
		input.F("slug", "required|string|max:255", input.Matching(modelcode.IsSlug)),
		input.F("name", "required|string|max:255"),
		input.F("content", "sometimes|nullable|string"),
	)
	if err != nil {
		return Done{}, err
	}
	done := Done{Slug: data.String("slug")}
	if done.Existed, err = model.Query[models.Organization]().WhereEq("slug", done.Slug).Exists(ctx); err != nil || done.Existed {
		return done, err
	}
	people, err := s.list("people", "email", "name", "password", "role", "locale")
	if err != nil {
		return done, err
	}
	connections, err := s.list("connections", "name", "engine", "mode", "host", "port", "database", "username", "password", "credentials",
		"ssh_host", "ssh_port", "ssh_user", "ssh_password", "ssh_private_key", "ssh_use_key", "read_only", "options")
	if err != nil {
		return done, err
	}

	err = db.Transaction(ctx, func(ctx context.Context) error {
		organization := models.Organization{Name: data.String("name"), Slug: done.Slug}
		if err := model.Create(ctx, &organization); err != nil {
			return err
		}
		owned := false
		for _, one := range people {
			role, err := one.person(ctx, &organization)
			if err != nil {
				return err
			}
			owned = owned || role == models.Owner
			done.People++
		}
		if !owned {
			return fmt.Errorf("%s.people: one of them must be the owner", s.at)
		}
		// Whoever writes the file of the server may do anything in it.
		ctx = tenant.WithMembership(ctx, &models.Membership{Organization: &organization, OrganizationID: organization.ID, Role: models.Owner})
		for _, one := range connections {
			if err := one.connection(ctx); err != nil {
				return err
			}
			done.Connections++
		}
		if folder := data.String("content"); folder != "" {
			done.Content, err = s.content(ctx, folder)
		}

		return err
	})

	return done, err
}

// person makes an account, or lets in one that exists, whose password stays.
func (s *section) person(ctx context.Context, organization *models.Organization) (models.Role, error) {
	data, err := s.data(ctx,
		input.F("email", "required|email|max:255"),
		input.F("role", "required|string", input.In(string(models.Owner), string(models.Admin), string(models.Editor), string(models.Viewer))),
		input.F("name", "sometimes|string|max:255"),
		input.F("locale", "sometimes|string", input.In(models.Locales...)),
	)
	if err != nil {
		return "", err
	}
	role, email := models.Role(data.String("role")), data.String("email")
	user, err := model.Query[models.User]().WhereRaw("LOWER(email) = ?", strings.ToLower(email)).First(ctx)
	now := date.Now(ctx)
	switch {
	case db.IsNotFound(err):
		data, err := s.data(ctx, input.F("name", "required|string"), input.F("password", passwords.Rules(ctx)...))
		if err != nil {
			return "", err
		}
		// Whoever runs the server answers for the address.
		user = models.User{Name: data.String("name"), Email: email, Locale: "en", CurrentOrganizationID: &organization.ID, EmailVerifiedAt: &now}
		if data.Has("locale") {
			user.Locale = data.String("locale")
		}
		if err := user.SetPassword(ctx, data.String("password")); err != nil {
			return "", err
		}
		if err := model.Create(ctx, &user); err != nil {
			return "", err
		}
	case err != nil:
		return "", err
	case user.Service:
		return "", fmt.Errorf("%s: %s is not the account of a person", s.at, email)
	}

	return role, model.Create(ctx, &models.Membership{OrganizationID: organization.ID, UserID: user.ID, Role: role, JoinedAt: &now})
}

func (s *section) connection(ctx context.Context) error {
	data, err := s.data(ctx, sources.Fields("required")...)
	if err != nil {
		return err
	}
	source := models.DataSource{Mode: "direct", ReadOnly: true, Status: "unknown"}
	if err := sources.Fill(ctx, &source, data); err != nil {
		return err
	}
	if err := services.From(ctx).Databases.Check(ctx, &source); err != nil {
		return fmt.Errorf("%s: %w", s.at, err)
	}

	return tenant.Create(ctx, &source)
}

func (s *section) content(ctx context.Context, folder string) (int, error) {
	if !filepath.IsAbs(folder) {
		folder = filepath.Join(s.folder, folder)
	}
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return 0, fmt.Errorf("%s.content: %w", s.at, errors.Join(err, fs.ErrNotExist))
	}
	files, err := contentcode.Set.ReadFolder(os.DirFS(folder))
	if err != nil {
		return 0, err
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return 0, err
	}
	plan, err := contentcode.NewPlan(ctx, may, files, false)
	if err != nil {
		return 0, err
	}
	for _, entry := range plan.Entries {
		if entry.Error != nil {
			return 0, fmt.Errorf("%s.content: %s: %s", s.at, entry.File, entry.Error.Message)
		}
	}
	applied, err := contentcode.Apply(ctx, may, files, contentcode.Options{Publish: true, Review: plan.Review})
	if err != nil {
		return 0, err
	}

	return applied.Counts[string(modelcode.Created)], nil
}
