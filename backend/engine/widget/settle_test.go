package widget

import (
	"slices"
	"testing"
)

func TestTheNumbersOfOtherCards(t *testing.T) {
	const known, unknown = "01mc79hv20dmwkwf8hnnq2v1ea", "01mc79hv20dmwkwf8hnnq2v1eb"
	style := Style{
		Goals:      []GoalLine{{Card: known, Label: "Known"}, {Card: unknown}, {Value: new(3.0)}},
		Zones:      []Zone{{Card: known, Tone: Negative}, {Share: new(1.0), Tone: Positive}},
		Conditions: []Condition{{Col: "a", Kind: RuleCondition, Op: "<", Card: known, Tone: Negative}, {Col: "a", Kind: BarCondition}},
	}
	if cards := style.Limits(); !slices.Equal(cards, []string{known, unknown}) {
		t.Fatal(cards)
	}
	was := style
	if left := style.Settle(map[string]float64{known: 7}); left != 1 {
		t.Error(left, "were left out")
	}
	if len(style.Goals) != 2 || *style.Goals[0].Value != 7 || style.Goals[0].Card != "" || *style.Zones[0].UpTo != 7 || style.Conditions[0].Value != 7.0 {
		t.Errorf("%+v", style)
	}
	if was.Goals[0].Card != known || was.Zones[0].Card != known || was.Conditions[0].Card != known {
		t.Error("the card that is kept changed too")
	}

	// The next band and the next rule would say something else in the place of the one that is not known.
	style = was
	style.Conditions = append(slices.Clone(was.Conditions), Condition{Col: "a", Kind: RuleCondition, Op: ">=", Value: 0.0, Tone: Warning}, Condition{Col: "b", Kind: RuleCondition, Op: ">", Value: 0.0, Tone: Warning})
	if left := style.Settle(nil); left != 4 || len(style.Goals) != 1 || style.Zones != nil || len(style.Conditions) != 2 || style.Conditions[1].Col != "b" {
		t.Errorf("%d left out of %+v", left, style)
	}
	none := Style{Zones: []Zone{{UpTo: new(1.0), Tone: Positive}}}
	if left := none.Settle(nil); left != 0 || len(none.Zones) != 1 {
		t.Errorf("%d left out of %+v", left, none)
	}
}
