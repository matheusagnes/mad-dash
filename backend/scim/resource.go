package scim

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/web"
)

const (
	userSchema  = "urn:ietf:params:scim:schemas:core:2.0:User"
	groupSchema = "urn:ietf:params:scim:schemas:core:2.0:Group"
)

// Meta is where a resource is and which version of it this is.
type Meta struct {
	Type     string `json:"resourceType"`
	Created  string `json:"created"`
	Modified string `json:"lastModified"`
	Location string `json:"location"`
	Version  string `json:"version"`
}

// Reference points from a group to its members, or back.
type Reference struct {
	Value   string `json:"value"`
	Display string `json:"display"`
	Ref     string `json:"$ref"`
	Type    string `json:"type"`
}

// UserResource is a person as the directory of one organization sees them.
type UserResource struct {
	Schemas     []string    `json:"schemas"`
	ID          string      `json:"id"`
	ExternalID  *string     `json:"externalId"`
	UserName    string      `json:"userName"`
	Name        fullNames   `json:"name"`
	DisplayName string      `json:"displayName"`
	Emails      []workEmail `json:"emails"`
	Active      bool        `json:"active"`
	Groups      []Reference `json:"groups"`
	Roles       []role      `json:"roles"`
	Meta        *Meta       `json:"meta,omitzero"`

	Extensions map[string]map[string]any `json:",inline"`
}

type fullNames struct {
	Formatted string `json:"formatted"`
	Given     string `json:"givenName"`
	Family    string `json:"familyName"`
}

type workEmail struct {
	Value   string `json:"value"`
	Type    string `json:"type"`
	Primary bool   `json:"primary"`
}

type role struct {
	Value   string `json:"value"`
	Primary bool   `json:"primary"`
	Type    string `json:"type"`
}

type GroupResource struct {
	Schemas     []string    `json:"schemas"`
	ID          string      `json:"id"`
	DisplayName string      `json:"displayName"`
	ExternalID  *string     `json:"externalId"`
	Members     []Reference `json:"members"`
	Meta        *Meta       `json:"meta,omitzero"`
}

// Resource is one of the two, with the version it is in.
type Resource interface{ meta() *Meta }

func (u *UserResource) meta() *Meta  { return u.Meta }
func (g *GroupResource) meta() *Meta { return g.Meta }

// Base is the address of this channel, which goes in every resource.
type Base string

func (b Base) User(id string, user User, roleName string, groups []Reference, created, modified time.Time) *UserResource {
	given, family := SplitName(user.Name)
	resource := &UserResource{
		Schemas: []string{userSchema}, ID: id, ExternalID: user.ExternalID, UserName: user.Email,
		Name: fullNames{user.Name, given, family}, DisplayName: user.Name,
		Emails: []workEmail{{user.Email, "work", true}}, Active: user.Active,
		Groups: groups, Roles: []role{{roleName, true, "organization"}},
	}
	for name, values := range user.Attributes {
		schema := ownSchema
		if known := enterprise[name]; known != "" {
			schema, name = enterpriseSchema, known
		}
		if resource.Extensions == nil {
			resource.Extensions = map[string]map[string]any{}
		}
		if resource.Extensions[schema] == nil {
			resource.Extensions[schema] = map[string]any{}
			resource.Schemas = append(resource.Schemas, schema)
		}
		if resource.Extensions[schema][name] = values; len(values) == 1 {
			resource.Extensions[schema][name] = values[0]
		}
	}
	slices.Sort(resource.Schemas[1:])
	resource.Meta = meta("User", b.location("Users", id), version(resource), created, modified)

	return resource
}

func (b Base) Group(id string, group Group, members []Reference, created, modified time.Time) *GroupResource {
	resource := &GroupResource{
		Schemas: []string{groupSchema}, ID: id, DisplayName: group.Name, ExternalID: group.ExternalID, Members: members,
	}
	resource.Meta = meta("Group", b.location("Groups", id), version(resource), created, modified)

	return resource
}

func (b Base) Member(id, name string) Reference {
	return Reference{id, name, b.location("Users", id), "User"}
}

func (b Base) GroupOf(id, name string) Reference {
	return Reference{id, name, b.location("Groups", id), "direct"}
}

func (b Base) location(kind, id string) string { return string(b) + "/" + kind + "/" + id }

func meta(kind, location, version string, created, modified time.Time) *Meta {
	return &Meta{kind, created.UTC().Format(time.RFC3339), modified.UTC().Format(time.RFC3339), location, version}
}

// version changes with what the resource says, and with nothing else.
func version(resource any) string {
	// None of the types above can fail.
	content, _ := json.Marshal(resource, json.Deterministic(true))
	sum := sha256.Sum256(content)

	return `W/"` + hex.EncodeToString(sum[:16]) + `"`
}

// Show answers with one resource, or with nothing when the client already has it.
func Show(r *web.Request, resource Resource) *web.Response {
	current := resource.meta().Version
	if sent := r.Header.Values("If-None-Match"); len(sent) > 0 && matches(sent, current) {
		return web.NoContent().WithStatus(http.StatusNotModified).WithHeader("ETag", current)
	}

	return Answer(resource).WithHeader("ETag", current)
}

func Created(resource Resource) *web.Response {
	return Answer(resource).WithStatus(http.StatusCreated).
		WithHeader("ETag", resource.meta().Version).
		WithHeader("Location", resource.meta().Location)
}

// CheckVersion refuses to write over a change the client did not see.
func CheckVersion(r *web.Request, resource Resource) error {
	if sent := r.Header.Values("If-Match"); len(sent) == 0 || matches(sent, resource.meta().Version) {
		return nil
	}

	return &Error{Status: http.StatusPreconditionFailed, Detail: "The resource changed since it was read."}
}

func matches(headers []string, version string) bool {
	bare := func(tag string) string { return strings.TrimPrefix(strings.TrimSpace(tag), "W/") }

	return slices.ContainsFunc(strings.Split(strings.Join(headers, ","), ","), func(tag string) bool {
		return bare(tag) == "*" || bare(tag) == bare(version)
	})
}
