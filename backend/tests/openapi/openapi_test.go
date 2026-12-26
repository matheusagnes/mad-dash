// Package openapi makes the description of the public API out of the source, and fails when the
// one in the repository is not the same. To write it again:
//
//	go test ./tests/openapi -update
package openapi_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"flag"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/web"

	"app/access"
	"app/models"
	"app/openapi"
	"app/tests"
)

var update = flag.Bool("update", false, "write the description again")

const file = "../../openapi/openapi.json"

// inside are the routes that take a key and are still not for others: they give what only the
// screens of the studio read, so they change with them.
var inside = map[string]string{
	"v1.demo.reset": "only the public demonstration has it",
	"v1.ai.chat":    "a stream with the protocol of the chat of the studio",
}

// TestTheDescriptionIsTheOneOfTheSource fails when a route that a key may call is new or
// different, until the description is written again.
func TestTheDescriptionIsTheOneOfTheSource(t *testing.T) {
	made := describe(t)
	if *update {
		if err := os.WriteFile(file, made, 0o644); err != nil {
			t.Fatal(err)
		}

		return
	}
	if string(made) == string(openapi.Document) {
		return
	}
	now, before := strings.Split(string(made), "\n"), strings.Split(string(openapi.Document), "\n")
	line := 0
	for line < min(len(now), len(before)) && now[line] == before[line] {
		line++
	}
	t.Errorf("openapi/openapi.json is not the one of the source, from line %d: write it again with go test ./tests/openapi -update\nnow:\n%s",
		line+1, strings.Join(now[line:min(len(now), line+20)], "\n"))
}

func describe(t *testing.T) []byte {
	t.Helper()
	described := load(t)
	types := &components{map[string]schema{}, map[string]string{}}
	paths := map[string]map[string]any{}
	client := tests.New(t, nil)
	owner := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	reader := client.WithToken(tests.Join(t, client, "leo@example.com", models.Viewer, &owner.Organization).Token)
	count := 0
	for _, route := range tests.Routes(t) {
		if !isPublic(route) {
			continue
		}
		if _, internal := inside[route.Name]; internal {
			continue
		}
		o := described.operation(route.Handler)
		if o == nil {
			t.Errorf("%s: the source has no %s", route.Name, route.Handler)

			continue
		}
		for _, method := range route.Methods {
			if method == http.MethodHead || method == http.MethodOptions {
				continue
			}
			if paths[route.URI] == nil {
				paths[route.URI] = map[string]any{}
			}
			count++
			paths[route.URI][strings.ToLower(method)] = o.describe(t, types, route, method, minimum(reader, route, method))
		}
	}
	if count < 150 {
		t.Fatalf("only %d operations", count)
	}
	schemas := map[string]schema{"Error": errorSchema}
	for name, one := range types.schemas {
		schemas[name] = one
	}
	written, err := json.Marshal(map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title": "mad-dash", "version": "1",
			"description": "Dashboards, models and data sources of an organization. Every request has an API key, " +
				"which an administrator makes in Settings › Integrations. x-scope is what a key with limits needs, and x-role " +
				"the smallest role that may do it.",
			"license": map[string]any{"name": "AGPL-3.0-or-later", "identifier": "AGPL-3.0-or-later"},
		},
		"servers":  []any{map[string]any{"url": "/", "description": "The address where mad-dash is installed."}},
		"security": []any{map[string]any{"key": []string{}}},
		"paths":    paths,
		"components": map[string]any{
			"securitySchemes": map[string]any{"key": map[string]any{"type": "http", "scheme": "bearer", "description": "An API key: mdkey_…"}},
			"schemas":         schemas,
		},
	}, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		t.Fatal(err)
	}

	return append(written, '\n')
}

var errorSchema = schema{
	"type": "object", "required": []string{"error"},
	"properties": schema{"error": schema{
		"type": "object", "required": []string{"code", "message"},
		"properties": schema{
			"code":    schema{"type": "string", "description": "What to look at in a program. docs/api-errors.md has them all."},
			"message": schema{"type": "string"},
			"details": schema{"description": "What is wrong in each field, or more about the code."},
		},
	}},
}

// isPublic is about what a key may call: what is behind a token and is not for people only.
func isPublic(route web.Route) bool {
	if !strings.HasPrefix(route.URI, "/api/v1/") {
		return false
	}
	has := func(name string) bool {
		return slices.ContainsFunc(route.Middleware, func(one string) bool { return strings.Contains(one, name) })
	}

	return !has("access.Person") && (has("access.Organization") || has("access.Active") || route.Name == "v1.auth.me")
}

var (
	placeholder = regexp.MustCompile(`\{([^}]+)\}`)
	needs       = regexp.MustCompile(`"requiredRole":"(\w+)"`)
)

// minimum asks as somebody who only reads, and is told which role is missing.
func minimum(reader *laraveltest.Client, route web.Route, method string) string {
	request, _ := http.NewRequest(method, placeholder.ReplaceAllString(route.URI, "01hzzzzzzzzzzzzzzzzzzzzzzz"), nil)
	if found := needs.FindStringSubmatch(reader.Do(request).Body); found != nil {
		return found[1]
	}

	return string(models.Viewer)
}

func (o *operation) describe(t *testing.T, types *components, route web.Route, method, role string) map[string]any {
	t.Helper()
	name := strings.TrimPrefix(route.Name, "v1.")
	found := map[string]any{
		"operationId": operationID(name), "summary": summary(name), "tags": []string{strings.SplitN(name, ".", 2)[0]}, "x-role": role,
	}
	if o.comment != "" {
		found["description"] = strings.TrimSpace(strings.ReplaceAll(o.comment, "\n", " "))
	}
	if scope := access.ScopeOf(route.Name, method); scope != "" {
		found["x-scope"] = scope
	}
	parameters := []any{}
	for _, part := range placeholder.FindAllStringSubmatch(route.URI, -1) {
		kind := "string"
		if slices.Contains(o.integers, part[1]) {
			kind = "integer"
		}
		parameters = append(parameters, map[string]any{"name": part[1], "in": "path", "required": true, "schema": schema{"type": kind}})
	}
	answers, first := o.responses(types)
	if len(o.answers) == 0 {
		t.Errorf("%s: nothing says what %s answers with", route.Name, route.Handler)
	}
	for _, name := range o.dynamic {
		t.Errorf("%s: a field whose name is only known while the server runs: %s", route.Name, name)
	}
	switch {
	case method == http.MethodGet || method == http.MethodDelete:
		read := body(o.fields, nil)
		for name, one := range read["properties"].(schema) {
			o.queries = append(o.queries, "") // sorted below
			parameters = append(parameters, map[string]any{"name": name, "in": "query", "schema": one})
		}
		for _, name := range o.queries {
			isThere := slices.ContainsFunc(parameters, func(p any) bool { return p.(map[string]any)["name"] == name })
			if name != "" && !isThere {
				parameters = append(parameters, map[string]any{"name": name, "in": "query", "schema": schema{"type": "string"}})
			}
		}
	case len(o.fields) > 0:
		kind := "application/json"
		if slices.ContainsFunc(o.fields, func(f field) bool { return f.rule("file") != nil }) {
			kind = "multipart/form-data"
		}
		like, _ := first["properties"].(schema)
		sent := body(o.fields, like)
		_, needed := sent["required"]
		found["requestBody"] = map[string]any{"required": needed, "content": map[string]any{kind: map[string]any{"schema": sent}}}
	}
	slices.SortStableFunc(parameters, func(a, b any) int {
		x, y := a.(map[string]any), b.(map[string]any)
		if x["in"] == "path" || y["in"] == "path" {
			return strings.Compare(x["in"].(string), y["in"].(string)) // the path first, as it is
		}

		return strings.Compare(x["name"].(string), y["name"].(string))
	})
	if len(parameters) > 0 {
		found["parameters"] = parameters
	}
	answers["default"] = map[string]any{
		"description": "What went wrong.",
		"content":     map[string]any{"application/json": map[string]any{"schema": schema{"$ref": "#/components/schemas/Error"}}},
	}
	found["responses"] = answers

	return found
}

// responses also gives the object of the first answer, whose fields say what is in the ones
// that are sent.
func (o *operation) responses(types *components) (map[string]any, schema) {
	byStatus, all, first := map[string]any{}, map[string][]any{}, schema{}
	for _, a := range o.answers {
		status := strconv.Itoa(a.status)
		if a.status == http.StatusNoContent {
			byStatus[status] = map[string]any{"description": "Done."}

			continue
		}
		if a.file {
			byStatus[status] = map[string]any{
				"description": "The file.", "content": map[string]any{"*/*": map[string]any{"schema": schema{"type": "string", "format": "binary"}}},
			}

			continue
		}
		envelope := schema{"type": "object", "required": []string{"data"}, "properties": schema{"data": types.of(a.data)}}
		if a.page {
			envelope["properties"].(schema)["meta"] = pageSchema
			envelope["required"] = []string{"data", "meta"}
		} else if a.meta != nil {
			envelope["properties"].(schema)["meta"] = types.of(a.meta)
		}
		if len(first) == 0 {
			first = types.resolve(types.of(a.data))
		}
		if !slices.ContainsFunc(all[status], func(one any) bool { return same(one, envelope) }) {
			all[status] = append(all[status], envelope)
		}
	}
	for status, some := range all {
		var one any = schema{"anyOf": some}
		if len(some) == 1 {
			one = some[0]
		}
		byStatus[status] = map[string]any{"description": "The answer.", "content": map[string]any{"application/json": map[string]any{"schema": one}}}
	}

	return byStatus, first
}

func (c *components) resolve(s schema) schema {
	if reference, ok := s["$ref"].(string); ok {
		return c.schemas[strings.TrimPrefix(reference, "#/components/schemas/")]
	}

	return s
}

func same(a, b any) bool {
	x, _ := json.Marshal(a, json.Deterministic(true))
	y, _ := json.Marshal(b, json.Deterministic(true))

	return string(x) == string(y)
}

var pageSchema = schema{
	"type": "object", "required": []string{"page", "perPage", "total"},
	"properties": schema{"page": schema{"type": "integer"}, "perPage": schema{"type": "integer"}, "total": schema{"type": "integer"}},
}

// operationID is dashboardsPublicLinkStore for dashboards.public-link.store.
func operationID(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '.' || r == '-' })
	for i := range words[1:] {
		words[i+1] = capital(words[i+1])
	}

	return strings.Join(words, "")
}

var verbs = map[string]string{"index": "List", "show": "Read", "store": "Create", "update": "Change", "destroy": "Delete"}

// summary is "Create: dashboards, public link" for dashboards.public-link.store.
func summary(name string) string {
	parts := strings.Split(strings.ReplaceAll(name, "-", " "), ".")
	last := parts[len(parts)-1]
	verb, known := verbs[last]
	if !known {
		return capital(strings.Join(parts, ", "))
	}

	return verb + ": " + strings.Join(parts[:len(parts)-1], ", ")
}
