package scim

import (
	"slices"
	"strings"
)

// Group is a group of the directory, with the ids of its members.
type Group struct {
	Name       string
	ExternalID *string
	Members    []string
}

func (g *Group) Replace(body Object) (err error) {
	if err = g.rename(body["displayname"]); err != nil {
		return err
	}
	if g.ExternalID, err = identifier(body["externalid"]); err != nil {
		return err
	}
	g.Members, err = memberIDs(body["members"])

	return err
}

func (g *Group) Patch(body Object) error {
	steps, err := operations(body)
	if err != nil {
		return err
	}
	for _, step := range steps {
		switch step.path {
		case "displayname":
			if step.verb == "remove" {
				step.value = nil
			}
			err = g.rename(step.value)
		case "externalid":
			if step.verb == "remove" {
				step.value = nil
			}
			g.ExternalID, err = identifier(step.value)
		case "members":
			err = g.change(step)
		default:
			if !step.ignored() {
				err = step.unsupported()
			}
		}
		if err != nil {
			return err
		}
	}

	return nil
}

func (g *Group) rename(value any) error {
	name, err := text("displayName", value)
	if err == nil && name == "" {
		err = InvalidValue("`displayName` is required.")
	}
	g.Name = name

	return err
}

func (g *Group) change(step operation) error {
	if step.by != "" {
		if step.by != "value" || step.verb != "remove" {
			return step.unsupported()
		}
		step.value = []any{step.match}
	}
	ids, err := memberIDs(step.value)
	if err != nil {
		return err
	}
	switch {
	case step.verb == "replace", step.verb == "remove" && step.value == nil:
		g.Members = ids
	case step.verb == "remove":
		gone := map[string]bool{}
		for _, id := range ids {
			gone[id] = true
		}
		g.Members = slices.DeleteFunc(g.Members, func(id string) bool { return gone[id] })
	default:
		g.Members = distinct(append(g.Members, ids...))
	}

	return nil
}

// memberIDs reads a list of {"value": id}, or a single one.
func memberIDs(value any) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	members, ok := value.([]any)
	if !ok {
		members = []any{value}
	}
	ids := make([]string, 0, len(members))
	for _, member := range members {
		if object, ok := member.(Object); ok {
			member = object["value"]
		}
		id, err := text("members.value", member)
		if err != nil {
			return nil, err
		}
		if id = strings.ToLower(id); id == "" {
			return nil, InvalidValue("Each member must have a `value`.")
		}
		ids = append(ids, id)
	}

	return distinct(ids), nil
}

func distinct(ids []string) []string {
	seen := map[string]bool{}

	return slices.DeleteFunc(ids, func(id string) bool {
		again := seen[id]
		seen[id] = true

		return again
	})
}
