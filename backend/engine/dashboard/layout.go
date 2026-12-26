// Package dashboard is what a dashboard says: where its cards go, which filters it has,
// what each filter does to each card, and what a click on a chart does.
package dashboard

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"app/engine/block"
	"app/engine/cells"
	"app/engine/failure"
	"app/engine/live"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/widget"
)

const (
	columns    = 12
	maxHeight  = 40
	MaxItems   = 60
	MaxTabs    = 10
	MaxFilters = 20
	maxOptions = 100
	maxLabel   = 120
	maxTab     = 60
	MaxNote    = 4000
	// A document has more texts than a dashboard, and longer ones. Its cards are as many.
	MaxParts   = 300
	MaxPassage = 20000
	MaxFigures = 40
	maxAddress = 2000

	// LinkNote is the variant of a note that takes the reader somewhere else.
	LinkNote = "link"
	// PictureNote shows a picture, which may take the reader somewhere too.
	PictureNote = "image"
	// ActionNote is a button that writes in a database, and RecordsNote a table to edit there.
	ActionNote  = "action"
	RecordsNote = "records"
	// SheetNote is a small spreadsheet that somebody writes in the dashboard.
	SheetNote = "sheet"
	// LiveNote shows quotes or the weather, which come from who publishes them.
	LiveNote = "live"

	// CodeNote is drawn by its own HTML, with scripts, in a frame.
	CodeNote = "html"

	maxLimits = 20
	maxAsked  = 20
)

// Layout is where the cards of a dashboard go. No tabs means a single one, without a bar.
type Layout struct {
	Tabs  []Tab  `json:"tabs"`
	Items []Item `json:"items"`
	// ManualFilters: nothing is asked again until the reader says that the filters are ready.
	ManualFilters bool `json:"manualFilters,omitzero"`
	// Width is fixed for a dashboard that does not get wider than a page, and empty for one that
	// takes the whole screen.
	Width string `json:"width,omitzero"`
	// FilterBar is side for a drawer, floating for a button that stays in sight, and empty for a
	// bar over the cards.
	FilterBar string `json:"filterBar,omitzero"`
	// Form is DocumentForm for a text with cards in it, one under the other.
	Form string `json:"form,omitzero"`
	// Figures are the questions that the texts take numbers from.
	Figures []Figure `json:"figures,omitzero"`
}

// DocumentForm is the form of a layout that reads as a page.
const DocumentForm = "document"

// Figure gives a name to a question, for the texts to tell its numbers: {{revenue.s1.total}}.
type Figure struct {
	Key    string `json:"key"`
	Widget string `json:"widget"`
	// Bindings are as in a card. The ones of the card are used when the question has one too.
	Bindings map[string]Binding `json:"bindings,omitzero"`
}

type Tab struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Icon  string `json:"icon,omitzero"`
}

// Item is one place in the grid. It holds a card or a note, never both.
type Item struct {
	*Card
	*Note
	X     int    `json:"x"`
	Y     int    `json:"y"`
	W     int    `json:"w"`
	H     int    `json:"h"`
	TabID string `json:"tabId,omitzero"` // empty for the first tab
}

// Card shows a widget.
type Card struct {
	Widget   string             `json:"widget"`
	Bindings map[string]Binding `json:"bindings,omitzero"` // by the key of the filter
	Style    *CardStyle         `json:"style,omitzero"`
}

// Note is a text in Markdown.
type Note struct {
	Kind    string `json:"kind"` // always text
	ID      string `json:"id"`
	Text    string `json:"text"`
	Variant string `json:"variant"`        // text, heading, callout, link, image, action, records, sheet, live, html
	Tone    string `json:"tone,omitzero"`  // of a callout: info, pos, warn, neg
	Heading string `json:"title,omitzero"` // of a callout, a link, an action, records, a sheet or a live card
	// Picture is the ULID of an attachment. The text says what is in it to who cannot see it.
	Picture string `json:"picture,omitzero"`
	// A link goes to another dashboard of the organization or to an https address.
	Dashboard string `json:"dashboard,omitzero"`
	URL       string `json:"url,omitzero"`
	// Write is what an action or the records write in. The dashboard only has the place: who may use
	// it is decided where it is set.
	Write string `json:"write,omitzero"`
	// Limits are columns that have the value of a filter, by the key of the filter.
	Limits map[string]string `json:"limits,omitzero"`
	// HTML is the code of a CodeNote, and Cards the widgets of the same dashboard whose answers it may
	// ask for, by the names that it calls them.
	HTML  string            `json:"html,omitzero"`
	Cards map[string]string `json:"cards,omitzero"`
	// Closed is for a link to a dashboard that the reader cannot open, for what they may not write,
	// and for code that nobody allowed. It is never stored.
	Closed bool `json:"closed,omitzero"`
	// Sheet is what somebody wrote. Whoever only looks has the Block, which is never stored.
	Sheet *cells.Sheet `json:"sheet,omitzero"`
	Block *block.Table `json:"block,omitzero"`
	Live  *live.Card   `json:"live,omitzero"`
}

// Binding says what a filter does to one card. Without one, the filter gives its value to
// the parameter that has its name.
type Binding struct {
	Target string `json:"target"`
	Field  string `json:"field,omitzero"`
	Op     string `json:"op,omitzero"`
	Param  string `json:"param,omitzero"` // empty for the name of the filter
}

// Targets of a binding.
const (
	ToField = "field"
	ToParam = "param"
	Ignore  = "ignore"
)

// CardStyle changes how a widget looks in one place only.
type CardStyle struct {
	Accent    string `json:"accent,omitzero"`
	Variant   string `json:"variant,omitzero"` // kpi, boxed
	Spark     string `json:"spark,omitzero"`   // line, area, none
	Columns   int    `json:"columns,omitzero"` // 1 to 6
	HideTitle bool   `json:"hideTitle,omitzero"`
	// HideEmpty takes the card away while its answer has no rows.
	HideEmpty bool `json:"hideEmpty,omitzero"`
}

// Icons a tab may have. The drawings are in frontend/src/shared/icons/tab-icons.ts.
var Icons = []string{
	"layout-dashboard", "trending-up", "shopping-cart", "store", "users", "user-check",
	"handshake", "wallet", "banknote", "percent", "target", "package", "truck", "map-pin",
	"building", "briefcase", "calendar", "clock", "chart-pie", "chart-bar", "chart-line",
	"table", "star", "flag",
}

var (
	ulid     = regexp.MustCompile(`\A[0-9a-z]{26}\z`)
	clientID = regexp.MustCompile(`\A[A-Za-z0-9_-]{1,64}\z`)
)

// Widgets are all the ones that the layout reads, each one once: the cards, and the ones that a
// text has a number of. Whatever decides who may read the dashboard asks for these.
func (l *Layout) Widgets() []string {
	ulids := l.Cards()
	for _, figure := range l.Figures {
		if !slices.Contains(ulids, figure.Widget) {
			ulids = append(ulids, figure.Widget)
		}
	}

	return ulids
}

// Cards are the widgets that are drawn, each one once.
func (l *Layout) Cards() []string {
	var ulids []string
	for _, item := range l.Items {
		if item.Card != nil {
			ulids = append(ulids, item.Card.Widget)
		}
	}

	return ulids
}

// Showing is the layout with other cards in the places of some.
func (l *Layout) Showing(others map[string]string) Layout {
	changed := *l
	changed.Items = slices.Clone(l.Items)
	for i, item := range changed.Items {
		if item.Card == nil {
			if len(item.Cards) > 0 {
				note := *item.Note
				note.Cards = maps.Clone(note.Cards)
				for name, card := range note.Cards {
					note.Cards[name] = cmp.Or(others[card], card)
				}
				changed.Items[i].Note = &note
			}

			continue
		}
		if other := others[item.Card.Widget]; other != "" {
			card := *item.Card
			card.Widget = other
			changed.Items[i].Card = &card
		}
	}
	changed.Figures = slices.Clone(l.Figures)
	for i, figure := range changed.Figures {
		if other := others[figure.Widget]; other != "" {
			changed.Figures[i].Widget = other
		}
	}

	return changed
}

// The size of a card that nobody placed: half of the width.
const (
	halfWidth  = 6
	halfHeight = 4
)

// Append puts a widget under what is in the first tab, or at its right when there is room,
// and tells whether it was not there yet.
func (l *Layout) Append(ulid string) bool {
	if slices.Contains(l.Cards(), ulid) {
		return false
	}
	card := Item{Card: &Card{Widget: ulid}, W: halfWidth, H: halfHeight}
	if l.Form == DocumentForm {
		l.Items = append(l.Items, card)
		l.settle()

		return true
	}
	if len(l.Tabs) > 0 {
		card.TabID = l.Tabs[0].ID
	}
	top := 0 // of the lowest row
	var there []Item
	for _, item := range l.Items {
		if item.TabID == card.TabID || item.TabID == "" {
			there = append(there, item)
			top, card.Y = max(top, item.Y), max(card.Y, item.Y+item.H)
		}
	}
	taken := func(item Item) bool { return item.X+item.W > halfWidth && item.Y+item.H > top }
	if len(there) > 0 && !slices.ContainsFunc(there, taken) {
		card.X, card.Y = halfWidth, top
	}
	l.Items = append(l.Items, card)

	return true
}

// Remove takes a widget away, from the texts too, and tells whether it was there.
func (l *Layout) Remove(ulid string) bool {
	before := len(l.Items) + len(l.Figures)
	l.Items = slices.DeleteFunc(l.Items, func(item Item) bool { return item.Card != nil && item.Card.Widget == ulid })
	l.Figures = slices.DeleteFunc(l.Figures, func(figure Figure) bool { return figure.Widget == ulid })

	return len(l.Items)+len(l.Figures) < before
}

// settle puts the items of a document one under the other, in the order that they have.
func (l *Layout) settle() {
	if l.Form != DocumentForm {
		return
	}
	top := 0
	for i := range l.Items {
		item := &l.Items[i]
		item.X, item.Y, item.W, item.TabID = 0, top, columns, ""
		top += item.H
	}
}

// cited finds the number that a text asks for: the name of a question, and which of its numbers.
var cited = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\.([A-Za-z0-9_.]+)\s*\}\}`)

// Cited are the numbers that the texts tell, by the key of the question.
func (l *Layout) Cited() map[string][]string {
	names := map[string][]string{}
	for _, item := range l.Items {
		if item.Note == nil {
			continue
		}
		for _, found := range cited.FindAllStringSubmatch(item.Heading+"\n"+item.Text, -1) {
			if !slices.Contains(names[found[1]], found[2]) {
				names[found[1]] = append(names[found[1]], found[2])
			}
		}
	}

	return names
}

// Unnamed are the keys that the texts take numbers from and that no figure has.
func (l *Layout) Unnamed() []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(l.Cited())), func(key string) bool {
		return slices.ContainsFunc(l.Figures, func(figure Figure) bool { return figure.Key == key })
	})
}

// Only leaves the card of a widget, in the whole width, and tells whether there is one.
func (l *Layout) Only(ulid string) bool {
	at := slices.IndexFunc(l.Items, func(item Item) bool { return item.Card != nil && item.Widget == ulid })
	if at < 0 {
		return false
	}
	item := l.Items[at]
	item.X, item.Y, item.W, item.TabID = 0, 0, columns, ""
	l.Tabs, l.Items, l.Figures, l.Form = []Tab{}, []Item{item}, nil, ""

	return true
}

// HidesEmpty tells whether the card of a widget goes away when there are no rows.
func (l *Layout) HidesEmpty(ulid string) bool {
	return slices.ContainsFunc(l.Items, func(item Item) bool {
		return item.Card != nil && item.Card.Widget == ulid && item.Style != nil && item.Style.HideEmpty
	})
}

// Bindings are what the filters do to a widget.
func (l *Layout) Bindings(ulid string) map[string]Binding {
	bindings, _ := l.bindings(ulid)

	return bindings
}

// bindings of a widget. There is at most one card for each, and one figure.
func (l *Layout) bindings(ulid string) (bindings map[string]Binding, placed bool) {
	for _, item := range l.Items {
		if item.Card != nil && item.Card.Widget == ulid {
			return item.Card.Bindings, true
		}
	}
	for _, figure := range l.Figures {
		if figure.Widget == ulid {
			return figure.Bindings, true
		}
	}

	return nil, false
}

// ParseLayout reads the decoded JSON of a layout. What makes no sense is left out and
// numbers go to the nearest place in the grid, but nothing is thrown away for being too
// much: whoever wrote it has to know.
func ParseLayout(value any) (Layout, error) {
	object, ok := asObject(value)
	layout := Layout{
		Tabs: []Tab{}, Items: []Item{}, ManualFilters: get[bool](object, "manualFilters"),
		Width:     oneOf(get[string](object, "width"), "fixed"),
		FilterBar: oneOf(get[string](object, "filterBar"), "side", "floating"),
		Form:      oneOf(get[string](object, "form"), DocumentForm),
	}
	if !ok {
		return layout, failure.New(failure.Invalid, "The layout must be an object ({tabs, items}).", failure.Details("field", "layout"))
	}

	most, longest := MaxItems, MaxNote
	if layout.Form == DocumentForm {
		most, longest = MaxParts, MaxPassage
	}
	tabs, err := list(object, "layout", "tabs", MaxTabs)
	if err != nil {
		return layout, err
	}
	if layout.Form == DocumentForm {
		tabs = nil
	}
	for _, value := range tabs {
		tab, ok := parseTab(value)
		if ok && !layout.hasTab(tab.ID) {
			layout.Tabs = append(layout.Tabs, tab)
		}
	}

	items, err := list(object, "layout", "items", most)
	if err != nil {
		return layout, err
	}
	seen, sheets := map[string]bool{}, 0
	for _, value := range items {
		item, name, err := parseItem(value, longest, most*maxHeight)
		if err != nil {
			return layout, err
		}
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		if item.Note != nil && item.Write != "" && layout.Form == DocumentForm {
			return layout, failure.New(failure.Invalid, "A document is for reading, and nothing in it writes in a database.", failure.Details("field", "layout.items.write"))
		}
		if item.Note != nil && item.Sheet != nil {
			if sheets++; sheets > cells.MaxSheets {
				return layout, tooMany("sheets", "layout.items", cells.MaxSheets)
			}
		}
		if !layout.hasTab(item.TabID) {
			item.TabID = "" // an unknown tab would hide the card
		}
		layout.Items = append(layout.Items, item)
	}
	if len(layout.Cards()) > MaxItems {
		return layout, tooMany("cards", "layout.items", MaxItems)
	}
	placed := layout.Cards()
	for _, item := range layout.Items {
		if item.Note != nil {
			maps.DeleteFunc(item.Cards, func(_, card string) bool { return !slices.Contains(placed, card) })
		}
	}
	layout.settle()

	return layout, layout.parseFigures(object)
}

// parseFigures leaves out the questions that no text names: whoever may not read one of them
// would lose the dashboard for nothing.
func (l *Layout) parseFigures(layout *ordered.Map) error {
	figures, err := list(layout, "layout", "figures", MaxFigures)
	if err != nil {
		return err
	}
	cited := l.Cited()
	keys, widgets := map[string]bool{}, map[string]bool{}
	for _, value := range figures {
		object, _ := asObject(value)
		figure := Figure{Key: identifier(object, "key"), Widget: strings.ToLower(get[string](object, "widget"))}
		if figure.Key == "" || !ulid.MatchString(figure.Widget) {
			return failure.New(failure.Invalid, "A figure needs a key and the widget that has its numbers.", failure.Details("field", "layout.figures"))
		}
		if keys[figure.Key] || widgets[figure.Widget] {
			return failure.New(failure.Invalid, fmt.Sprintf("The figure `%s` repeats a key or a widget.", figure.Key), failure.Details("field", "layout.figures"))
		}
		keys[figure.Key], widgets[figure.Widget] = true, true
		if figure.Bindings, err = parseBindings(object); err != nil {
			return err
		}
		if cited[figure.Key] != nil {
			l.Figures = append(l.Figures, figure)
		}
	}

	return nil
}

func (l *Layout) hasTab(id string) bool {
	return slices.ContainsFunc(l.Tabs, func(tab Tab) bool { return tab.ID == id })
}

func parseTab(value any) (Tab, bool) {
	object, _ := asObject(value)
	tab := Tab{
		ID:    get[string](object, "id"),
		Title: cut(strings.TrimSpace(get[string](object, "title")), maxTab),
		Icon:  oneOf(get[string](object, "icon"), Icons...),
	}

	return tab, clientID.MatchString(tab.ID)
}

// parseItem also gives what no other item may repeat, empty when there is nothing to show.
func parseItem(value any, longest, lowest int) (item Item, name string, err error) {
	object, _ := asObject(value)
	w := between(object, "w", columns/3, 1, columns)
	item = Item{
		X:     between(object, "x", 0, 0, columns-w),
		Y:     between(object, "y", 0, 0, lowest),
		W:     w,
		H:     between(object, "h", 4, 1, maxHeight),
		TabID: get[string](object, "tabId"),
	}

	switch kind, _ := object.Get("kind"); kind {
	case nil, "widget":
		card := &Card{Widget: strings.ToLower(get[string](object, "widget"))}
		if !ulid.MatchString(card.Widget) {
			return item, "", nil
		}
		card.Style = parseStyle(object)
		card.Bindings, err = parseBindings(object)
		item.Card = card

		return item, "widget " + card.Widget, err

	case "text":
		note, err := parseNote(object, longest)
		if err != nil {
			return item, "", err
		}
		text, _ := object.Get("text")
		if _, ok := text.(string); text != nil && !ok || !clientID.MatchString(note.ID) {
			return item, "", nil
		}
		item.Note = note

		return item, "note " + note.ID, nil
	}

	return item, "", nil
}

func parseNote(object *ordered.Map, longest int) (*Note, error) {
	note := &Note{
		Kind:    "text",
		ID:      get[string](object, "id"),
		Text:    cut(get[string](object, "text"), longest),
		Variant: oneOf(get[string](object, "variant"), "text", "heading", "callout", LinkNote, PictureNote, ActionNote, RecordsNote, SheetNote, LiveNote, CodeNote),
	}
	switch note.Variant {
	case "":
		note.Variant = "text"
	case "callout":
		note.Tone = oneOf(get[string](object, "tone"), "info", "pos", "warn", "neg")
		if note.Tone == "" {
			note.Tone = "info"
		}
		note.Heading = cut(strings.TrimSpace(get[string](object, "title")), maxLabel)
	case PictureNote:
		if note.Picture = strings.ToLower(get[string](object, "picture")); !ulid.MatchString(note.Picture) {
			return nil, failure.New(failure.Invalid, "There is no such picture.", failure.Details("field", "layout.items.picture"))
		}
		note.lead(object)
		if note.Dashboard != "" && note.URL != "" || !note.leadsWell() {
			return nil, failure.New(failure.Invalid,
				"A picture leads to a dashboard or to an address that begins with https://.", failure.Details("field", "layout.items.url"))
		}
	case SheetNote:
		note.Heading = cut(strings.TrimSpace(get[string](object, "title")), maxLabel)
		written, _ := object.Get("sheet")
		var err error
		if note.Sheet, err = cells.Parse(written, "layout.items.sheet"); err != nil {
			return nil, err
		}
	case LiveNote:
		note.Heading = cut(strings.TrimSpace(get[string](object, "title")), maxLabel)
		written, _ := object.Get("live")
		var err error
		if note.Live, err = live.Parse(written, "layout.items.live"); err != nil {
			return nil, err
		}
	case LinkNote:
		note.Heading = cut(strings.TrimSpace(get[string](object, "title")), maxLabel)
		note.lead(object)
		if note.Heading == "" || (note.Dashboard == "") == (note.URL == "") || !note.leadsWell() {
			return nil, failure.New(failure.Invalid,
				"A link needs a title, and either a dashboard or an address that begins with https://.", failure.Details("field", "layout.items.url"))
		}
	case CodeNote:
		note.Heading = cut(strings.TrimSpace(get[string](object, "title")), maxLabel)
		if note.HTML = get[string](object, "html"); len(note.HTML) > widget.MaxHTML {
			return nil, failure.New(failure.Invalid, fmt.Sprintf("The code of a card has at most %d bytes.", widget.MaxHTML), failure.Details("field", "layout.items.html"))
		}
		cards, _ := object.Get("cards")
		for name, card := range ordered.Entries(cards) {
			card, _ := card.(string)
			if card = strings.ToLower(card); len(note.Cards) == maxAsked || !clientID.MatchString(name) || !ulid.MatchString(card) {
				return nil, failure.New(failure.Invalid, "Each name is of one card.", failure.Details("field", "layout.items.cards"))
			}
			if note.Cards == nil {
				note.Cards = map[string]string{}
			}
			note.Cards[name] = card
		}
	case ActionNote, RecordsNote:
		note.Heading = cut(strings.TrimSpace(get[string](object, "title")), maxLabel)
		if note.Write = strings.ToLower(get[string](object, "write")); !ulid.MatchString(note.Write) {
			return nil, failure.New(failure.Invalid, "Choose the table or the procedure to write.", failure.Details("field", "layout.items.write"))
		}
		limits, _ := object.Get("limits")
		for key, column := range ordered.Entries(limits) {
			column, _ := column.(string)
			if len(note.Limits) == maxLimits || !clientID.MatchString(key) || !model.IsIdentifier(column) {
				return nil, failure.New(failure.Invalid, "Each filter chooses one column.", failure.Details("field", "layout.items.limits"))
			}
			if note.Limits == nil {
				note.Limits = map[string]string{}
			}
			note.Limits[key] = column
		}
	}

	return note, nil
}

// Codes are what its notes run.
func (l *Layout) Codes() []string {
	var codes []string
	for _, item := range l.Items {
		if item.Note != nil && item.HTML != "" {
			codes = append(codes, item.HTML)
		}
	}

	return codes
}

// CloseCodes leaves out the code that does not run, and the widgets that the reader does not get.
func (l *Layout) CloseCodes(runs func(code string) bool) {
	l.Items = slices.Clone(l.Items)
	for i := range l.Items {
		if note := l.Items[i].Note; note != nil && note.HTML != "" && !runs(note.HTML) {
			l.Items[i].Note = &Note{Kind: note.Kind, ID: note.ID, Variant: note.Variant, Closed: true}
		}
	}
}

// Writes are the tables and procedures that its notes write in.
func (l *Layout) Writes() []string {
	var ulids []string
	for _, item := range l.Items {
		if item.Note != nil && item.Write != "" && !slices.Contains(ulids, item.Write) {
			ulids = append(ulids, item.Write)
		}
	}

	return ulids
}

// WithoutWrites is for a copy, which may be of the data of somebody else.
func (l *Layout) WithoutWrites() {
	l.Items = slices.DeleteFunc(slices.Clone(l.Items), func(item Item) bool { return item.Note != nil && item.Write != "" })
}

// CloseWrites leaves nothing about what somebody may not write.
func (l *Layout) CloseWrites(open func(ulid string) bool) {
	l.Items = slices.Clone(l.Items)
	for i := range l.Items {
		if note := l.Items[i].Note; note != nil && note.Write != "" && !open(note.Write) {
			l.Items[i].Note = &Note{Kind: note.Kind, ID: note.ID, Variant: note.Variant, Closed: true}
		}
	}
}

func (n *Note) lead(object *ordered.Map) {
	n.Dashboard, n.URL = strings.ToLower(get[string](object, "dashboard")), strings.TrimSpace(get[string](object, "url"))
}

func (n *Note) leadsWell() bool {
	return (n.Dashboard == "" || ulid.MatchString(n.Dashboard)) && (n.URL == "" || isSecure(n.URL))
}

// Calculated is the layout with the results of its sheets. Whoever cannot change it does not
// receive the formulas.
func (l *Layout) Calculated(mayChange bool) Layout {
	shown := *l
	shown.Items = slices.Clone(l.Items)
	for i, item := range shown.Items {
		if item.Note == nil || item.Sheet == nil {
			continue
		}
		note := *item.Note
		note.Block = note.Sheet.Table()
		if !mayChange {
			note.Sheet = nil
		}
		shown.Items[i].Note = &note
	}

	return shown
}

// Pictures are the ones that its notes show.
func (l *Layout) Pictures() []string {
	var ulids []string
	for _, item := range l.Items {
		if item.Note != nil && item.Picture != "" {
			ulids = append(ulids, item.Picture)
		}
	}

	return ulids
}

// WithoutPictures is for a place that cannot have them.
func (l *Layout) WithoutPictures() {
	l.Items = slices.DeleteFunc(slices.Clone(l.Items), Item.isPicture)
	l.settle()
}

// PicturesOf puts the pictures of another layout, and what writes, after what they were after in it.
func (l *Layout) PicturesOf(other *Layout) {
	for i, item := range other.Items {
		if !item.isPicture() && (item.Note == nil || item.Write == "") {
			continue
		}
		if !l.hasTab(item.TabID) {
			item.TabID = ""
		}
		at := 0
		for _, before := range other.Items[:i] {
			if place := slices.IndexFunc(l.Items, before.isSame); place >= at {
				at = place + 1
			}
		}
		l.Items = slices.Insert(l.Items, at, item)
	}
	l.settle()
}

func (i Item) isPicture() bool { return i.Note != nil && i.Picture != "" }

// isSame tells whether both are the same card or the same note, wherever they are.
func (i Item) isSame(other Item) bool {
	if i.Card != nil && other.Card != nil {
		return i.Card.Widget == other.Card.Widget
	}

	return i.Note != nil && other.Note != nil && i.Note.ID == other.Note.ID
}

// isSecure tells whether an address may be a link. One with a name and a password would send
// them to whoever clicks. The value of a filter may be anywhere after the site, and never
// choose the site.
func isSecure(address string) bool {
	at, err := url.Parse(address)

	return err == nil && len(address) <= maxAddress && strings.EqualFold(at.Scheme, "https") && at.Host != "" && !strings.Contains(at.Host, "{") && at.User == nil
}

// Links are the dashboards that its notes lead to.
func (l *Layout) Links() []string {
	var ulids []string
	for _, item := range l.Items {
		if item.Note != nil && item.Dashboard != "" && !slices.Contains(ulids, item.Dashboard) {
			ulids = append(ulids, item.Dashboard)
		}
	}

	return ulids
}

// CloseLinks leaves nothing about the dashboards that somebody cannot open, not even what
// the author calls them.
func (l *Layout) CloseLinks(open func(ulid string) bool) {
	l.Items = slices.Clone(l.Items)
	for i := range l.Items {
		if note := l.Items[i].Note; note != nil && note.Dashboard != "" && !open(note.Dashboard) {
			// A picture stays, for it says nothing about where it led.
			if closed := *note; note.Picture != "" {
				closed.Dashboard = ""
				l.Items[i].Note = &closed
			} else {
				l.Items[i].Note = &Note{Kind: note.Kind, ID: note.ID, Variant: note.Variant, Closed: true}
			}
		}
	}
	// Nor the numbers that were in their names.
	cited := l.Cited()
	l.Figures = slices.DeleteFunc(slices.Clone(l.Figures), func(figure Figure) bool { return cited[figure.Key] == nil })
}

func parseStyle(item *ordered.Map) *CardStyle {
	object := get[*ordered.Map](item, "style")
	if object == nil {
		return nil
	}
	style := CardStyle{
		Accent:    widget.SafeColor(get[string](object, "accent")),
		Variant:   oneOf(get[string](object, "variant"), "kpi", "boxed"),
		Spark:     oneOf(get[string](object, "spark"), "line", "area", "none"),
		HideTitle: get[bool](object, "hideTitle"),
		HideEmpty: get[bool](object, "hideEmpty"),
	}
	if columns, _ := object.Get("columns"); columns != nil {
		style.Columns = between(object, "columns", 0, 1, 6)
	}
	if style == (CardStyle{}) {
		return nil
	}

	return &style
}

// parseBindings keeps a binding that points nowhere: without it, the card would show
// everything as if the filter had been applied. It is refused when somebody uses it.
func parseBindings(item *ordered.Map) (map[string]Binding, error) {
	object := get[*ordered.Map](item, "bindings")
	if object == nil {
		return nil, nil
	}
	// A deleted filter leaves its bindings behind, so there can be more than filters.
	if object.Len() > 5*MaxFilters {
		return nil, tooMany("bindings", "layout.items.bindings", 5*MaxFilters)
	}
	bindings := map[string]Binding{}
	for key, value := range object.All() {
		object, _ := asObject(value)
		binding := Binding{
			Target: oneOf(get[string](object, "target"), ToField, ToParam, Ignore),
			Field:  identifier(object, "field"),
			Op:     get[string](object, "op"),
			Param:  identifier(object, "param"),
		}
		if binding.Target == "" || !model.IsIdentifier(key) {
			continue
		}
		if binding.Op != "" && !slices.Contains(model.FilterOps, binding.Op) {
			return nil, failure.New(failure.Invalid,
				fmt.Sprintf("Unknown op in the binding of filter '%s'. Use one of: %s.", key, strings.Join(model.FilterOps, ", ")),
				failure.Details("field", "layout.items.bindings."+key+".op"))
		}
		bindings[key] = binding
	}
	if len(bindings) == 0 {
		return nil, nil
	}

	return bindings, nil
}

// asObject takes an empty list for an empty object, which is what ordered.Decode makes of
// it. The map is never nil.
func asObject(value any) (*ordered.Map, bool) {
	if object, ok := value.(*ordered.Map); ok {
		return object, true
	}
	items, ok := value.([]any)

	return &ordered.Map{}, ok && len(items) == 0
}

// get is the zero of the type when the value is missing or of another type.
func get[T any](object *ordered.Map, key string) T {
	value, _ := object.Get(key)
	typed, _ := value.(T)

	return typed
}

func list(object *ordered.Map, of, key string, most int) ([]any, error) {
	items := get[[]any](object, key)
	if len(items) > most {
		return nil, tooMany(key, of+"."+key, most)
	}

	return items, nil
}

func tooMany(what, field string, most int) error {
	return failure.New(failure.Invalid, fmt.Sprintf("Too many %s (max %d).", what, most), failure.Details("field", field))
}

func identifier(object *ordered.Map, key string) string {
	if name := get[string](object, key); model.IsIdentifier(name) {
		return name
	}

	return ""
}

func between(object *ordered.Map, key string, missing, low, high int) int {
	value, _ := object.Get(key)
	n := float64(missing)
	switch value := value.(type) {
	case int64:
		n = float64(value)
	case float64:
		n = value
	}

	return int(math.Max(float64(low), math.Min(float64(high), n)))
}

func oneOf(value string, allowed ...string) string {
	if slices.Contains(allowed, value) {
		return value
	}

	return ""
}

func cut(text string, most int) string {
	if len(text) <= most {
		return text
	}
	if runes := []rune(text); len(runes) > most {
		return string(runes[:most])
	}

	return text
}
