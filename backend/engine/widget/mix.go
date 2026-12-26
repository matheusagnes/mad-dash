package widget

import (
	"errors"
	"regexp"
	"slices"

	"app/engine/expr"
	"app/engine/failure"
)

// maxCards is how many other widgets a number may be made with. Each one is a question.
const maxCards = 10

var ingredient = regexp.MustCompile(`\A[a-z_][a-z0-9_]{0,62}\z`)

func (n node) mix() *Mix {
	if !n.object("must be an object.") {
		return nil
	}
	mix := &Mix{
		Formula: n.at("formula").text("must be a formula."), Label: n.at("label").words(), Format: n.at("format").format(), Cards: map[string]string{},
	}
	cards := n.at("cards")
	if !cards.isObject() {
		cards.refuse("must be an object with the widget of each name.")
	}
	names := cards.entries()
	if len(names) == 0 || len(names) > maxCards {
		cards.refuse("must have from 1 to 10 widgets.")
	}
	for _, name := range names {
		card := cards.at(name)
		mix.Cards[name] = card.text("must be a widget.")
		if !ingredient.MatchString(name) {
			card.refuse("must have a name with lower case letters, digits and _.")
		}
		if !ulid.MatchString(mix.Cards[name]) {
			card.refuse("must be a widget.")
		}
	}
	if mix.Formula == "" {
		n.at("formula").refuse("is required.")
	}

	return mix
}

// checkMix refuses a formula that cannot be worked out with what the card has.
func (s *Spec) checkMix(at node) {
	mix := s.Display.Style.Mix
	if mix == nil || mix.Formula == "" {
		return
	}
	if s.Display.Type != KPIs {
		at.fail("Only a number is made with the ones of other widgets.", "reason", "mix_needs_number")
	}
	if len(s.Display.Style.Goals) > 0 {
		at.fail("A number that is made with the ones of other widgets has no goals.", "reason", "mix_has_no_goals")
	}
	formula := at.at("formula")
	tree, err := expr.ParseMetric(mix.Formula)
	if err != nil {
		if refused, ok := errors.AsType[*failure.Error](err); ok {
			at.r.keep(refused)
		}

		return
	}
	names, totals := expr.Metrics(tree)
	if len(totals) > 0 {
		formula.refuse("cannot have total(…): it has one number of each widget.")
	}
	for name := range mix.Cards {
		if !slices.Contains(names, name) {
			at.at("cards").at(name).refuse("is not in the formula.")
		}
		if s.Kind == Model && slices.Contains(s.Query.Metrics, name) {
			at.at("cards").at(name).refuse("has the name of a metric of the card.")
		}
	}
	if s.Kind != Model || s.Query.HasSteps() || s.Query.IsWritten() {
		return // its columns are only known when it runs
	}
	for _, name := range names {
		if mix.Cards[name] == "" && !slices.Contains(s.Query.Metrics, name) {
			formula.fail("The formula has "+name+", which is no metric of the card and no other widget.", "reason", "mix_unknown_name", "name", name)
		}
	}
}
