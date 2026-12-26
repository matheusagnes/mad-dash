package lineage_test

import (
	"fmt"
	"slices"
	"testing"

	"app/engine/lineage"
)

var limits = lineage.Limits{Depth: 8, Nodes: 400, Overview: 800}

func ref(kind lineage.Type, key string) lineage.Ref {
	return lineage.Ref{ID: lineage.ID(kind, key), Type: kind, ULID: &key, Name: key}
}

// shop is a table read by a model, with two widgets on a dashboard that somebody receives.
func shop() *lineage.Graph {
	g := &lineage.Graph{}
	for _, one := range []lineage.Ref{
		ref(lineage.Source, "s"), ref(lineage.Table, "t"), ref(lineage.Dataset, "m"), ref(lineage.Field, "f"),
		ref(lineage.Widget, "w1"), ref(lineage.Widget, "w2"), ref(lineage.Dashboard, "d"), ref(lineage.Subscription, "r"),
	} {
		g.Add(one)
	}
	g.Link("datasource:s", "table:t", lineage.Defines, lineage.Certain)
	g.Link("table:t", "dataset:m", lineage.Reads, lineage.Certain)
	g.Link("dataset:m", "field:f", lineage.Defines, lineage.Certain)
	g.Link("field:f", "widget:w1", lineage.UsesField, lineage.Certain)
	g.Link("dataset:m", "widget:w1", lineage.Reads, lineage.Certain)
	g.Link("dataset:m", "widget:w2", lineage.Reads, lineage.Certain)
	g.Place("widget:w1", "dashboard:d", lineage.Draft)
	g.Place("widget:w1", "dashboard:d", lineage.Published)
	g.Link("dashboard:d", "subscription:r", lineage.Distributes, lineage.Certain)

	return g
}

func ids(part lineage.Part) []string {
	var ids []string
	for _, node := range part.Nodes {
		ids = append(ids, node.ID)
	}

	return ids
}

func TestAroundANode(t *testing.T) {
	g := shop()
	all := g.Around("dataset:m", limits, lineage.Upstream, lineage.Downstream)
	want := []string{"table:t", "datasource:s", "field:f", "widget:w1", "widget:w2", "dashboard:d", "subscription:r", "dataset:m"}
	if !slices.Equal(ids(all.Part), want) || len(all.Edges) != 9 || all.Truncated || all.Counts != (lineage.Counts{Upstream: 2, Downstream: 5}) {
		t.Errorf("got %v, %d edges, truncated %v, %+v", ids(all.Part), len(all.Edges), all.Truncated, all.Counts)
	}
	if up := g.Around("dataset:m", limits, lineage.Upstream); len(up.Nodes) != 3 || up.Counts.Downstream != 0 {
		t.Errorf("up: %v", ids(up.Part))
	}

	for depth, truncated := range map[int]bool{1: true, 2: true, 3: false} {
		near := limits
		near.Depth = depth
		if got := g.Around("dataset:m", near, lineage.Downstream).Truncated; got != truncated {
			t.Errorf("at %d steps, truncated is %v", depth, got)
		}
	}
	for nodes, truncated := range map[int]bool{4: true, 5: false} {
		few := limits
		few.Nodes = nodes
		if got := g.Around("dataset:m", few, lineage.Downstream); got.Truncated != truncated || len(got.Nodes) != nodes+1 {
			t.Errorf("with %d nodes: %v, truncated %v", nodes, ids(got.Part), got.Truncated)
		}
	}
	g.Incomplete = true
	if !g.Around("dataset:m", limits, lineage.Downstream).Truncated || !g.Overview(limits).Truncated || !g.Impact("dataset:m", limits).Truncated {
		t.Error("something is missing and it is not said")
	}
}

func TestALineNeedsBothOfItsEnds(t *testing.T) {
	g := shop()
	g.Link("dataset:m", "widget:hidden", lineage.Reads, lineage.Certain)
	g.Link("dataset:hidden", "widget:w1", lineage.Reads, lineage.Certain)
	for _, edge := range g.Overview(limits).Edges {
		if edge.From == "dataset:hidden" || edge.To == "widget:hidden" {
			t.Errorf("got %+v", edge)
		}
	}
	if counts := g.Dependents(lineage.Dataset, limits); len(counts) != 1 || counts["m"] != 4 {
		t.Errorf("the counts are %v", counts)
	}
}

func TestTheOverviewKeepsTheFirstLayers(t *testing.T) {
	few := limits
	few.Overview = 4
	part := shop().Overview(few)
	if want := []string{"datasource:s", "table:t", "dataset:m", "field:f"}; !slices.Equal(ids(*part), want) || !part.Truncated || len(part.Edges) != 3 {
		t.Errorf("got %v and %d edges, truncated %v", ids(*part), len(part.Edges), part.Truncated)
	}
	if part := shop().Overview(limits); part.Truncated || len(part.Nodes) != 8 {
		t.Errorf("got %v, truncated %v", ids(*part), part.Truncated)
	}
}

func TestImpactListsTheFirstOfEachType(t *testing.T) {
	g := shop()
	for i := range 30 {
		alert := ref(lineage.Alert, fmt.Sprint(i))
		g.Add(alert)
		g.Link("widget:w2", alert.ID, lineage.Distributes, lineage.Certain)
	}
	impact := g.Impact("table:t", limits)
	var got []string
	for _, group := range impact.Groups {
		got = append(got, fmt.Sprintf("%s %d %d %v", group.Type, group.Count, len(group.Items), group.Truncated))
	}
	want := []string{"widget 2 2 false", "dashboard 1 1 false", "subscription 1 1 false", "alert 30 25 true", "dataset 1 1 false"}
	if !slices.Equal(got, want) || impact.Total != 35 || impact.Truncated {
		t.Errorf("got %q, %d in all", got, impact.Total)
	}
	if users := g.Users("field:f", lineage.Widget); len(users) != 1 || users[0].ID != "widget:w1" {
		t.Errorf("the field is used by %v", users)
	}
}
