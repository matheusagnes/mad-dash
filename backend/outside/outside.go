// Package outside shows one published dashboard to people without an account: inside the
// site of a customer, with a token that its server asked for, or through a public link.
package outside

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/api"
	"app/boards"
	"app/customers"
	"app/engine/dashboard"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/tenant"
	"app/timelines"
	"app/usage"
)

// Visit is what a credential allows. Nothing that the visitor sends changes it.
type Visit struct {
	usage.Reader
	Dashboard *models.Dashboard
	Timeline  *models.Timeline // what the visit is to when it is not a dashboard
	Numbers   bool             // whether the events of the timeline show theirs
	AI        bool             // whether they may ask the assistant
	Downloads bool             // whether they may make files of what they see
	Goals     bool             // whether the charts show the goals of the organization
	Can       []string
	ThemeID   *int64 // the one of the token, before the one of the dashboard

	TokenID int64 // of an embed
	// CustomerID is who the credential is for, or nil.
	CustomerID *int64

	versionID *int64 // nil follows what is published
	card      string // the only one that it opens, or empty for the whole dashboard
	allowed   []string
	writes    []string
	locked    map[string]any
	agreed    []int64 // the customers that it had something of
	told      bool    // somebody knows already that it is closed
}

// Credential is what the visitor came with, as a name to count by. A link is one for all
// who have it.
func (v *Visit) Credential() string { return fmt.Sprint(v.Channel, " ", v.EmbedJTI, v.LinkID) }

type key struct{}

// Enter returns the context of the visit, which has the organization of the dashboard and
// no role in it.
func Enter(ctx context.Context, organization *models.Organization, visit *Visit) (context.Context, error) {
	ctx = tenant.WithOrganization(ctx, organization)
	customer, err := customers.Of(ctx, visit.place())
	if err != nil {
		return nil, err
	}
	if visit.CustomerID != nil {
		ctx = tenant.WithDatabaseOf(ctx, *visit.CustomerID)
	}

	return context.WithValue(rowaccess.GoingTo(ctx, customer), key{}, visit), nil
}

func (v *Visit) place() *int64 {
	if v.Timeline != nil {
		return timelines.Place(v.Timeline)
	}

	return v.Dashboard.CollectionID
}

// Of panics out of the routes for visitors.
func Of(ctx context.Context) *Visit { return ctx.Value(key{}).(*Visit) }

// Open is the version that the visitor sees, without what is about other dashboards.
func (v *Visit) Open(ctx context.Context) (*boards.Document, error) {
	id := v.versionID
	if id == nil {
		id = v.Dashboard.PublishedVersionID
	}
	document, err := open(ctx, v.Dashboard, id, v.card)
	if err != nil {
		return nil, err
	}

	if stands, err := customers.Stands(ctx, v.CustomerID, v.Dashboard.CollectionID); err != nil {
		return nil, err
	} else if !stands {
		return nil, InvalidToken()
	}
	if closed, err := closed(ctx, document); err != nil {
		return nil, err
	} else if closed {
		return nil, InvalidToken()
	}
	if waits, err := joined(ctx, document, v.agreed); err != nil {
		return nil, err
	} else if waits {
		if v.LinkID != 0 && !v.told {
			if _, err := queue.Dispatch(ctx, TellClosed{LinkID: v.LinkID}); err != nil {
				return nil, err
			}
		}

		return nil, InvalidToken()
	}
	if err := mayLeave(ctx, document); err != nil {
		return nil, err
	}
	// What is published now may not have what the token was made to protect.
	if v.versionID == nil {
		loose, err := unheld(document, v.locked, v.Writable())
		if err != nil {
			return nil, err
		}
		open, err := document.Unmatched(v.locked)
		if err != nil {
			return nil, err
		}
		if len(loose) > 0 || len(open) > 0 {
			return nil, InvalidToken()
		}
	}

	// Whoever has no account cannot open another dashboard, and only writes where the token says.
	return document, boards.CloseLinks(ctx, nil, &document.Layout, v.Writable()...)
}

// Customer is whose logo and color the visitor sees.
func (v *Visit) Customer(ctx context.Context) (*models.Customer, error) {
	return customerFor(ctx, v.CustomerID, v.place())
}

func customerFor(ctx context.Context, id, place *int64) (*models.Customer, error) {
	if id != nil {
		return customers.ByID(ctx, id)
	}

	return customers.Of(ctx, place)
}

// unheld are the names of the locks that hold nothing in a version.
func unheld(document *boards.Document, locks map[string]any, writes []string) ([]string, error) {
	if len(locks) == 0 {
		return nil, nil
	}
	reached, err := document.Reached()
	if err != nil {
		return nil, err
	}
	var loose []string
	for _, name := range slices.Sorted(maps.Keys(locks)) {
		if !document.Holds(name, reached) && !limits(document, name, writes) {
			loose = append(loose, name)
		}
	}

	return loose, nil
}

// Access is what the visitor may change of the filters. A public link has no owner to ask,
// so it is all that the dashboard shows.
func (v *Visit) Access(document *boards.Document) dashboard.Access {
	if v.Channel == models.EmbedChannel {
		return dashboard.Access{
			Allowed: v.allowed, Locked: v.locked, Goals: v.Goals, Points: slices.Contains(v.Can, Drill), Asks: slices.Contains(v.Can, Explore),
		}
	}
	access := dashboard.Access{Goals: v.Goals}
	for i := range document.Filters {
		access.Allowed = append(access.Allowed, document.Filters[i].Key)
	}

	return access
}

// open reads a version, and leaves only one card in it when there is one to choose.
func open(ctx context.Context, board *models.Dashboard, version *int64, card string) (*boards.Document, error) {
	unpublished := api.Fail(http.StatusConflict, api.DashboardNotPublished, "This dashboard has no published version.")
	if version == nil {
		return nil, unpublished
	}
	found, err := boards.Versions(board).WhereEq("id", *version).First(ctx)
	if db.IsNotFound(err) {
		return nil, unpublished
	}
	if err != nil {
		return nil, err
	}
	document, err := boards.At(board, &found)
	if err != nil || card == "" {
		return document, err
	}
	there, err := document.Only(card)
	if err == nil && !there {
		err = api.NotFound()
	}

	return document, err
}

// Published is what people outside would see now of a dashboard.
func Published(ctx context.Context, board *models.Dashboard) (*boards.Document, error) {
	return open(ctx, board, board.PublishedVersionID, "")
}

// MayLeave tells whether what is published now of a dashboard, or of a card of it, can be shown
// outside.
func MayLeave(ctx context.Context, board *models.Dashboard, card string) error {
	if board.PublishedVersionID == nil {
		return nil
	}
	document, err := open(ctx, board, board.PublishedVersionID, card)
	if err == nil {
		err = mayLeave(ctx, document)
	}
	if err == nil {
		err = document.MayGoOut(ctx)
	}

	return err
}

// closed tells whether it is of an archived customer, or has something of two of them.
func closed(ctx context.Context, document *boards.Document) (bool, error) {
	parts, err := document.Parts(ctx)
	if err != nil {
		return false, err
	}

	return customers.Closed(ctx, document.Dashboard.CollectionID, parts)
}

// mayLeave refuses to show outside what has rules about who reads which rows: a visitor is
// nobody that a rule could be about.
func mayLeave(ctx context.Context, document *boards.Document) error {
	enforced, err := rowaccess.Enforced(ctx)
	if err != nil || !enforced {
		return err
	}
	refused := rowaccess.Refused("row_scope_delegation_required")
	ulids, complete := document.Sources()
	if !complete {
		return refused
	}
	if len(ulids) == 0 {
		return nil
	}
	// Whoever asks may be an administrator, and the visitors are not.
	ctx = tenant.WithOrganization(ctx, tenant.Organization(ctx))
	sources, err := tenant.Query[models.DataSource](ctx).WhereIn("ulid", ulids).Get(ctx)
	if err != nil {
		return err
	}
	if len(sources) != len(ulids) {
		return refused
	}
	for i := range sources {
		restricted, err := rowaccess.Restricted(ctx, &sources[i])
		if _, refusal := errors.AsType[*api.Error](err); restricted || refusal {
			return refused
		}
		if err != nil {
			return err
		}
	}

	return nil
}

// Offer checks that the member may show outside what is published of a dashboard, or of a card
// of it, and returns it: nobody opens to others what they cannot see.
func Offer(ctx context.Context, may *permissions.Permissions, board *models.Dashboard, card string) (*boards.Document, error) {
	document, err := open(ctx, board, board.PublishedVersionID, card)
	if err != nil {
		return nil, err
	}

	err = MayOffer(ctx, may, document)
	if refusal, ok := errors.AsType[*api.Error](err); ok && refusal.Status == http.StatusNotFound {
		// A key that does not know the customer hears nothing of it, and its site stopped anyway.
		if _, err := keyWaits(ctx, document); err != nil {
			return nil, err
		}
	}

	return document, err
}

// MayOffer refuses a document with something that the member does not see.
func MayOffer(ctx context.Context, may *permissions.Permissions, document *boards.Document) error {
	if closed, err := closed(ctx, document); err != nil {
		return err
	} else if closed {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"The dashboard is of an archived customer, or has something of another one.", map[string]string{"reason": "customer"})
	}
	if err := mayLeave(ctx, document); err != nil {
		return err
	}
	for _, ulid := range document.Layout.Widgets() {
		card, err := document.Card(ctx, ulid)
		if card != nil {
			seen := card.Seen(may)
			if model := card.Dataset; seen && card.DatasetID() != nil {
				seen = may.SeeContent(permissions.Place{Collection: model.CollectionID, Source: &model.DataSourceID})
			}
			if !seen {
				return api.NotFound()
			}
			if card.Source != nil {
				if err := mustReadAll(ctx, card.Source, card.Dataset); err != nil {
					return err
				}
				if card.Source.Engine == models.LakeEngine { // the question may join what its model does not have
					if conceals, err := card.Conceals(ctx); err != nil {
						return err
					} else if conceals {
						return rowaccess.Refused("row_scope_hidden_parts")
					}
				}
			}
		}
		if err != nil {
			return err
		}
	}
	for i := range document.Filters {
		from := document.Filters[i].Source
		if from == nil {
			continue
		}
		if dataset, err := document.Dataset(ctx, from.Dataset); err != nil {
			return err
		} else if dataset.ID != 0 && !may.SeeContent(boards.PlaceOf(dataset)) {
			return api.NotFound()
		} else if dataset.ID != 0 {
			source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", dataset.DataSourceID).First(ctx)
			if err == nil {
				err = mustReadAll(ctx, &source, dataset)
			}
			if err != nil {
				return err
			}
		}
	}

	return document.MayGoOut(ctx)
}

// mustReadAll is about the lake, which may have tables that the member does not know of.
func mustReadAll(ctx context.Context, source *models.DataSource, dataset *models.Dataset) error {
	if source.Engine != models.LakeEngine {
		return nil
	}
	if dataset == nil {
		return rowaccess.MustReadAll(ctx, source)
	}

	return semantic.MustKnowAll(ctx, source, dataset)
}

// find reads the dashboard of a credential, and its organization.
func find(ctx context.Context, organization any, column string, dashboard any, by string) (*models.Organization, *models.Dashboard, error) {
	home, err := home(ctx, column, organization)
	if err != nil {
		return nil, nil, err
	}
	board, err := boardOf(tenant.WithOrganization(ctx, home), by, dashboard)

	return home, board, err
}

func home(ctx context.Context, column string, value any) (*models.Organization, error) {
	found, err := model.Query[models.Organization]().WhereEq(column, value).WhereNull("deleted_at").First(ctx)

	return &found, err
}

func boardOf(ctx context.Context, column string, value any) (*models.Dashboard, error) {
	found, err := tenant.Query[models.Dashboard](ctx).WhereEq(column, value).First(ctx)

	return &found, err
}
