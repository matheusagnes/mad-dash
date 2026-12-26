package widget

import (
	"math"
	"slices"
	"strings"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/sqlgen"
	"app/engine/target"
)

// ParseGoal reads {field, from, to, target, kind?} or {set, unit}.
func ParseGoal(value any) (*Goal, error) {
	r := &reader{}
	n := node{r: r, value: value}
	object, _ := value.(*ordered.Map)
	if n.at("set").given() {
		goal := &Goal{Set: n.at("set").text(""), Unit: n.at("unit").text("")}
		if object == nil || object.Len() != 2 || r.err != nil || !ulid.MatchString(goal.Set) || !slices.Contains(target.Units, goal.Unit) {
			return nil, badGoal("A goal of the organization needs its ULID and one unit: year, month or day.")
		}

		return goal, nil
	}
	goal := &Goal{
		Kind:  target.Kind(n.at("kind").text("")),
		Field: n.at("field").text(""),
		From:  n.at("from").text(""),
		To:    n.at("to").text(""),
	}
	if size := n.at("target").number(); size != nil {
		goal.Target = *size
	}
	fields := 4
	if n.at("kind").given() {
		fields++
	}
	_, err := days(goal.From, goal.To)
	if object == nil || object.Len() != fields || goal.Kind != "" && !slices.Contains(target.Kinds, goal.Kind) || r.err != nil || err != nil ||
		strings.TrimSpace(goal.Field) == "" || goal.Target <= 0 || math.IsInf(goal.Target, 0) {
		return nil, badGoal("A period goal needs a date field, valid inclusive start/end dates and a finite positive target.")
	}

	return goal, nil
}

// days gives the day after the last one of a period.
func days(from, to string) (string, error) {
	if _, err := time.Parse(time.DateOnly, from); err != nil {
		return "", err
	}
	last, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return "", err
	}
	// The day after the end of the calendar has five digits in its year.
	if to < from || to >= "9999-12-31" {
		return "", badGoal("The period is not valid.")
	}

	return last.AddDate(0, 0, 1).Format(time.DateOnly), nil
}

// Question is what the widget asks the model, with the period of its goal. The end is
// the midnight after the last day, so that nothing of that day is left out.
func (s *Spec) Question(m *sqlgen.Model) (sqlgen.Question, error) {
	question := *s.Query
	if s.Goal == nil {
		return question, nil
	}
	if s.Goal.Set == "" && !isDate(m, s.Goal.Field) {
		return question, badGoal("Choose a date or datetime field from this model.")
	}
	if len(question.Dimensions) > 0 || len(question.Metrics) != 1 || question.HasSteps() {
		return question, badGoal("A period goal needs one metric and no grouping.")
	}
	if s.Goal.Set != "" {
		return question, nil // the field and the dates are in the goal, which is read before drawing
	}
	after, err := days(s.Goal.From, s.Goal.To)
	question.Filters = append(slices.Clone(question.Filters),
		model.Filter{Field: s.Goal.Field, Op: ">=", Value: s.Goal.From},
		model.Filter{Field: s.Goal.Field, Op: "<", Value: after})

	return question, err
}

func badGoal(message string) error {
	return failure.New(failure.InvalidWidget, message, failure.Details("field", "goal", "reason", "period_goal_invalid"))
}
