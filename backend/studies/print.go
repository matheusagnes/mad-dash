package studies

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"

	"app/api"
	"app/engine/chart"
	"app/engine/locale"
	"app/engine/paper"
	"app/models"
	"app/prints"
	"app/services"
	"app/tenant"
)

// How large a chart is, in pixels, and how many points of the page each one has.
const (
	printWide, printHigh = 760, 380
	printScale           = 0.95
)

type words struct{ page, source, verified, incomplete, failed string }

var printed = map[string]words{
	"pt-BR": {"Página {page} de {pages}", "Fonte: ", "verificada", "Nem todas as linhas estão aqui.", "Este gráfico não pôde ser desenhado."},
	"en":    {"Page {page} of {pages}", "Source: ", "verified", "Not all of the rows are here.", "This chart could not be drawn."},
	"es":    {"Página {page} de {pages}", "Fuente: ", "verificada", "No están todas las filas.", "No se pudo dibujar este gráfico."},
	"fr":    {"Page {page} sur {pages}", "Source : ", "vérifiée", "Toutes les lignes ne sont pas ici.", "Impossible de dessiner ce graphique."},
}

// Print writes a PDF with the report first, and a page for each chart that the person may see.
func Print(ctx context.Context, study *models.Study, to io.Writer) error {
	if prints.Missing(ctx) {
		return prints.NoPDF()
	}
	pages, summary, err := Seen(ctx, study)
	if err != nil {
		return err
	}
	zone, err := tenant.Organization(ctx).Clock()
	if err != nil {
		return err
	}
	about, err := dashboardOf(ctx, study)
	if err != nil {
		return err
	}
	brand, dress, err := prints.Dress(ctx, about)
	if err != nil {
		return err
	}
	its, words := services.From(ctx), printed[study.Locale]
	board := paper.Board{Title: study.Title, Lang: study.Locale[:2], Page: words.page, Brand: brand, About: []string{}, Scale: printScale, Sections: []paper.Section{}}
	if study.Question != "" {
		board.About = append(board.About, study.Question)
	}
	if len(summary) > 0 {
		texts := make([]string, len(summary))
		for i, one := range summary {
			texts[i] = one.Text
		}
		place, err := plain(texts...)
		if err != nil {
			return err
		}
		board.Sections = append(board.Sections, paper.Section{Place: place})
	}
	for _, page := range pages {
		if page == nil {
			continue
		}
		card := paper.Place{Kind: paper.Card}
		drawn, err := its.Charts.Card(ctx, prints.Written(page.Block), chart.Look{
			Width: printWide, Height: printHigh, Locale: study.Locale, Dress: dress, Cells: 600, Rest: -1,
		})
		switch {
		case err != nil && ctx.Err() != nil:
			return err
		case err != nil:
			card.Warning = words.failed
		default:
			card.Pieces, card.Unit = drawn.Pieces, drawn.Unit
		}
		source, err := plain(sourceOf(page, words, tenant.Reader(ctx, study.Locale), zone))
		if err != nil {
			return err
		}
		parts := []paper.Place{card, source}
		if page.Text != "" {
			text, err := plain(page.Text)
			if err != nil {
				return err
			}
			parts = slices.Insert(parts, 0, text)
		}
		board.Sections = append(board.Sections, paper.Section{Title: page.Title, Place: paper.Place{Kind: paper.Rows, Parts: parts}})
	}
	if len(board.Sections) == 0 {
		return api.NotFound()
	}
	_, err = its.Paper.Board(ctx, board, to)
	if errors.Is(err, paper.ErrTooLarge) || errors.Is(err, paper.ErrTooLong) {
		err = errors.Join(err, api.Fail(http.StatusUnprocessableEntity, api.ExportTooLarge, "This is too large for a PDF file."))
	}

	return err
}

// dashboardOf is what a presentation is about. It is nil for a research, and once the dashboard is gone.
func dashboardOf(ctx context.Context, study *models.Study) (*models.Dashboard, error) {
	if study.DashboardULID == nil {
		return nil, nil
	}
	found, err := tenant.Query[models.Dashboard](ctx).WhereEq("ulid", *study.DashboardULID).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &found, err
}

// plain is text that is only text, whatever is in it.
func plain(texts ...string) (paper.Place, error) {
	type run struct {
		Text string `json:"text"`
	}
	type paragraph struct {
		Kind string `json:"kind"`
		Runs []run  `json:"runs"`
	}
	paragraphs := make([]paragraph, len(texts))
	for i, text := range texts {
		paragraphs[i] = paragraph{"paragraph", []run{{text}}}
	}
	written, err := json.Marshal(paragraphs)

	return paper.Place{Kind: paper.Text, Variant: "text", Paragraphs: written}, err
}

func sourceOf(page *models.StudyPage, words words, reader locale.Locale, zone *time.Location) string {
	parts := []string{words.source + page.Source.Name}
	if page.Source.Verified {
		parts[0] += " (" + words.verified + ")"
	}
	if page.GeneratedAt != nil {
		if at, err := time.Parse(time.RFC3339, *page.GeneratedAt); err == nil {
			parts = append(parts, reader.Moment(at.In(zone)))
		}
	}
	if page.Incomplete {
		parts = append(parts, words.incomplete)
	}

	return strings.Join(parts, " · ")
}
