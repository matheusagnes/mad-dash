package scim

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"app/attributes"
	"app/input"
)

// User is what a directory may say about a person. There is no role: it comes from the
// groups, or whoever holds the token could make anybody an administrator.
type User struct {
	Email      string
	Name       string
	ExternalID *string
	Active     bool
	// Attributes come in the schemas that extend the one of a person.
	Attributes attributes.Values
}

// Extensions of the profile whose attributes are kept. The first one is of this product and
// takes any name. The other is of the protocol, and what the big providers fill by default.
const (
	ownSchema        = "urn:ietf:params:scim:schemas:extension:maddash:2.0:User"
	enterpriseSchema = "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"
)

// enterprise has the attributes of that schema that say something about the person.
var enterprise = map[string]string{
	"employeenumber": "employeeNumber", "costcenter": "costCenter",
	"organization": "organization", "division": "division", "department": "department",
}

// attributeIn is the attribute that a path or the name of an object ends in, if it is of one
// of the extensions: empty for the whole of one.
func attributeIn(path string) (schema, name string, ok bool) {
	for _, schema := range []string{ownSchema, enterpriseSchema} {
		if rest, ok := strings.CutPrefix(strings.ToLower(path), strings.ToLower(schema)); ok && (rest == "" || rest[0] == ':') {
			return schema, strings.TrimPrefix(rest, ":"), true
		}
	}

	return "", "", false
}

// extend changes the attributes of one extension: one of them, or the ones in an object.
func (u *User) extend(schema, name string, value any) error {
	if name == "" {
		object, ok := value.(Object)
		if !ok && value != nil {
			return InvalidValue("`%s` must be an object.", schema)
		}
		if value == nil {
			maps.DeleteFunc(u.Attributes, func(name string, _ []string) bool { return (enterprise[name] != "") == (schema == enterpriseSchema) })
		}
		for name, value := range object {
			if err := u.extend(schema, name, value); err != nil {
				return err
			}
		}

		return nil
	}
	if schema == enterpriseSchema && enterprise[name] == "" {
		return nil
	}
	if !attributes.IsName(name) {
		return InvalidValue("`%s` cannot be the name of an attribute.", name)
	}
	if u.Attributes == nil {
		u.Attributes = attributes.Values{}
	}
	delete(u.Attributes, name)
	if values := attributes.Text(value); len(values) > 0 {
		u.Attributes[name] = values
	}
	if len(u.Attributes) > attributes.Most {
		return InvalidValue("A user can have at most %d attributes.", attributes.Most)
	}

	return nil
}

// Replace takes a whole profile. Without `active` the person stays as they are: a new
// profile is no reason to give back an access that was taken.
func (u *User) Replace(body Object) error {
	email, err := address(body)
	if err != nil {
		return err
	}
	given, family, err := nameParts(body["name"], "", "")
	if err != nil {
		return err
	}
	name, err := text("name", given+" "+family)
	if err != nil {
		return err
	}
	if name == "" {
		if name, err = text("displayName", body["displayname"]); err != nil {
			return err
		}
	}
	if name == "" {
		name, _, _ = strings.Cut(email, "@")
	}
	u.Email, u.Name = email, name

	if id, sent := body["externalid"]; sent {
		if u.ExternalID, err = identifier(id); err != nil {
			return err
		}
	}
	if active, sent := body["active"]; sent {
		if u.Active, err = truth("active", active); err != nil {
			return err
		}
	}
	// What is not there any more opened rows, so it does not stay.
	u.Attributes = nil
	for _, schema := range []string{ownSchema, enterpriseSchema} {
		if sent, ok := body[strings.ToLower(schema)]; ok {
			if err := u.extend(schema, "", sent); err != nil {
				return err
			}
		}
	}

	return nil
}

// Patch changes only what the request names.
func (u *User) Patch(body Object) error {
	steps, err := operations(body)
	if err != nil {
		return err
	}
	given, family := SplitName(u.Name)
	oldGiven, oldFamily := given, family
	for _, step := range steps {
		if step.verb == "remove" {
			if slices.Contains([]string{"active", "username", "displayname", "name", "name.formatted", "emails", "emails.value"}, step.path) {
				return InvalidValue("`%s` cannot be removed.", step.path)
			}
			step.value = nil
		}
		switch step.path {
		case "active":
			u.Active, err = truth("active", step.value)
		case "username":
			u.Email, err = email("userName", step.value)
		case "emails":
			var chosen, other string
			chosen, other, err = addresses(step.value)
			u.Email = cmp.Or(chosen, other, u.Email)
		case "emails.value":
			// Only one address is kept, and it is the one for work.
			if step.by == "" || step.match == "work" || step.by == "primary" && step.match == "true" {
				u.Email, err = email("emails.value", step.value)
			}
		case "externalid":
			u.ExternalID, err = identifier(step.value)
		case "displayname", "name.formatted":
			var name string
			name, err = text(step.path, step.value)
			given, family = SplitName(name)
		case "name.givenname":
			given, err = text(step.path, step.value)
		case "name.familyname":
			family, err = text(step.path, step.value)
		case "name":
			given, family, err = nameParts(step.value, given, family)
		case "roles", "groups":
			err = Mutability("`%s` is read-only — it is derived from group membership.", step.path)
		case extension:
			if schema, name, ok := attributeIn(step.sent); ok {
				err = u.extend(schema, name, step.value)
			}
		default:
			if !step.ignored() {
				err = step.unsupported()
			}
		}
		if err != nil {
			return err
		}
	}
	if given == oldGiven && family == oldFamily {
		return nil
	}
	if u.Name, err = text("name", given+" "+family); err == nil && u.Name == "" {
		err = InvalidValue("A user must have a name.")
	}

	return err
}

// address is the email of a profile: the primary one, or else the userName, or else any.
func address(body Object) (string, error) {
	chosen, other, err := addresses(body["emails"])
	if err != nil {
		return "", err
	}
	user, _ := email("userName", body["username"])
	found := cmp.Or(chosen, user, other)
	if found == "" {
		return "", InvalidValue("`userName` must be an email address, or `emails` must carry one.")
	}

	return found, nil
}

// addresses returns the primary email of a list, and the first of the others.
func addresses(value any) (chosen, other string, err error) {
	list, ok := value.([]any)
	if !ok && value != nil {
		return "", "", InvalidValue("`emails` must be a list.")
	}
	for _, item := range list {
		item, _ := item.(Object)
		found, err := email("emails.value", item["value"])
		if err != nil {
			continue
		}
		if first, _ := truth("primary", item["primary"]); first {
			chosen = cmp.Or(chosen, found)
		} else {
			other = cmp.Or(other, found)
		}
	}

	return chosen, other, nil
}

func email(attribute string, value any) (string, error) {
	read, err := text(attribute, value)
	if err != nil {
		return "", err
	}
	if !input.IsEmail(read) {
		return "", InvalidValue("`%s` must be an email address.", attribute)
	}

	return strings.ToLower(read), nil
}

func nameParts(value any, given, family string) (string, string, error) {
	name, ok := value.(Object)
	if !ok && value != nil {
		return "", "", InvalidValue("`name` must be an object.")
	}
	if formatted, err := text("name.formatted", name["formatted"]); formatted != "" || err != nil {
		given, family = SplitName(formatted)

		return given, family, err
	}
	var err error
	if part, sent := name["givenname"]; sent {
		if given, err = text("name.givenName", part); err != nil {
			return "", "", err
		}
	}
	if part, sent := name["familyname"]; sent {
		family, err = text("name.familyName", part)
	}

	return given, family, err
}

// SplitName guesses: only the whole name is stored.
func SplitName(name string) (given, family string) {
	given, family, _ = strings.Cut(strings.TrimSpace(name), " ")

	return given, strings.TrimSpace(family)
}
