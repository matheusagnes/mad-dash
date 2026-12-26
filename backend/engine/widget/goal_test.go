package widget

import (
	"testing"

	"app/engine/sqlgen"
)

func TestACardMayNameAGoalOfTheOrganization(t *testing.T) {
	m := &sqlgen.Model{}
	spec := &Spec{Kind: Model, Query: &sqlgen.Question{Metrics: []string{"revenue"}}, Goal: &Goal{Set: "01mc79hv20dmwkwf8hnnq2v1eb", Unit: "month"}}
	if question, err := spec.Question(m); err != nil || len(question.Filters) != 0 {
		t.Errorf("got %+v, %v", question, err)
	}
	spec.Query.Dimensions = []sqlgen.Dimension{{Field: "region"}}
	if _, err := spec.Question(m); err == nil {
		t.Error("a goal was accepted next to groups")
	}
	spec.Query.Dimensions, spec.Goal = nil, &Goal{Field: "region", From: "2027-01-01", To: "2027-01-31", Target: 1}
	if _, err := spec.Question(m); err == nil {
		t.Error("a period was accepted without a date field")
	}
}
