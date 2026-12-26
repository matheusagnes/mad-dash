// Package dashboards manages the dashboards, their versions and who they are shared with.
package dashboards

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/appearance"
	"app/audit"
	"app/boards"
	"app/content"
	"app/customers"
	"app/engine/dashboard"
	"app/engine/look"
	"app/engine/ordered"
	pictures "app/handlers/appearance"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/services"
	"app/tenant"
	"app/usage"
	"app/writes"
)

type summary struct {
	ULID           string              `json:"ulid"`
	Permissions    models.Abilities    `json:"permissions"`
	Name           string              `json:"name"`
	Slug           string              `json:"slug"`
	Description    *string             `json:"description"`
	Form           string              `json:"form,omitzero"` // document, or left out
	WidgetsCount   int                 `json:"widgetsCount"`
	Collection     *content.Collection `json:"collection"`
	PublishedAt    *string             `json:"publishedAt"`
	DraftUpdatedAt *string             `json:"draftUpdatedAt"`
	Verification   *content.Badge      `json:"verification"`
	UpdatedAt      *string             `json:"updatedAt"`
	// Unreadable is for a dashboard whose layout, filters or version cannot be read.
	Unreadable bool `json:"unreadable,omitzero"`
	content.Marks
}

type full struct {
	ULID             string             `json:"ulid"`
	Permissions      models.Abilities   `json:"permissions"`
	Name             string             `json:"name"`
	Slug             string             `json:"slug"`
	Description      *string            `json:"description"`
	Layout           dashboard.Layout   `json:"layout"`
	Filters          []dashboard.Filter `json:"filters"`
	RefreshIntervalS *int64             `json:"refreshIntervalS"`
	Timelines        jsontext.Value     `json:"timelines"` // null for all that apply
	// Theme is the name of the one that was chosen for it, and Look what the page draws with:
	// null when nobody chose anything, not even for the whole organization.
	Theme      *string             `json:"theme,omitzero"`
	Look       *look.Look          `json:"look,omitzero"`
	Collection *content.Collection `json:"collection"`
	Customer   *customers.Name     `json:"customer,omitzero"`
	// PerCustomer: some card reads the database of each customer, so who works for more than one
	// chooses which to see.
	PerCustomer bool `json:"perCustomer,omitzero"`
	// Template: copies of it are made for the customers.
	Template         bool           `json:"template,omitzero"`
	PublishedVersion *int64         `json:"publishedVersion"`
	PublishedAt      *string        `json:"publishedAt"`
	DraftUpdatedAt   *string        `json:"draftUpdatedAt"`
	Verification     *content.Badge `json:"verification"`
	CreatedAt        *string        `json:"createdAt"`
	UpdatedAt        *string        `json:"updatedAt"`
	// Withheld: some binding or filter reads a field hidden from the member, and does not say
	// which. They cannot change the layout nor the filters.
	Withheld bool `json:"withheld,omitzero"`
	// Chosen are the filters that this person used the last time, when they only read.
	Chosen map[string]any `json:"chosenFilters,omitzero"`
	content.Marks
}

// gridForm asks for the dashboards that are not documents.
const gridForm = "dashboard"

func Index(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	page, err := content.List(r, may, models.DashboardKind,
		func(data input.Data, query *model.Builder[models.Dashboard]) *model.Builder[models.Dashboard] {
			if form := data.String("form"); form != "" {
				query = query.WhereEq("form", strings.TrimPrefix(form, gridForm))
			}

			return query.OrderBy("name").OrderBy("id")
		}, input.F("form", "sometimes|nullable|string", input.In(gridForm, dashboard.DocumentForm)))
	if err != nil {
		return web.Fail(err)
	}
	found := page.Items()
	items := make([]content.Item, len(found))
	for i := range found {
		items[i] = item(&found[i])
	}
	details, err := content.Describe(r, may, models.DashboardKind, items...)
	if err != nil {
		return web.Fail(err)
	}
	seen, err := boards.Seen(r, found)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]summary, len(found))
	for i := range found {
		board, more := &found[i], details[i]
		shown[i] = summary{
			ULID: board.ULID, Permissions: more.Permissions, Name: board.Name, Slug: board.Slug, Description: board.Description,
			Collection: more.Collection, PublishedAt: api.Time(board.PublishedAt),
			DraftUpdatedAt: api.Time(board.DraftUpdatedAt), Verification: more.Verification, UpdatedAt: api.Time(&board.UpdatedAt),
			Marks: more.Marks, Form: board.Form,
		}
		if may.External() {
			shown[i].DraftUpdatedAt = nil
		}
		if seen[i] == nil {
			shown[i].Unreadable = true
		} else {
			shown[i].WidgetsCount = len(seen[i].Layout.Cards())
		}
	}

	return api.Page(page, shown)
}

func Show(r *web.Request) *web.Response {
	board, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	var document *boards.Document
	if board.PublishedVersionID == nil && !tenant.Role(r).Includes(models.Editor) {
		// They may know that it exists, and not what is being tried in it.
		document = &boards.Document{Dashboard: board}
	} else if document, err = boards.Open(r, may, board, r.URL.Query().Get("mode") == "draft"); err != nil {
		return web.Fail(err)
	}
	usage.Viewed(r, board, usage.Studio)
	audit.Viewed(r, audit.OfDashboard(board), "", nil)
	if document.IsDraft() && r.URL.Query().Get("mode") == "draft" {
		return show(r, may, document, api.OK)
	}
	chosen, err := chosenBy(r, document)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, document, func(shown any) *web.Response {
		answer := shown.(full)
		answer.Chosen = chosen

		return api.OK(answer)
	})
}

// Picture gives one of the pictures of a dashboard to who sees it there.
func Picture(r *web.Request) *web.Response {
	board, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	var layout *dashboard.Layout
	editor := tenant.Role(r).Includes(models.Editor)
	if board.PublishedVersionID != nil || editor {
		document, err := boards.Open(r, may, board, editor && r.URL.Query().Get("mode") == "draft")
		if err != nil {
			return web.Fail(err)
		}
		layout = &document.Layout
	}

	return pictures.Picture(r, layout, r.PathValue("picture"))
}

func Store(r *web.Request) *web.Response {
	data, may, err := read(r,
		input.F("name", "required|string|max:255"),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("collectionUlid", "sometimes|nullable|string|max:26"),
		// A document is a text with cards in it. It is never anything else after this.
		input.F("form", "sometimes|nullable|string", input.In(dashboard.DocumentForm)),
	)
	if err != nil {
		return web.Fail(err)
	}
	folder, err := content.Placed(r, may, data)
	if err != nil {
		return web.Fail(err)
	}
	board := models.Dashboard{Name: data.String("name"), Description: data.StringOrNil("description"), CollectionID: folder, Form: data.String("form")}
	if err := boards.Create(r, &board); err != nil {
		return web.Fail(err)
	}

	return draft(r, may, &board, api.Created)
}

func Update(r *web.Request) *web.Response {
	board, may, err := editable(r)
	if err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r, append(content.MoveFields,
		input.F("name", "sometimes|string|max:255"),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("layout", "sometimes|array"),
		input.F("filters", "sometimes|array"),
		// In seconds. Each one asks the databases of the customer again.
		input.F("refreshIntervalS", "sometimes|nullable|integer", input.In("30", "60", "300", "900", "1800")),
		input.F("timelines", "sometimes|nullable|array|max:100"),
		input.F("timelines.*", "string|size:26"),
		// The name of one. An empty one is the usual look.
		input.F("theme", "sometimes|nullable|string|max:60"),
	)...)
	if err != nil {
		return web.Fail(err)
	}

	edited := *board
	if data.Has("name") {
		edited.Name = data.String("name")
	}
	if data.Has("description") {
		edited.Description = data.StringOrNil("description")
	}
	if data.Has("refreshIntervalS") {
		edited.RefreshIntervalS = data.IntOrNil("refreshIntervalS")
	}
	if data.Has("theme") {
		edited.ThemeID = nil
		chosen, err := appearance.Named(r, data.String("theme"))
		if err != nil {
			return web.Fail(err)
		}
		if chosen != nil {
			edited.ThemeID = &chosen.ID
		} else if strings.TrimSpace(data.String("theme")) != "" {
			return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "There is no theme with this name.",
				map[string][]string{"theme": {"exists"}}))
		}
	}
	if value, sent := data.Get("timelines"); sent {
		edited.Timelines = nil
		if value != nil {
			chosen, err := json.Marshal(distinct(data.Strings("timelines")))
			if err != nil {
				return web.Fail(err)
			}
			edited.Timelines = new(string(chosen))
		}
	}
	move, err := content.Moved(r, may, data, models.DashboardKind, board.ID, board.CollectionID)
	if err != nil {
		return web.Fail(err)
	}
	edited.CollectionID = move.To
	if data.Has("layout") || data.Has("filters") {
		written, err := boards.Draft(board)
		if err != nil {
			return web.Fail(err)
		}
		if veiled, err := written.Veil(r); err != nil || veiled {
			return web.Fail(cmp.Or(err, rowaccess.Refused("row_scope_hidden_parts")))
		}
	}
	if value, sent := data.Get("layout"); sent {
		if object, ok := value.(*ordered.Map); ok {
			object.Set("form", board.Form)
		}
		layout, err := dashboard.ParseLayout(value)
		if err != nil {
			return web.Fail(err)
		}
		if err := boards.CheckWidgets(r, board, &layout); err != nil {
			return web.Fail(err)
		}
		for _, address := range layout.Pages() {
			if !services.From(r).Settings.MayShow(address) {
				return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This installation does not show pages of this site.",
					map[string]string{"field": "layout.items.url", "reason": "site"}))
			}
		}
		if layout.Pictures() != nil {
			written, err := boards.Draft(board)
			if err != nil {
				return web.Fail(err)
			}
			if err := appearance.CheckPictures(r, &written.Layout, &layout); err != nil {
				return web.Fail(err)
			}
		}
		if layout.Writes() != nil {
			written, err := boards.Draft(board)
			if err != nil {
				return web.Fail(err)
			}
			if err := writes.CheckPlaces(r, may, &written.Layout, &layout); err != nil {
				return web.Fail(err)
			}
		}
		if err := boards.Arrange(&edited, &layout, nil); err != nil {
			return web.Fail(err)
		}
	}
	if value, sent := data.Get("filters"); sent {
		filters, err := dashboard.ParseFilters(value)
		if err != nil {
			return web.Fail(err)
		}
		if err := boards.Arrange(&edited, nil, filters); err != nil {
			return web.Fail(err)
		}
	}
	err = move.Write(r, audit.OfDashboard(board), func(ctx context.Context) error { return boards.Save(ctx, board, &edited) })
	if err != nil {
		return web.Fail(err)
	}

	return draft(r, may, board, api.OK)
}

// Duplicate makes a draft like it, without its links, tokens, subscriptions and versions.
func Duplicate(r *web.Request) *web.Response {
	board, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r, append(content.MoveFields,
		input.F("name", "required|string|max:255"),
		input.F("copyCards", "sometimes|boolean"),
	)...)
	if err != nil {
		return web.Fail(err)
	}
	if data.Bool("copyCards") {
		if err := access.MustChange(r, models.WidgetKind); err != nil {
			return web.Fail(err)
		}
	}
	how := boards.Copying{Cards: data.Bool("copyCards"), Folder: board.CollectionID, Confirmed: data.Bool("confirmAccess")}
	if data.Has("collectionUlid") {
		how.Folder = nil
		if ulid := data.String("collectionUlid"); ulid != "" {
			folder, err := may.Collection(r, ulid)
			if err != nil {
				return web.Fail(err)
			}
			how.Folder = &folder.ID
		}
	} else if err := may.MustEditContent(permissions.Place{Collection: board.CollectionID}); err != nil {
		return web.Fail(err)
	}
	copied, err := boards.Copy(r, may, board, data.String("name"), how)
	if err != nil {
		return web.Fail(err)
	}

	return draft(r, may, copied, api.Created)
}

func Destroy(r *web.Request) *web.Response {
	board, _, err := editable(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := boards.Delete(r, board); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// distinct keeps the first of each, and is never nil.
func distinct(values []string) []string {
	kept := []string{}
	for _, value := range values {
		if !slices.Contains(kept, value) {
			kept = append(kept, value)
		}
	}

	return kept
}

func read(r *web.Request, fields ...input.Field) (input.Data, *permissions.Permissions, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, nil, err
	}
	data, err = data.Validate(r, fields...)
	if err != nil {
		return data, nil, err
	}
	may, err := permissions.Of(r)

	return data, may, err
}

func find(r *web.Request) (*models.Dashboard, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	board, err := content.Find[models.Dashboard](r, may, r.PathValue("ulid"))

	return board, may, err
}

func editable(r *web.Request) (*models.Dashboard, *permissions.Permissions, error) {
	board, may, err := find(r)
	if err != nil {
		return nil, nil, err
	}

	return board, may, may.MustEditContent(permissions.Place{Collection: board.CollectionID})
}

func item(board *models.Dashboard) content.Item {
	return content.Item{ID: board.ID, Place: permissions.Place{Collection: board.CollectionID}, Verification: board.Verification}
}

func draft(ctx context.Context, may *permissions.Permissions, board *models.Dashboard, answer func(any) *web.Response) *web.Response {
	document, err := boards.Draft(board)
	if err != nil {
		return web.Fail(err)
	}

	return show(ctx, may, document, answer)
}

func show(ctx context.Context, may *permissions.Permissions, document *boards.Document, answer func(any) *web.Response) *web.Response {
	board := document.Dashboard
	details, err := content.Describe(ctx, may, models.DashboardKind, item(board))
	if err != nil {
		return web.Fail(err)
	}
	more := details[0]
	veiled, err := document.Veil(ctx)
	if err != nil {
		return web.Fail(err)
	}
	shown := full{
		Withheld: veiled,
		ULID:     board.ULID, Permissions: more.Permissions, Name: board.Name, Slug: board.Slug, Description: board.Description,
		Layout: document.Layout.Calculated(more.Permissions.Edit), Filters: document.Filters, RefreshIntervalS: board.RefreshIntervalS, Collection: more.Collection,
		PublishedAt: api.Time(board.PublishedAt), DraftUpdatedAt: api.Time(board.DraftUpdatedAt), Verification: more.Verification,
		CreatedAt: api.Time(&board.CreatedAt), UpdatedAt: api.Time(&board.UpdatedAt), Marks: more.Marks,
	}
	if board.Timelines != nil {
		shown.Timelines = jsontext.Value(*board.Timelines)
	}
	customer, err := customers.Of(ctx, board.CollectionID)
	if err != nil {
		return web.Fail(err)
	}
	if !may.External() {
		shown.Template = board.Template
	}
	if !may.External() && customer == nil {
		shown.PerCustomer, err = boards.PerCustomer(ctx, document.Layout.Widgets())
		if err != nil {
			return web.Fail(err)
		}
	}
	if customer != nil {
		names, err := customers.Names(ctx, []*int64{&customer.ID})
		if err != nil {
			return web.Fail(err)
		}
		shown.Customer = names[customer.ID]
	}
	if shown.Look, err = appearance.Look(ctx, customer, board.ThemeID); err != nil {
		return web.Fail(err)
	}
	if board.ThemeID != nil {
		chosen, err := tenant.Query[models.Theme](ctx).WhereEq("id", *board.ThemeID).First(ctx)
		if err != nil && !db.IsNotFound(err) {
			return web.Fail(err)
		}
		if err == nil {
			shown.Theme = &chosen.Name
		}
	}
	if board.PublishedVersionID != nil {
		published, err := boards.Versions(board).WhereEq("id", *board.PublishedVersionID).First(ctx)
		if err != nil {
			return web.Fail(err)
		}
		shown.PublishedVersion = &published.Version
	}

	if may.External() {
		shown.Theme, shown.DraftUpdatedAt = nil, nil
	}

	return answer(shown)
}
