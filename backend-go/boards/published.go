package boards

import (
	"fmt"

	"app/engine/dashboard"
	"app/engine/widget"
	"app/models"
	"app/permissions"
	"app/semantic"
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
	for _, ulid := range d.Layout.Widgets() {
		if frozen := d.version.Widgets[ulid]; frozen != nil {
			published.Widgets = append(published.Widgets, PublishedWidget{ulid, frozen.Name, frozen.Kind})
		}
	}

	return published
}

// Has tells whether a widget is on the dashboard.
func (d *Document) Has(ulid string) bool {
	for _, shown := range d.Layout.Widgets() {
		if shown == ulid {
			return true
		}
	}

	return false
}

// Sources are the ULIDs of every data source that a version reads. It is not complete when
// some widget does not say which is its own.
func (d *Document) Sources() (ulids []string, complete bool) {
	complete = true
	seen := map[string]bool{}
	for _, ulid := range d.Layout.Widgets() {
		complete = complete && d.version.Widgets[ulid] != nil
	}
	for _, frozen := range d.version.Widgets {
		if frozen == nil || frozen.DataSource == nil || *frozen.DataSource == "" {
			complete = false

			continue
		}
		if !seen[*frozen.DataSource] {
			seen[*frozen.DataSource] = true
			ulids = append(ulids, *frozen.DataSource)
		}
	}

	return ulids, complete
}

// Frozen are the widgets of a version as they were written, by ULID. They cannot be drawn:
// nobody looked for what they read.
func (d *Document) Frozen() (map[string]*Card, error) {
	cards := map[string]*Card{}
	for _, ulid := range d.Layout.Widgets() {
		frozen := d.version.Widgets[ulid]
		if frozen == nil {
			continue
		}
		card := &Card{Widget: &models.Widget{ULID: ulid}, Kind: widget.Kind(frozen.Kind), Name: frozen.Name}
		var err error
		if frozen.Dataset != nil {
			dataset := d.version.Datasets[*frozen.Dataset]
			if dataset == nil {
				return nil, fmt.Errorf("the model %s is not in the version", *frozen.Dataset)
			}
			if card.Model, err = semantic.Open(&models.Dataset{Definition: string(dataset.Definition)}); err != nil {
				return nil, err
			}
		}
		if card.Spec, err = specOf(frozen.Kind, string(frozen.Spec)); err != nil {
			return nil, err
		}
		cards[ulid] = card
	}

	return cards, nil
}

// ShownFilters are the ones of a version as somebody sees who may not change them all.
func (d *Document) ShownFilters(access dashboard.Access) ([]dashboard.ShownFilter, error) {
	cards, err := d.Frozen()
	if err != nil {
		return nil, err
	}
	reached := map[string]dashboard.Widget{}
	for ulid, card := range cards {
		reached[ulid] = card.reach()
	}

	return d.Shown(reached, access)
}

// Seen tells whether the member may see the widget and the numbers. The source of a
// published widget may not be the one it has now.
func (c *Card) Seen(may *permissions.Permissions) bool {
	return may.SeeContent(permissions.Place{Collection: c.Widget.CollectionID, Source: &c.Widget.DataSourceID}) &&
		(c.Source == nil || may.See(models.DataSourceSubject, c.Source.ID))
}
