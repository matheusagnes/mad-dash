package boards

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/content"
	"app/engine/dashboard"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/models"
	"app/owncode"
	"app/permissions"
	"app/services"
	"app/tenant"
	"app/writes"
)

// Document is what a dashboard shows: its draft, or one of its versions. The layout, the
// filters and the widgets all come from the same one.
type Document struct {
	dashboard.Board
	Dashboard *models.Dashboard
	version   *snapshot // nil for the draft
	number    int64     // of the version
	single    string    // see Single
}

// snapshot is a dashboard as it was published. The access to a data source is not in it:
// it is always the one of now.
type snapshot struct {
	Schema      int                       `json:"schema"`
	Dashboard   frozenBoard               `json:"dashboard"`
	Layout      jsontext.Value            `json:"layout"`
	Filters     jsontext.Value            `json:"filters"`
	Widgets     map[string]*frozenWidget  `json:"widgets"` // by ULID, as the others
	Datasets    map[string]*frozenDataset `json:"datasets"`
	DataSources map[string]frozenSource   `json:"dataSources"`
	// Options are the models that filters read their options from, and the data source of each.
	Options map[string]string `json:"options,omitzero"`
	// Feeds are what the questions read besides their models. See feedKey.
	Feeds map[string]*frozenFeed `json:"feeds,omitzero"`
}

type frozenBoard struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

type frozenWidget struct {
	Name       string         `json:"name"`
	Kind       string         `json:"kind"`
	Spec       jsontext.Value `json:"spec,omitzero"`
	Dataset    *string        `json:"dataset"`
	DataSource *string        `json:"dataSource"`
}

type frozenDataset struct {
	Name       string         `json:"name"`
	Definition jsontext.Value `json:"definition,omitzero"`
	Version    int64          `json:"version"`
}

type frozenSource struct {
	Name   string `json:"name"`
	Engine string `json:"engine"`
}

// Open is what a member of the organization gets of a dashboard: the draft when an editor
// asks for it or nothing was published, and otherwise what was.
func Open(ctx context.Context, may *permissions.Permissions, board *models.Dashboard, draft bool) (*Document, error) {
	document, err := opened(ctx, board, draft)
	if err != nil {
		return nil, err
	}
	// Whoever edits gets what they would save again, or saving would erase the links.
	if document.IsDraft() && may.EditContent(permissions.Place{Collection: board.CollectionID}) {
		return document, nil
	}

	return document, CloseLinks(ctx, may, &document.Layout)
}

// opened is Open with every link, for who does not show the layout to anybody.
func opened(ctx context.Context, board *models.Dashboard, draft bool) (*Document, error) {
	draft, err := dashboard.UsesDraft(tenant.Role(ctx).Includes(models.Editor), draft, board.PublishedVersionID != nil)
	if err != nil {
		return nil, err
	}
	if draft {
		return Draft(board)
	}
	version, err := Versions(board).WhereEq("id", *board.PublishedVersionID).First(ctx)
	if err != nil {
		return nil, err
	}

	return At(board, &version)
}

// CloseLinks takes out of a layout what is about dashboards that the reader cannot open, and the
// pages of sites that are not allowed. May is nil for a visitor, who cannot open any. Every layout
// that somebody only reads comes through here, and loses what they may not write too. Writes are the
// ones that a visitor may.
func CloseLinks(ctx context.Context, may *permissions.Permissions, layout *dashboard.Layout, writable ...string) error {
	layout.ClosePages(services.From(ctx).Settings.MayShow)
	if there := layout.Writes(); there != nil {
		if may != nil {
			var err error
			if writable, err = writes.Open(ctx, may, there); err != nil {
				return err
			}
		}
		layout.CloseWrites(func(ulid string) bool { return slices.Contains(writable, ulid) })
	}
	if codes := layout.Codes(); codes != nil {
		running, err := owncode.Running(ctx, codes...)
		if err != nil {
			return err
		}
		layout.CloseCodes(func(code string) bool { return running[code] })
	}
	links := layout.Links()
	if links == nil {
		return nil
	}
	var open []string
	if may != nil {
		var err error
		if open, err = content.Query[models.Dashboard](ctx, may).WhereIn("ulid", links).Pluck[string](ctx, "ulid"); err != nil {
			return err
		}
	}
	layout.CloseLinks(func(ulid string) bool { return slices.Contains(open, ulid) })

	return nil
}

// IsDraft tells whether it is what the editors work on, and not a version.
func (d *Document) IsDraft() bool { return d.version == nil }

// Draft is what the editors of a dashboard work on.
func Draft(board *models.Dashboard) (*Document, error) {
	return documentOf(board, nil, board.Layout, board.Filters)
}

// At is a dashboard at one of its versions.
func At(board *models.Dashboard, version *models.DashboardVersion) (*Document, error) {
	var stored snapshot
	if err := json.Unmarshal([]byte(version.Snapshot), &stored); err != nil {
		return nil, fmt.Errorf("the version %d of a dashboard: %w", version.ID, err)
	}

	document, err := documentOf(board, &stored, string(stored.Layout), string(stored.Filters))
	if err != nil {
		return nil, err
	}
	document.number = version.Version

	return document, nil
}

func documentOf(board *models.Dashboard, version *snapshot, layout, filters string) (*Document, error) {
	document := &Document{Dashboard: board, version: version}
	var err error
	if document.Layout, err = layoutOf(layout); err != nil {
		return nil, unreadable("layout", board, err)
	}
	if document.Filters, err = filtersOf(filters); err != nil {
		return nil, unreadable("filters", board, err)
	}

	return document, nil
}

// unreadable is not a mistake of whoever asks, which is what the error alone would say.
func unreadable(what string, board *models.Dashboard, err error) error {
	return fmt.Errorf("the %s of the dashboard %d: %v", what, board.ID, err)
}

var errNotPlaced = api.Fail(http.StatusNotFound, api.ResourceNotFound, "The widget is not part of the published dashboard version.")

// Card finds a widget of the document. A widget that was deleted after a version was
// published is still in it.
func (d *Document) Card(ctx context.Context, ulid string) (*Card, error) {
	if d.version == nil {
		w, err := tenant.Query[models.Widget](ctx).WhereEq("ulid", ulid).First(ctx)
		if err != nil {
			return nil, err
		}

		card, err := Live(ctx, &w)
		if card != nil {
			card.document = d
		}

		return card, err
	}

	frozen := d.version.Widgets[ulid]
	if frozen == nil {
		return nil, errNotPlaced
	}
	w, err := tenant.WithTrash[models.Widget](ctx).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, err
	}
	card := &Card{Widget: &w, Kind: widget.Kind(frozen.Kind), Name: frozen.Name, document: d}
	if frozen.DataSource != nil {
		source, err := tenant.Query[models.DataSource](ctx).WhereEq("ulid", *frozen.DataSource).First(ctx)
		if err != nil && !db.IsNotFound(err) {
			return nil, err
		}
		if err == nil {
			card.Source = &source
		}
	}
	if frozen.Dataset != nil {
		if card.Dataset, err = d.Dataset(ctx, *frozen.Dataset); err != nil {
			return nil, err
		}
	}

	return card, card.open(string(frozen.Spec), d.placed(ctx))
}

// Dataset is a model as the document has it. One that was erased has no ID.
func (d *Document) Dataset(ctx context.Context, ulid string) (*models.Dataset, error) {
	if d.version == nil {
		dataset, err := tenant.Query[models.Dataset](ctx).WhereEq("ulid", ulid).First(ctx)

		return &dataset, err
	}
	frozen := d.version.Datasets[ulid]
	if frozen == nil {
		return nil, fmt.Errorf("the model %s is not in the version", ulid)
	}
	dataset, err := tenant.WithTrash[models.Dataset](ctx).WhereEq("ulid", ulid).First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return nil, err
	}
	dataset.Definition, dataset.Version = string(frozen.Definition), frozen.Version
	dataset.DefinitionHash, err = hash(frozen.Definition)

	return &dataset, err
}

// Frozen is what a version keeps of a widget: where it reads, whatever it reads now.
type Frozen struct {
	Widget     string
	Kind       widget.Kind
	Source     *string        // its ULID
	Dataset    *string        // its ULID
	Definition jsontext.Value // of the model, nil when the version does not have it
	// Feeds are the definitions of whatever else it reads.
	Feeds []jsontext.Value
}

// Frozen are the widgets of a version. A draft has none.
func (d *Document) Frozen() []Frozen {
	if d.version == nil {
		return nil
	}
	frozen := make([]Frozen, 0, len(d.version.Widgets))
	for _, ulid := range slices.Sorted(maps.Keys(d.version.Widgets)) {
		w := d.version.Widgets[ulid]
		if w == nil {
			continue
		}
		one := Frozen{Widget: ulid, Kind: widget.Kind(w.Kind), Source: w.DataSource, Dataset: w.Dataset}
		if w.Dataset != nil && d.version.Datasets[*w.Dataset] != nil {
			one.Definition = d.version.Datasets[*w.Dataset].Definition
		}
		if spec, err := specOf(w.Kind, string(w.Spec)); err == nil { // or it is told by whoever opens the card
			if read, err := feedsOf(spec, sqlgen.Source{Widget: ulid}, w.Name, d.frozenFeeds()); err == nil {
				for _, source := range read.order {
					switch feed := read.of[source]; {
					case feed.Dataset != nil:
						one.Feeds = append(one.Feeds, jsontext.Value(feed.Dataset.Definition))
					case feed.model != nil: // a SELECT that somebody saved
						if definition, err := json.Marshal(feed.model.Definition()); err == nil {
							one.Feeds = append(one.Feeds, definition)
						}
					}
					// A question about another one has no model: the one of that other is in the order too.
				}
			}
		}
		frozen = append(frozen, one)
	}

	return frozen
}

// Seen are the dashboards as the member finds them: editors their drafts, and the others
// what is published, which is empty when nothing is. One that cannot be read is nil.
func Seen(ctx context.Context, found []models.Dashboard) ([]*Document, error) {
	seen := make([]*Document, len(found))
	editor := tenant.Role(ctx).Includes(models.Editor)
	var published []int64
	for i := range found {
		board := &found[i]
		seen[i] = &Document{Dashboard: board}
		if editor {
			var err error
			if seen[i], err = Draft(board); err != nil {
				tenant.Unreadable(ctx, "dashboard", board.ID, err)
			}
		} else if board.PublishedVersionID != nil {
			published = append(published, *board.PublishedVersionID)
		}
	}
	if published == nil {
		return seen, nil
	}
	versions, err := model.Query[models.DashboardVersion]().WhereIn("id", published).Get(ctx)
	if err != nil {
		return nil, err
	}
	for i := range versions {
		at := slices.IndexFunc(found, func(board models.Dashboard) bool { return board.ID == versions[i].DashboardID })
		if seen[at], err = At(&found[at], &versions[i]); err != nil {
			tenant.Unreadable(ctx, "dashboard", found[at].ID, err)
		}
	}

	return seen, nil
}

// Versions are the ones of a dashboard, which the caller found in the organization.
func Versions(board *models.Dashboard) *model.Builder[models.DashboardVersion] {
	return model.Query[models.DashboardVersion]().WhereEq("dashboard_id", board.ID)
}
