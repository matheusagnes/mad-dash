// Package lineage tells what the content of an organization is made of: which tables a
// model reads, which charts a model feeds, and who receives them.
package lineage

import "slices"

type (
	Type       string
	Layer      string
	Kind       string
	Confidence string
	Origin     string
	Direction  string
)

const (
	Source       Type = "datasource"
	Table        Type = "table"
	Dataset      Type = "dataset"
	Field        Type = "field"
	Metric       Type = "metric"
	Segment      Type = "segment"
	Widget       Type = "widget"
	Dashboard    Type = "dashboard"
	Subscription Type = "subscription"
	Alert        Type = "alert"
	Outlet       Type = "outlet"
	PublicLink   Type = "publicLink"
	EmbedToken   Type = "embedToken"
	Share        Type = "share"

	Sources      Layer = "source"
	Models       Layer = "model"
	Visuals      Layer = "visual"
	Distribution Layer = "distribution"

	Reads       Kind = "reads"
	Defines     Kind = "defines"
	UsesField   Kind = "usesField"
	UsesMetric  Kind = "usesMetric"
	UsesSegment Kind = "usesSegment"
	Places      Kind = "places"
	Distributes Kind = "distributes"

	Certain  Confidence = "certain"
	Inferred Confidence = "inferred" // from SQL that somebody wrote

	Draft     Origin = "draft"
	Published Origin = "published"

	Upstream   Direction = "upstream"
	Downstream Direction = "downstream"
)

var layers = map[Type]Layer{
	Source: Sources, Table: Sources,
	Dataset: Models, Field: Models, Metric: Models, Segment: Models,
	Widget: Visuals, Dashboard: Visuals,
	Subscription: Distribution, Alert: Distribution, Outlet: Distribution, PublicLink: Distribution, EmbedToken: Distribution, Share: Distribution,
}

// Ref names one thing.
type Ref struct {
	ID   string         `json:"id"` // its type and a key, such as dataset:01J9
	Type Type           `json:"type"`
	ULID *string        `json:"ulid"`
	Name string         `json:"name"`
	Href string         `json:"href"` // in the studio
	Meta map[string]any `json:"meta"`
}

type Node struct {
	Ref
	Layer Layer `json:"layer"`
}

// Edge says that To is made of From.
type Edge struct {
	From       string     `json:"from"`
	To         string     `json:"to"`
	Kind       Kind       `json:"kind"`
	Confidence Confidence `json:"confidence"`
	Origin     *Origin    `json:"origin"` // of what a dashboard places
}

// Graph has only what its reader may know of: nothing here hides anything. Its zero value
// is empty.
type Graph struct {
	// Incomplete says that something was left out for being too much, or unreadable.
	Incomplete bool

	nodes []Node
	edges []Edge
	at    map[string]int // in nodes
	known map[link]bool
	next  map[Direction]map[string][]string
}

type link struct {
	from, to string
	kind     Kind
	origin   Origin
}

func ID(kind Type, key string) string { return string(kind) + ":" + key }

// Add puts a node in the graph, unless it is already there.
func (g *Graph) Add(ref Ref) {
	if g.Has(ref.ID) {
		return
	}
	if g.at == nil {
		g.at = map[string]int{}
	}
	g.at[ref.ID] = len(g.nodes)
	g.nodes = append(g.nodes, Node{ref, layers[ref.Type]})
}

func (g *Graph) Has(id string) bool {
	_, ok := g.at[id]

	return ok
}

// Link joins two nodes. It does nothing when one of them is not in the graph: a line to
// something that is not shown would tell that it exists.
func (g *Graph) Link(from, to string, kind Kind, confidence Confidence) {
	g.link(from, to, kind, confidence, "")
}

// Place says that a dashboard shows a widget, in its draft or to everybody.
func (g *Graph) Place(widget, dashboard string, origin Origin) {
	g.link(widget, dashboard, Places, Certain, origin)
}

func (g *Graph) link(from, to string, kind Kind, confidence Confidence, origin Origin) {
	key := link{from, to, kind, origin}
	if !g.Has(from) || !g.Has(to) || g.known[key] {
		return
	}
	if g.known == nil {
		g.known = map[link]bool{}
		g.next = map[Direction]map[string][]string{Upstream: {}, Downstream: {}}
	}
	g.known[key] = true
	edge := Edge{From: from, To: to, Kind: kind, Confidence: confidence}
	if origin != "" {
		edge.Origin = &origin
	}
	g.edges = append(g.edges, edge)
	g.next[Downstream][from] = append(g.next[Downstream][from], to)
	g.next[Upstream][to] = append(g.next[Upstream][to], from)
}

// Limits keep an answer readable. The one that stops at them says so.
type Limits struct {
	Objects  int // of each kind, that are read
	Depth    int
	Nodes    int // around one of them
	Overview int // nodes of the whole organization
}

type Part struct {
	Nodes     []Node `json:"nodes"`
	Edges     []Edge `json:"edges"`
	Truncated bool   `json:"truncated"`
}

type Neighborhood struct {
	Root Ref `json:"root"`
	Part
	Depth  int    `json:"depth"`
	Counts Counts `json:"counts"`
}

type Counts struct {
	Upstream   int `json:"upstream"`
	Downstream int `json:"downstream"`
}

// Around is what a node is made of and what is made of it. The node has to be in the graph.
func (g *Graph) Around(id string, limits Limits, directions ...Direction) *Neighborhood {
	found := &Neighborhood{Root: g.node(id).Ref, Depth: limits.Depth}
	found.Truncated = g.Incomplete
	var ids []string
	for _, direction := range directions {
		walked, stopped := g.walk(id, direction, limits)
		found.Truncated = found.Truncated || stopped
		if direction == Upstream {
			found.Counts.Upstream = len(walked)
		} else {
			found.Counts.Downstream = len(walked)
		}
		ids = append(ids, walked...)
	}
	found.Nodes, found.Edges = g.only(append(ids, id))

	return found
}

// Overview is the whole graph. When there is too much, the first layers go whole.
func (g *Graph) Overview(limits Limits) *Part {
	var ids []string
	for _, layer := range []Layer{Sources, Models, Visuals, Distribution} {
		for i := range g.nodes {
			if g.nodes[i].Layer == layer {
				ids = append(ids, g.nodes[i].ID)
			}
		}
	}
	part := &Part{Truncated: g.Incomplete || len(ids) > limits.Overview}
	part.Nodes, part.Edges = g.only(ids[:min(len(ids), limits.Overview)])

	return part
}

type Impact struct {
	Node      Ref     `json:"node"`
	Total     int     `json:"total"`
	Groups    []Group `json:"groups"`
	Truncated bool    `json:"truncated"`
}

type Group struct {
	Type      Type  `json:"type"`
	Count     int   `json:"count"`
	Items     []Ref `json:"items"` // the first ones
	Truncated bool  `json:"truncated"`
}

// The tables, fields, metrics and segments are left out: they are parts of the others.
var affected = []Type{Widget, Dashboard, Subscription, Alert, Outlet, PublicLink, EmbedToken, Share, Dataset, Source}

// Impact is what changes when the node does. The node has to be in the graph.
func (g *Graph) Impact(id string, limits Limits) *Impact {
	const listed = 25

	ids, stopped := g.walk(id, Downstream, limits)
	impact := &Impact{Node: g.node(id).Ref, Groups: []Group{}, Truncated: g.Incomplete || stopped}
	for _, kind := range affected {
		group := Group{Type: kind}
		for _, id := range ids {
			if node := g.node(id); node.Type == kind {
				group.Items = append(group.Items, node.Ref)
			}
		}
		if group.Count = len(group.Items); group.Count == 0 {
			continue
		}
		if group.Count > listed {
			group.Items, group.Truncated = group.Items[:listed], true
		}
		impact.Total += group.Count
		impact.Groups = append(impact.Groups, group)
	}

	return impact
}

// Dependents counts what each node of a type changes, by ULID.
func (g *Graph) Dependents(kind Type, limits Limits) map[string]int {
	counts := map[string]int{}
	for i := range g.nodes {
		if g.nodes[i].Type == kind && g.nodes[i].ULID != nil {
			counts[*g.nodes[i].ULID] = g.Impact(g.nodes[i].ID, limits).Total
		}
	}

	return counts
}

// Users are the nodes of a type that use this one directly.
func (g *Graph) Users(id string, kind Type) []Ref {
	users := []Ref{}
	for _, next := range g.next[Downstream][id] {
		if node := g.node(next); node.Type == kind {
			users = append(users, node.Ref)
		}
	}

	return users
}

// Reached are the nodes of the types that change with this one, also through others.
func (g *Graph) Reached(id string, limits Limits, kinds ...Type) []Ref {
	reached := []Ref{}
	ids, _ := g.walk(id, Downstream, limits)
	for _, id := range ids {
		if node := g.node(id); slices.Contains(kinds, node.Type) {
			reached = append(reached, node.Ref)
		}
	}

	return reached
}

func (g *Graph) node(id string) *Node { return &g.nodes[g.at[id]] }

// walk goes to the nearest nodes first. It tells when there was more to see.
func (g *Graph) walk(from string, direction Direction, limits Limits) (ids []string, stopped bool) {
	seen := map[string]bool{from: true}
	level := []string{from}
	for depth := 0; len(level) > 0; depth++ {
		var following []string
		for _, id := range level {
			for _, next := range g.next[direction][id] {
				if seen[next] {
					continue
				}
				if depth == limits.Depth || len(ids) == limits.Nodes {
					return ids, true
				}
				seen[next] = true
				ids, following = append(ids, next), append(following, next)
			}
		}
		level = following
	}

	return ids, false
}

// only gives the nodes, each of them once, and the edges between them.
func (g *Graph) only(ids []string) ([]Node, []Edge) {
	nodes, edges := []Node{}, []Edge{}
	chosen := map[string]bool{}
	for _, id := range ids {
		if !chosen[id] {
			chosen[id] = true
			nodes = append(nodes, *g.node(id))
		}
	}
	for _, edge := range g.edges {
		if chosen[edge.From] && chosen[edge.To] {
			edges = append(edges, edge)
		}
	}

	return nodes, slices.Clip(edges)
}
