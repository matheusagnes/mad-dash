package boards

import (
	"cmp"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"app/api"
	"app/engine/dashboard"
	"app/engine/model"
	"app/engine/sqlgen"
	"app/models"
	"app/permissions"
)

// Published tells what a version says of itself, with nothing about how its numbers are
// made. It is for who has no account.
type Published struct {
	Name        string
	Description *string
	Number      int64
	Widgets     []PublishedWidget // in the order of the layout
}

type PublishedWidget struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// Published is only for a document that is a version.
func (d *Document) Published() Published {
	published := Published{d.version.Dashboard.Name, d.version.Dashboard.Description, d.number, []PublishedWidget{}}
	for _, ulid := range d.Layout.Cards() {
		if frozen := d.version.Widgets[ulid]; frozen != nil {
			published.Widgets = append(published.Widgets, PublishedWidget{ulid, frozen.Name, frozen.Kind})
		}
	}

	return published
}

// Only leaves one card in a version, as if it had been published by itself: for who was given
// the card and not the dashboard. What is left of the filters is what the card uses. It
// returns false when the card is not there.
func (d *Document) Only(ulid string) (bool, error) {
	frozen := d.version.Widgets[ulid]
	if frozen == nil || !d.Layout.Only(ulid) {
		return false, nil
	}
	shown := d.Layout.Widgets()
	d.version.Widgets = maps.Clone(d.version.Widgets)
	maps.DeleteFunc(d.version.Widgets, func(ulid string, _ *frozenWidget) bool { return !slices.Contains(shown, ulid) })
	d.version.Dashboard = frozenBoard{Name: frozen.Name}
	reached, err := d.Reached()
	if err != nil {
		return false, err
	}
	d.Filters = slices.DeleteFunc(slices.Clone(d.Filters), func(f dashboard.Filter) bool { return !d.Holds(f.Key, reached) })
	gone := func(key string) bool {
		return !slices.ContainsFunc(d.Filters, func(f dashboard.Filter) bool { return f.Key == key })
	}
	for _, filter := range d.Filters {
		if from := filter.Source; from != nil {
			maps.DeleteFunc(from.By, func(key, _ string) bool { return gone(key) })
		}
	}
	for _, source := range d.Layout.Sources() {
		maps.DeleteFunc(source.Bindings, func(key string, _ dashboard.Binding) bool { return gone(key) })
	}
	d.Layout.Tell(func(key string) bool { return !gone(key) })
	d.single = ulid

	return true, nil
}

// Single is the ULID of the only card that Only left, and empty for a whole dashboard.
func (d *Document) Single() string { return d.single }

// Has tells whether a widget is drawn on the dashboard. Who reads a number of one in a text does
// not get the rest of it.
func (d *Document) Has(ulid string) bool { return slices.Contains(d.Layout.Cards(), ulid) }

// Sources are the ULIDs of every data source that a version reads. It is not complete when
// some widget, or some filter with options, does not say which is its own.
func (d *Document) Sources() (ulids []string, complete bool) {
	complete = len(d.Frozen()) == len(d.version.Widgets)
	for _, ulid := range d.Layout.Widgets() {
		complete = complete && d.version.Widgets[ulid] != nil
	}
	for _, frozen := range d.Frozen() {
		if frozen.Source == nil || *frozen.Source == "" {
			complete = false
		} else if !slices.Contains(ulids, *frozen.Source) {
			ulids = append(ulids, *frozen.Source)
		}
	}
	for i := range d.Filters {
		if from := d.Filters[i].Source; from != nil {
			source := d.version.Options[from.Dataset]
			complete = complete && source != ""
			if source != "" && !slices.Contains(ulids, source) {
				ulids = append(ulids, source)
			}
		}
	}

	return ulids, complete
}

// Reached is what the filters of a version can touch in each widget. It looks for nothing
// that is not in the version.
func (d *Document) Reached() (map[string]dashboard.Widget, error) {
	reached := map[string]dashboard.Widget{}
	err := d.eachCard(func(ulid string, card *Card) { reached[ulid] = card.reach() })

	return reached, err
}

// TextParams are the names of the parameters of each widget that take a text.
func (d *Document) TextParams() (map[string][]string, error) {
	names := map[string][]string{}
	err := d.eachCard(func(ulid string, card *Card) {
		add := func(name string, kind model.FieldType) {
			if kind == model.String && !slices.Contains(names[ulid], name) {
				names[ulid] = append(names[ulid], name)
			}
		}
		for _, param := range card.Spec.Params {
			add(param.Name, param.Type)
		}
		if card.Model != nil {
			for _, param := range card.Model.Definition().Params {
				add(param.Name, param.Type)
			}
		}
	})

	return names, err
}

// NotSeen is what a member hears of a card that is on a dashboard of theirs and that they may
// not see.
func NotSeen() error {
	return api.Fail(http.StatusForbidden, api.AuthForbidden, "You do not have access to this content.")
}

// ReadsOthers are the cards that read something besides their model. A filter chooses rows of
// the question, and not of what it reads.
func (d *Document) ReadsOthers() ([]string, error) {
	var names []string
	err := d.eachCard(func(_ string, card *Card) {
		if len(card.Spec.Sources()) > 0 {
			names = append(names, card.Name)
		}
	})
	slices.Sort(names)

	return names, err
}

// Unmatched are the cards with rows of a joined source that match none of the question, when
// some lock does not choose the rows of the card: those would be there for everybody.
func (d *Document) Unmatched(locks map[string]any) ([]string, error) {
	var names []string
	err := d.eachCard(func(ulid string, card *Card) {
		keeps := slices.ContainsFunc(card.Spec.Questions(), func(question sqlgen.Question) bool {
			return slices.ContainsFunc(question.Joins, func(join sqlgen.Join) bool { return join.Type == model.RightJoin || join.Type == model.FullJoin })
		})
		if !keeps {
			return
		}
		reached := card.reach()
		for name := range locks {
			if !d.Chooses(name, ulid, reached) {
				names = append(names, card.Name)

				return
			}
		}
	})
	slices.Sort(names)

	return names, err
}

func (d *Document) eachCard(see func(ulid string, card *Card)) error {
	for _, frozen := range d.Frozen() {
		card := Card{Kind: frozen.Kind}
		var err error
		if frozen.Dataset != nil {
			if frozen.Definition == nil {
				return fmt.Errorf("the model %s is not in the version", *frozen.Dataset)
			}
			card.Dataset = &models.Dataset{ULID: *frozen.Dataset, Definition: string(frozen.Definition)}
		}
		stored := d.version.Widgets[frozen.Widget]
		card.Widget, card.Name = &models.Widget{ULID: frozen.Widget}, stored.Name
		card.Source = &models.DataSource{Engine: d.version.DataSources[*cmp.Or(frozen.Source, new(string))].Engine}
		if err = card.open(string(stored.Spec), d.frozenFeeds()); err != nil {
			return err
		}
		see(frozen.Widget, &card)
	}

	return nil
}

// Seen tells whether the member may see the widget and the numbers. The source of a
// published widget may not be the one it has now.
func (c *Card) Seen(may *permissions.Permissions) bool {
	if may.External() && c.Dataset != nil && c.Dataset.ID != 0 && !may.Includes(PlaceOf(c.Dataset)) {
		return false
	}

	return c.Sees(may) && may.SeeContent(permissions.Place{Collection: c.Widget.CollectionID, Source: &c.Widget.DataSourceID}) &&
		(c.Source == nil || may.See(models.DataSourceSubject, c.Source.ID))
}
