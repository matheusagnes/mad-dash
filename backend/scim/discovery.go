package scim

import "strings"

// What a provider reads before it sends anything, to decide what to try.

type described struct {
	Type     string `json:"resourceType"`
	Location string `json:"location"`
}

type supported struct {
	Supported bool `json:"supported"`
}

func (b Base) Configuration() any {
	type bulk struct {
		supported
		MaxOperations  int `json:"maxOperations"`
		MaxPayloadSize int `json:"maxPayloadSize"`
	}
	type filter struct {
		supported
		MaxResults int `json:"maxResults"`
	}
	type authentication struct {
		Type        string `json:"type"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Spec        string `json:"specUri"`
		Primary     bool   `json:"primary"`
	}

	return struct {
		Schemas        []string         `json:"schemas"`
		Documentation  string           `json:"documentationUri"`
		Patch          supported        `json:"patch"`
		Bulk           bulk             `json:"bulk"`
		Filter         filter           `json:"filter"`
		ChangePassword supported        `json:"changePassword"`
		Sort           supported        `json:"sort"`
		ETag           supported        `json:"etag"`
		Authentication []authentication `json:"authenticationSchemes"`
		Meta           described        `json:"meta"`
	}{
		Schemas:       []string{"urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"},
		Documentation: "https://github.com/mad-dash/mad-dash/blob/main/docs/sso-saml-scim.md",
		Patch:         supported{true},
		Filter:        filter{supported{true}, maxCount},
		ETag:          supported{true},
		Authentication: []authentication{{
			"oauthbearertoken", "OAuth Bearer Token",
			"A per-organization token minted in Settings › SSO. Send it as Authorization: Bearer <token>.",
			"https://www.rfc-editor.org/info/rfc6750", true,
		}},
		Meta: described{"ServiceProviderConfig", string(b) + "/ServiceProviderConfig"},
	}
}

type ResourceType struct {
	Schemas     []string  `json:"schemas"`
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Endpoint    string    `json:"endpoint"`
	Description string    `json:"description"`
	Schema      string    `json:"schema"`
	Extensions  []string  `json:"schemaExtensions"`
	Meta        described `json:"meta"`
}

func (b Base) ResourceTypes() []ResourceType {
	kind := func(id, description, schema string) ResourceType {
		return ResourceType{
			[]string{"urn:ietf:params:scim:schemas:core:2.0:ResourceType"}, id, id, "/" + id + "s", description, schema,
			[]string{}, described{"ResourceType", b.location("ResourceTypes", id)},
		}
	}

	return []ResourceType{
		kind("User", "A member of this organization.", userSchema),
		kind("Group", "A directory group. Its name is what the role mapping keys on.", groupSchema),
	}
}

type Schema struct {
	Schemas     []string  `json:"schemas"`
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Attributes  []any     `json:"attributes"`
	Meta        described `json:"meta"`
}

type attribute struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	MultiValued bool   `json:"multiValued"`
	Required    bool   `json:"required"`
	CaseExact   bool   `json:"caseExact"`
	Mutability  string `json:"mutability"`
	Returned    string `json:"returned"`
	Uniqueness  string `json:"uniqueness"`
}

type compound struct {
	Name        string      `json:"name"`
	Type        string      `json:"type"`
	MultiValued bool        `json:"multiValued"`
	Required    bool        `json:"required"`
	Mutability  string      `json:"mutability"`
	Returned    string      `json:"returned"`
	Parts       []attribute `json:"subAttributes"`
}

func (b Base) Schemas() []Schema {
	schema := func(id, description string, attributes ...any) Schema {
		return Schema{
			[]string{"urn:ietf:params:scim:schemas:core:2.0:Schema"}, id, id[strings.LastIndex(id, ":")+1:], description,
			attributes, described{"Schema", b.location("Schemas", id)},
		}
	}
	// Each part is "name type".
	parts := func(name, mutability string, many bool, parts ...string) compound {
		c := compound{Name: name, Type: "complex", MultiValued: many, Mutability: mutability, Returned: "default"}
		for _, part := range parts {
			name, kind, _ := strings.Cut(part, " ")
			c.Parts = append(c.Parts, attribute{Name: name, Type: kind, Mutability: mutability, Returned: "default", Uniqueness: "none"})
		}

		return c
	}
	plain := func(name, kind string) attribute {
		return attribute{Name: name, Type: kind, Mutability: "readWrite", Returned: "default", Uniqueness: "none"}
	}
	key := func(name string) attribute {
		return attribute{Name: name, Type: "string", Required: true, Mutability: "readWrite", Returned: "default", Uniqueness: "server"}
	}

	return []Schema{
		schema(userSchema, "SCIM core User, restricted to the attributes mad-dash stores.",
			key("userName"), plain("externalId", "string"), plain("displayName", "string"), plain("active", "boolean"),
			parts("name", "readWrite", false, "formatted string", "givenName string", "familyName string"),
			parts("emails", "readWrite", true, "value string", "type string", "primary boolean"),
			parts("groups", "readOnly", true, "value string", "display string"),
			parts("roles", "readOnly", true, "value string", "primary boolean")),
		schema(groupSchema, "SCIM core Group. The displayName is the key of the role mapping.",
			key("displayName"), plain("externalId", "string"),
			parts("members", "readWrite", true, "value string", "display string")),
	}
}
