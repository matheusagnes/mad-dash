// Package lineage answers what a piece of content is made of, and what is made of it.
package lineage

import (
	"net/http"

	"go.laravel.com/web"

	"app/api"
	"app/engine/lineage"
	"app/input"
	"app/services"
)

// Show is the neighborhood of a node.
func Show(r *web.Request) *web.Response {
	data, err := read(r, nodeID,
		input.F("direction", "sometimes", input.In("upstream", "downstream", "both")),
		input.F("depth", "sometimes|integer|between:1,12"),
	)
	if err != nil {
		return web.Fail(err)
	}
	graph, id, err := at(r, data)
	if err != nil {
		return web.Fail(err)
	}
	limits := services.From(r).Settings.Lineage
	if depth := data.IntOrNil("depth"); depth != nil {
		limits.Depth = min(int(*depth), limits.Depth)
	}
	directions := []lineage.Direction{lineage.Upstream, lineage.Downstream}
	if one := data.String("direction"); one == "upstream" || one == "downstream" {
		directions = []lineage.Direction{lineage.Direction(one)}
	}
	found := graph.Around(id, limits, directions...)

	return api.WithMeta(found, sizeOf(&found.Part))
}

// Impact is everything that changes with a node.
func Impact(r *web.Request) *web.Response {
	data, err := read(r, nodeID)
	if err != nil {
		return web.Fail(err)
	}
	graph, id, err := at(r, data)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(graph.Impact(id, services.From(r).Settings.Lineage))
}

// Counts is how many things depend on each one of a list.
func Counts(r *web.Request) *web.Response {
	data, err := read(r, input.F("type", "required|string", input.In("dataset", "widget", "dashboard", "datasource")))
	if err != nil {
		return web.Fail(err)
	}
	graph, err := build(r)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(graph.Dependents(lineage.Type(data.String("type")), services.From(r).Settings.Lineage))
}

// Overview is the whole organization, as far as the member may know of it.
func Overview(r *web.Request) *web.Response {
	graph, err := build(r)
	if err != nil {
		return web.Fail(err)
	}
	part := graph.Overview(services.From(r).Settings.Lineage)

	return api.WithMeta(part, sizeOf(part))
}

// Usage names the widgets that use each field and each metric of a model, for who is about
// to change it.
func Usage(r *web.Request) *web.Response {
	graph, err := build(r)
	if err != nil {
		return web.Fail(err)
	}
	id := lineage.ID(lineage.Dataset, r.PathValue("ulid"))
	if !graph.Has(id) {
		return web.Fail(notFound())
	}
	limits := services.From(r).Settings.Lineage
	each := func(kind lineage.Type) map[string][]lineage.Ref {
		used := map[string][]lineage.Ref{}
		for _, part := range graph.Users(id, kind) {
			name := part.Meta["ref"].(string)
			used[name] = users(graph, r.PathValue("ulid"), kind, name, limits)
		}

		return used
	}

	return api.OK(map[string]any{"fields": each(lineage.Field), "metrics": each(lineage.Metric), "segments": each(lineage.Segment)})
}

var nodeID = input.F("node", "required|string|max:240")

func read(r *web.Request, fields ...input.Field) (input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, err
	}

	return data.Validate(r, fields...)
}

// at finds a node. One that the member may not know of is not in their graph.
func at(r *web.Request, data input.Data) (*lineage.Graph, string, error) {
	graph, err := build(r)
	if err != nil {
		return nil, "", err
	}
	id := data.String("node")
	if !graph.Has(id) {
		return nil, "", notFound()
	}

	return graph, id, nil
}

func notFound() error {
	return api.Fail(http.StatusNotFound, api.ResourceNotFound, "Not found.")
}

func sizeOf(part *lineage.Part) map[string]int {
	return map[string]int{"nodes": len(part.Nodes), "edges": len(part.Edges)}
}
