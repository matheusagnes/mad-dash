package prints

import (
	"cmp"
	"slices"

	"app/engine/dashboard"
	"app/engine/paper"
)

// The grid of the studio, in pixels (frontend/src/shared/layout/responsive.ts).
const (
	columns   = 12
	boardWide = 1200
	rowHeight = 72
	gap       = 12
	// around is what a card has besides its drawing, and head the name over it.
	around = 44
	head   = 38
	// pageWide is how many points a page has for the board.
	pageWide = 773.8

	// The same two of a document, which is one column.
	columnWide = 736
	textWide   = 481.9
)

// placed is a place with its cells of the grid.
type placed struct {
	x, y, w, h int
	paper.Place
}

func top(p placed) (from, to int)  { return p.y, p.y + p.h }
func side(p placed) (from, to int) { return p.x, p.x + p.w }

// split divides the places where a straight line passes between them.
func split(places []placed, along func(placed) (from, to int)) [][]placed {
	places = slices.Clone(places)
	slices.SortStableFunc(places, func(a, b placed) int {
		first, _ := along(a)
		second, _ := along(b)

		return cmp.Compare(first, second)
	})
	var groups [][]placed
	end := 0
	for _, place := range places {
		from, to := along(place)
		if len(groups) == 0 || from >= end {
			groups = append(groups, nil)
		}
		last := len(groups) - 1
		groups[last], end = append(groups[last], place), max(end, to)
	}

	return groups
}

// rows puts the places of a part of the grid on the page, as they are on the screen: rows of
// columns, that may have rows again.
func rows(places []placed, from, to int) paper.Place {
	place := paper.Place{Kind: paper.Rows}
	for _, row := range split(places, top) {
		place.Parts = append(place.Parts, beside(row, from, to))
	}

	return place
}

func beside(row []placed, from, to int) paper.Place {
	groups := split(row, side)
	if len(groups) == 1 && len(split(row, top)) > 1 {
		return rows(row, from, to)
	}
	place := paper.Place{Kind: paper.Columns}
	add := func(width int, part paper.Place) {
		if width > 0 {
			place.Widths, place.Parts = append(place.Widths, width), append(place.Parts, part)
		}
	}
	at := from
	for _, group := range groups {
		start, end := columns, 0
		for _, one := range group {
			start, end = min(start, one.x), max(end, one.x+one.w)
		}
		add(start-at, paper.Place{Kind: paper.Blank})
		at = end
		if len(group) == 1 {
			add(end-start, group[0].Place)

			continue
		}
		if len(groups) > 1 {
			add(end-start, rows(group, start, end))

			continue
		}
		// They cover each other, which the studio does not let anybody do.
		stack := paper.Place{Kind: paper.Rows}
		for _, one := range row {
			stack.Parts = append(stack.Parts, one.Place)
		}
		add(end-start, stack)
	}
	add(to-at, paper.Place{Kind: paper.Blank})

	return place
}

func (b *Board) isText() bool { return b.Document.Layout.Form == dashboard.DocumentForm }

// wide is how many pixels all the columns have on the screen.
func (b *Board) wide() int {
	if b.isText() {
		return columnWide
	}

	return boardWide
}
