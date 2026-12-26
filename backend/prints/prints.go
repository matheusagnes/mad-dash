// Package prints puts a dashboard on pages as the reader sees it on the screen: the same
// cards, with the same words and colors, and what is in effect in its filters.
package prints

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"app/api"
	"app/appearance"
	"app/boards"
	"app/customers"
	"app/engine/block"
	"app/engine/chart"
	"app/engine/dashboard"
	"app/engine/failure"
	"app/engine/locale"
	"app/engine/paper"
	"app/live"
	"app/models"
	"app/services"
	"app/tenant"
)

// TableRows is how many rows of a table go on a page. Who wants all of them exports the table.
const TableRows = 250

const (
	// boardCells and cardCells are how many cells the tables of a dashboard and of one card may
	// have: the memory of who draws the pages grows with them.
	boardCells = 40_000
	cardCells  = 6_000
	// longRows is from how many rows on a table may go on in the next page.
	longRows = 20
)

// Board is a dashboard for one reader.
type Board struct {
	Document *boards.Document
	Name     string
	// Filters are the ones of the dashboard as the reader sees them, and Values what was chosen
	// in them, by their keys.
	Filters any
	Values  map[string]any
	Locale  string // pt-BR, en or es
	// Card draws one widget as the reader sees it. It gives the name even when it fails.
	Card func(ctx context.Context, ulid string, sort *boards.Sorted) (string, *boards.Drawing, error)
	// Sorts is the order that the reader gave to some of the tables. The numbers in the texts are
	// the same in any order, as on the screen.
	Sorts map[string]*boards.Sorted
	// Studio is the address of the studio, for the links to other dashboards that the reader
	// may open.
	Studio string
	// Theme is the one of the token of an embed, before the one of the dashboard.
	Theme *int64
	// Embedded is for the page of somebody else, where the logo of the organization does not go.
	Embedded bool
}

// Missing tells whether this installation cannot make pages.
func Missing(ctx context.Context) bool {
	its := services.From(ctx)

	return its.Paper == nil || its.Charts == nil
}

type words struct {
	page, data, filters, none string
	effect                    string // the name of a sheet
	failed, denied, tooMuch   string
}

// The words of the cards are in the frontend.
var said = map[string]words{
	"pt-BR": {
		page: "Página {page} de {pages}", data: "Dados de ", filters: "Filtros: ", none: "Sem filtros", effect: "Filtros",
		failed: "Este cartão não pôde ser desenhado.", denied: "Você não tem acesso a este cartão.",
		tooMuch: "Este gráfico tem pontos demais para o arquivo.",
	},
	"en": {
		page: "Page {page} of {pages}", data: "Data from ", filters: "Filters: ", none: "No filters", effect: "Filters",
		failed: "This card could not be drawn.", denied: "You do not have access to this card.",
		tooMuch: "This chart has too many points for the file.",
	},
	"es": {
		page: "Página {page} de {pages}", data: "Datos de ", filters: "Filtros: ", none: "Sin filtros", effect: "Filtros",
		failed: "No se pudo dibujar esta tarjeta.", denied: "No tiene acceso a esta tarjeta.",
		tooMuch: "Este gráfico tiene demasiados puntos para el archivo.",
	},
	"fr": {
		page: "Page {page} sur {pages}", data: "Données du ", filters: "Filtres : ", none: "Aucun filtre", effect: "Filtres",
		failed: "Impossible de dessiner cette carte.", denied: "Vous n’avez pas accès à cette carte.",
		tooMuch: "Ce graphique a trop de points pour le fichier.",
	},
}

// Result is what there is to say of a file.
type Result struct {
	Pages int
	Cards int
	// Failed are the cards with a warning in the place of their numbers.
	Failed int
	// Cut tells that a card has more rows than the workbook.
	Cut bool
}

// Write makes the PDF. After each card it tells how many are done, and stops when that fails.
// A card that cannot be drawn does not keep the others from the page, but without any there
// is no file.
func Write(ctx context.Context, b *Board, to io.Writer, tell func(done, total int) error) (*Result, error) {
	if Missing(ctx) {
		return nil, NoPDF()
	}
	d, err := b.draw(ctx, tell)
	if err != nil {
		return nil, err
	}
	d.result.Pages, err = services.From(ctx).Paper.Board(ctx, d.document(), to)
	if errors.Is(err, paper.ErrTooLarge) || errors.Is(err, paper.ErrTooLong) {
		err = errors.Join(err, api.Fail(http.StatusUnprocessableEntity, api.ExportTooLarge, "The dashboard is too large for a PDF file."))
	}

	return &d.result, err
}

// NoPDF is the answer where the programs for it are not installed.
func NoPDF() error {
	return api.Fail(http.StatusUnprocessableEntity, api.ExportNoPDF, "This installation cannot make PDF files: Typst, or the compiled frontend, is not installed.")
}

// drawer keeps what was drawn until the pages are made.
type drawer struct {
	*Board
	words    words
	reader   locale.Locale
	dress    *dress
	texts    *chart.Words
	files    map[string][]byte  // the pictures
	widths   map[string]float64 // of the ones in texts, as a part of the text
	zone     *time.Location
	tabs     map[string][]placed
	oldest   time.Time
	newest   time.Time
	left     int // of boardCells
	firstErr error
	result   Result
}

func (b *Board) draw(ctx context.Context, tell func(done, total int) error) (*drawer, error) {
	d := &drawer{Board: b, reader: tenant.Reader(ctx, b.Locale), words: said[b.Locale], tabs: map[string][]placed{}, files: map[string][]byte{}, widths: map[string]float64{}, left: boardCells}
	var err error
	if d.zone, err = tenant.Organization(ctx).Clock(); err != nil {
		return nil, err
	}
	customer, err := customers.Of(ctx, b.Document.Dashboard.CollectionID)
	if err != nil {
		return nil, err
	}
	if d.dress, err = dressed(ctx, customer, b.Theme, b.Document.Dashboard.ThemeID); err != nil {
		return nil, err
	}
	if !b.Embedded {
		if err := d.dress.sign(ctx); err != nil {
			return nil, err
		}
	}
	items := b.Document.Layout.Items
	texts := []chart.Text{}
	for _, item := range items {
		switch {
		case item.Note == nil:
		case item.Variant == dashboard.PictureNote:
			// What is in it is only read as text.
			texts = append(texts, chart.Text{Title: item.Text, URL: item.Note.URL})
		default:
			texts = append(texts, chart.Text{Title: item.Heading, Text: item.Text, Tone: item.Tone, URL: item.Note.URL})
		}
	}
	told, err := b.Document.Tell(ctx, d.reader, func(ctx context.Context, ulid string) (*boards.Drawing, error) {
		_, drawing, err := b.Card(ctx, ulid, nil)

		return drawing, err
	})
	if err != nil {
		return nil, err
	}
	if d.texts, err = say(ctx, chart.Asking{Locale: b.Locale, Filters: b.Filters, Values: b.Values, Texts: texts, Figures: told.Figures, Dress: d.dress.charts}); err != nil {
		return nil, err
	}
	total, done, cards, text := len(b.Document.Layout.Cards()), 0, 0, 0
	if err := tell(0, total); err != nil {
		return nil, err
	}
	for _, item := range items {
		var place *paper.Place
		if item.Note != nil {
			if place, err = d.note(ctx, item, d.texts.Texts[text]); err != nil {
				return nil, err
			}
			text++
			done += len(item.Spots)
		} else {
			if place, err = d.card(ctx, item); err != nil {
				return nil, err
			}
			cards++
			done += 1 + len(item.With)
		}
		if err := tell(done, total); err != nil {
			return nil, err
		}
		if place != nil {
			d.tabs[item.TabID] = append(d.tabs[item.TabID], placed{item.X, item.Y, item.W, item.H, *place})
		}
	}
	d.result.Cards = cards
	if cards > 0 && d.result.Failed == cards {
		return nil, d.firstErr
	}

	return d, nil
}

// note is nil for a link that the reader cannot open, and for what only does something on a screen.
func (d *drawer) note(ctx context.Context, item dashboard.Item, text chart.Paragraphs) (*paper.Place, error) {
	note := item.Note
	if note.Closed || note.Write != "" || note.Variant == dashboard.CodeNote {
		return nil, nil
	}
	place := &paper.Place{
		Kind: paper.Text, Variant: note.Variant, Title: text.Title, Paragraphs: text.Paragraphs, URL: text.URL, Color: text.Color, Fill: text.Fill,
	}
	if note.Dashboard != "" {
		place.URL = d.Studio + "/dashboards/" + note.Dashboard
	}
	switch note.Variant {
	case dashboard.PictureNote:
		return place, d.picture(ctx, place, item)
	case dashboard.SheetNote:
		place = &paper.Place{Kind: paper.Card, Title: text.Title}

		return place, d.pieces(ctx, place, item, note.Sheet.Table(), 0)
	case dashboard.LiveNote:
		place = &paper.Place{Kind: paper.Card, Title: text.Title}
		shown, err := live.Show(ctx, note.Live, d.Locale)
		if err != nil {
			place.Warning = d.words.failed

			return place, ctx.Err()
		}

		return place, d.pieces(ctx, place, item, shown.Block, 0)
	}
	for _, ulid := range note.TextPictures() {
		file, err := d.attached(ctx, ulid)
		if err != nil {
			return nil, err
		}
		if file != nil {
			d.widths["picture-"+ulid] = float64(file.Width) / float64(item.W*d.wide()/columns-gap)
		}
	}

	return place, nil
}

// attached reads a picture into the files. It is nil when it is not there any more.
func (d *drawer) attached(ctx context.Context, ulid string) (*models.Attachment, error) {
	file, err := appearance.Picture(ctx, &d.Document.Layout, ulid)
	if refused, ok := errors.AsType[*api.Error](err); ok && refused.Status == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d.files["picture-"+file.ULID] = file.Content

	return file, nil
}

// picture leaves the text in the place of one that is not there any more.
func (d *drawer) picture(ctx context.Context, place *paper.Place, item dashboard.Item) error {
	file, err := d.attached(ctx, item.Picture)
	if file == nil || err != nil {
		return err
	}
	place.Kind, place.File = paper.Image, "picture-"+file.ULID
	// It is never larger than itself, nor than its place.
	wide, high := float64(item.W*d.wide()/columns-gap), float64(item.H*(rowHeight+gap)-gap)
	place.Width = min(float64(file.Width), wide, high*float64(file.Width)/float64(max(file.Height, 1)))
	for _, spot := range item.Spots {
		if err := d.spot(ctx, place, spot); err != nil {
			return err
		}
	}

	return nil
}

// spot puts the number of a widget over a picture. One that cannot be read is a dash.
func (d *drawer) spot(ctx context.Context, place *paper.Place, spot dashboard.Spot) error {
	put := paper.Spot{X: spot.X / 100, Y: spot.Y / 100, Label: spot.Label, Text: "–", Size: 15, Ink: "#1b1f2a", Fill: "#ffffff"}
	switch spot.Size {
	case "small":
		put.Size = 11
	case "large":
		put.Size = 22
	}
	switch spot.Tone {
	case "dark":
		put.Ink, put.Fill = "#ffffff", "#1b1f2a"
	case "accent":
		put.Ink, put.Fill = "#ffffff", cmp.Or(d.dress.Brand.Accent, "#3565e8")
	}
	_, drawing, err := d.Card(ctx, spot.Widget, nil)
	if err == nil {
		var drawn *chart.Drawn
		drawn, err = services.From(ctx).Charts.Card(ctx, drawing.Block, chart.Look{Width: 200, Height: 100, Locale: d.Locale, Dress: d.dress.charts, Cells: 1})
		var pieces []struct {
			Items []struct {
				Value string `json:"value"`
			} `json:"items"`
		}
		if err == nil && json.Unmarshal(drawn.Pieces, &pieces) == nil && len(pieces) > 0 && len(pieces[0].Items) > 0 {
			put.Text = pieces[0].Items[0].Value
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		slog.WarnContext(ctx, "a number was not written over a picture", "dashboard", d.Document.Dashboard.ULID, "widget", spot.Widget, "error", err)
	}
	place.Spots = append(place.Spots, put)

	return nil
}

// others are the widgets of the same card that the reader may see.
func (d *drawer) others(ctx context.Context, with []dashboard.Source) []chart.Other {
	var others []chart.Other
	for _, source := range with {
		name, drawing, err := d.Card(ctx, source.Widget, d.Sorts[source.Widget])
		if err != nil {
			slog.WarnContext(ctx, "a card was drawn without one of its widgets", "dashboard", d.Document.Dashboard.ULID, "widget", source.Widget, "error", err)
			others = append(others, chart.Other{Name: name})

			continue
		}
		d.aged(drawing.Meta)
		others = append(others, chart.Other{Name: name, Block: drawing.Block})
	}

	return others
}

// card is nil for one that goes away without rows. A failure of the card is written on it,
// and only what stops the whole file is an error.
func (d *drawer) card(ctx context.Context, item dashboard.Item) (*paper.Place, error) {
	name, drawing, err := d.Card(ctx, item.Widget, d.Sorts[item.Widget])
	place := &paper.Place{Kind: paper.Card, Title: name}
	if err == nil {
		if drawing.Meta.RowCount == 0 && item.Style != nil && item.Style.HideEmpty {
			return nil, nil
		}
		if err = d.pieces(ctx, place, item, drawing.Block, rest(drawing)); err == nil && item.Style != nil && item.Style.Title != "" {
			place.Title = item.Style.Title
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err == nil {
		d.aged(drawing.Meta)

		return place, nil
	}

	d.result.Failed++
	if d.firstErr == nil {
		d.firstErr = err
	}
	switch refused, _ := errors.AsType[*api.Error](err); {
	case errors.Is(err, chart.ErrTooLarge):
		place.Warning = d.words.tooMuch
	case refused != nil && refused.Code == api.AuthForbidden:
		place.Title, place.Warning = "", d.words.denied
	default:
		place.Warning = d.words.failed
		if _, expected := errors.AsType[*failure.Error](err); refused == nil && !expected {
			slog.WarnContext(ctx, "a card was not drawn for a file", "dashboard", d.Document.Dashboard.ULID, "widget", item.Widget, "error", err)
		}
	}

	return place, nil
}

func (d *drawer) pieces(ctx context.Context, place *paper.Place, item dashboard.Item, card block.Block, rest int) error {
	var style *dashboard.CardStyle
	var others []chart.Other
	if item.Card != nil {
		style, others = item.Style, d.others(ctx, item.With)
	}
	drawn, err := services.From(ctx).Charts.Card(ctx, card, chart.Look{
		Width:  item.W*d.wide()/columns - around,
		Height: max(item.H*(rowHeight+gap)-gap-around-head, 140),
		Locale: d.Locale, Dress: d.dress.charts, Style: style, Cells: min(d.left, cardCells), Rest: rest,
		Name: place.Title, With: others,
	})
	if err != nil {
		return err
	}
	d.left = max(0, d.left-drawn.Cells)
	place.Pieces, place.Unit = drawn.Pieces, drawn.Unit
	if style != nil && style.HideTitle {
		place.Title = drawn.Title
	}
	table, isTable := card.(*block.Table)
	_, isPivot := card.(*block.Pivot)
	place.Long = isPivot || isTable && len(table.Rows.Cells) > longRows

	return nil
}

// rest is how many rows of the table are not in the drawing, or -1 when nobody counted them.
func rest(drawing *boards.Drawing) int {
	read := drawing.Meta.Table
	switch {
	case read == nil && drawing.Meta.Truncated:
		return -1
	case read == nil || !read.More:
		return 0
	case read.Rows == nil:
		return -1
	}

	return max(0, int(*read.Rows)-drawing.Meta.RowCount)
}

// aged keeps from when the numbers are. The ones of a copy are of when it was made.
func (d *drawer) aged(meta boards.Meta) {
	said := meta.GeneratedAt
	if meta.Prepared != nil && meta.MaterializedAt != nil {
		said = meta.MaterializedAt
	}
	if said == nil {
		return
	}
	at, err := time.Parse(time.RFC3339, *said)
	if err != nil {
		return
	}
	if d.oldest.IsZero() || at.Before(d.oldest) {
		d.oldest = at
	}
	if at.After(d.newest) {
		d.newest = at
	}
}

func (d *drawer) document() paper.Board {
	board := paper.Board{
		Title: d.Name, Lang: d.Locale[:2], Page: d.words.page, Scale: pageWide / boardWide,
		About: d.about(), Sections: []paper.Section{}, Brand: d.dress.Brand, Files: d.files, Pictures: d.widths,
	}
	if d.isText() {
		board.Upright, board.Scale = true, textWide/columnWide
	}
	add := func(title, id string) {
		if places := d.tabs[id]; len(places) > 0 {
			board.Sections = append(board.Sections, paper.Section{Title: title, Place: rows(places, 0, columns)})
		}
	}
	tabs := d.Document.Layout.Tabs
	if len(tabs) == 0 {
		add("", "")
	}
	for i, tab := range tabs {
		if i == 0 && tab.ID != "" {
			d.tabs[tab.ID] = append(d.tabs[tab.ID], d.tabs[""]...) // without a tab is in the first
		}
		add(tab.Title, tab.ID)
	}

	return board
}

func (d *drawer) about() []string {
	about := []string{}
	if !d.oldest.IsZero() {
		data := d.words.data + d.reader.Moment(d.oldest.In(d.zone))
		if d.newest.Sub(d.oldest) >= time.Minute {
			data += " – " + d.reader.Moment(d.newest.In(d.zone))
		}
		about = append(about, data)
	}
	if len(d.Document.Filters) == 0 {
		return about
	}
	filters := make([]string, len(d.texts.Filters))
	for i, filter := range d.texts.Filters {
		filters[i] = filter.Label + ": " + filter.Value
	}
	if len(filters) == 0 {
		return append(about, d.words.none)
	}

	return append(about, d.words.filters+strings.Join(filters, " · "))
}

// Reading is how the tables are read for a page.
func Reading() *boards.Reading { return &boards.Reading{Page: 1, Size: TableRows} }
