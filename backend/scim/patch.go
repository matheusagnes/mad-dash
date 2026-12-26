package scim

import (
	"regexp"
	"slices"
	"strings"
)

// operation is one step of a PATCH, with everything but the value in lower case.
type operation struct {
	verb string // add, replace or remove
	path string // "members", "name.givenname"
	sent string // the path as it came
	// The path of one item among many: members[value eq "…"].
	by, match string
	value     any
}

var valuePath = regexp.MustCompile(`(?i)^([a-z][\w$-]*)\[\s*([a-z][\w$-]*)\s+eq\s+(?:"([^"\\]*)"|(true|false))\s*\](\.[a-z][\w$-]*)?$`)

// operations reads the three shapes providers send: with a path, with an object of
// attributes and no path, and with the item to remove inside the path.
func operations(body Object) ([]operation, error) {
	schemas, _ := body["schemas"].([]any)
	if !slices.ContainsFunc(schemas, func(schema any) bool {
		name, _ := schema.(string)

		return strings.EqualFold(name, "urn:ietf:params:scim:api:messages:2.0:PatchOp")
	}) {
		return nil, invalidSyntax("A PATCH body must declare the PatchOp schema.")
	}
	steps, _ := body["operations"].([]any)
	if len(steps) == 0 {
		return nil, invalidSyntax("A PATCH body must carry at least one operation.")
	}

	var out []operation
	for _, step := range steps {
		step, ok := step.(Object)
		if !ok {
			return nil, invalidSyntax("Each operation must be an object.")
		}
		verb, _ := step["op"].(string)
		verb = strings.ToLower(strings.TrimSpace(verb))
		if verb != "add" && verb != "replace" && verb != "remove" {
			return nil, invalidSyntax("Unsupported operation %q.", verb)
		}
		value := step["value"]
		path, ok := step["path"].(string)
		if step["path"] != nil && !ok {
			return nil, invalidSyntax("The path of an operation must be a string.")
		}
		if path = strings.TrimSpace(path); path != "" {
			o := operation{verb: verb, path: path, value: value}
			if err := o.readPath(); err != nil {
				return nil, err
			}
			out = append(out, o)
			continue
		}

		attributes, ok := value.(Object)
		if !ok {
			return nil, invalidSyntax("A pathless operation must carry an object value.")
		}
		names := make([]string, 0, len(attributes))
		for name := range attributes {
			names = append(names, name)
		}
		// The order of an object means nothing, and the result may not depend on chance.
		slices.Sort(names)
		for _, name := range names {
			o := operation{verb: verb, path: name, value: attributes[name]}
			if err := o.readPath(); err != nil {
				return nil, err
			}
			out = append(out, o)
		}
	}

	return out, nil
}

// extension stands for the attributes of schemas this server does not have.
const extension = "extension"

func (o *operation) readPath() error {
	path := o.path
	o.sent = path
	if strings.HasPrefix(strings.ToLower(path), "urn:") {
		// The name of the schema ends in the last colon before the filter, if there is one.
		head, _, _ := strings.Cut(path, "[")
		if strings.Contains(strings.ToLower(head), ":extension:") {
			o.path = extension

			return nil
		}
		path = path[strings.LastIndex(head, ":")+1:]
	}
	if strings.Contains(path, "[") {
		parts := valuePath.FindStringSubmatch(path)
		if parts == nil {
			return invalidSyntax(`Only value paths of the form attr[value eq "…"] are supported.`)
		}
		path, o.by, o.match = parts[1]+parts[5], strings.ToLower(parts[2]), parts[3]+strings.ToLower(parts[4])
	}
	o.path = strings.ToLower(path)

	return nil
}

func (o operation) unsupported() error { return invalidSyntax("Unsupported patch path %q.", o.sent) }

// ignored attributes are the ones a provider sends along with the rest of a profile.
// Refusing them would stop a whole synchronization for something nobody asked for.
func (o operation) ignored() bool {
	base, _, _ := strings.Cut(o.path, ".")

	return slices.Contains([]string{
		extension, "id", "schemas", "meta",
		"locale", "timezone", "title", "usertype", "preferredlanguage", "nickname", "profileurl", "phonenumbers",
		"addresses", "photos", "entitlements", "ims", "x509certificates",
	}, base) || slices.Contains([]string{"name.middlename", "name.honorificprefix", "name.honorificsuffix"}, o.path)
}
