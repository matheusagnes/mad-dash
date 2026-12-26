package studies

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"go.laravel.com/db"

	"app/api"
	"app/boards"
	"app/content"
	"app/engine/insight"
	"app/engine/llm"
	"app/engine/ordered"
	"app/models"
	"app/tenant"
	"app/tools"
)

var (
	//go:embed plan.md
	planning string
	//go:embed research.md
	researching string
	//go:embed report.md
	reporting string
	//go:embed present.md
	presenting string
	//go:embed numbers.md
	numbers string
)

// What a chart may have for the model to read, and rows of a table in a page.
const maxSeries, maxPoints, tableRows = 6, 12, 20

// perQuestion are the charts that one question of the plan may give.
const perQuestion = 2

func schema(properties map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "required": append([]string{}, required...), "additionalProperties": false}
}

func texts(description string, most int) map[string]any {
	return map[string]any{"type": "array", "description": description, "minItems": 1, "maxItems": most, "items": map[string]any{"type": "string"}}
}

func said(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

// read gives the arguments of a function, or an error that the model can mend.
func read(sent jsontext.Value, into any) error {
	if err := json.Unmarshal(sent, into, json.MatchCaseInsensitiveNames(true)); err != nil {
		return wrong("The arguments do not follow the schema.")
	}

	return nil
}

func wrong(message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, message)
}

// plan asks for the questions that would answer the one of the person, for them to agree with.
func (w *worker) plan(ctx context.Context) error {
	plan := []string{}
	err := w.ask(ctx, job{
		instructions: planning, reads: true,
		document: map[string]any{"language": w.study.Locale, "question": w.study.Question},
		functions: []function{{
			Function: llm.Function{Name: "propose_plan", Description: "The questions to look into, for the person to agree with.", Schema: schema(map[string]any{
				"title": said("A short title for the research, without numbers."), "questions": texts("One question for each chart, from the most important.", MaxPlan),
			}, "title", "questions")},
			run: func(_ context.Context, sent jsontext.Value) (any, bool, error) {
				var proposed struct {
					Title     string
					Questions []string
				}
				if err := read(sent, &proposed); err != nil {
					return nil, false, err
				}
				if plan = Tidy(proposed.Questions); len(plan) == 0 || len(plan) > MaxPlan {
					return nil, false, wrong("Send from 1 to " + strconv.Itoa(MaxPlan) + " questions.")
				}
				if title := titled(proposed.Title); title != "" {
					w.study.Title = title
				}

				return "The person will look at it.", true, nil
			},
		}},
	})
	if err != nil {
		return err
	}
	if len(plan) == 0 {
		return api.Fail(http.StatusUnprocessableEntity, api.AIStudyUnplanned, "The model gave no plan.")
	}

	return w.save(ctx, db.Values{"plan": db.NewJSON(plan), "title": w.study.Title})
}

// sketch is a chart that was drawn, and what may be told of it.
type sketch struct {
	page    models.StudyPage
	figures insight.Figures
}

// drawn is what the model reads of a chart.
type drawn struct {
	Chart      string         `json:"chart"`
	Name       string         `json:"name"`
	Series     []insight.Told `json:"series"`
	Rows       int            `json:"rows"`
	Incomplete bool           `json:"incomplete,omitzero"`
	Note       string         `json:"note,omitzero"`
}

// draw asks the database for a chart, as the person sees it.
func (w *worker) draw(ctx context.Context, source models.StudySource, filters map[string]any) (*drawn, error) {
	if w.study.Queries >= w.settings.Queries {
		return nil, outOfChecks
	}
	card, request, err := open(ctx, w.may, &source)
	if err != nil {
		return nil, err
	}
	trust := []models.Verification{}
	if card.Dataset != nil {
		trust = append(trust, card.Dataset.Verification)
	}
	if request.Dashboard != nil {
		trust = append(trust, request.Dashboard.Verification)
	}
	if err := content.MustBeTrusted(ctx, trust...); err != nil {
		return nil, err
	}
	scope, err := scopeOf(ctx, card)
	if err != nil {
		return nil, err
	}
	w.study.Queries++
	request.Sent.Filters = filters
	drawing, err := card.Draw(ctx, request)
	if err != nil {
		return nil, err
	}
	block, err := json.Marshal(drawing.Block)
	if err != nil {
		return nil, err
	}
	source.Verified = verified(card, request.Dashboard)
	if source.Name = card.Name; source.Widget == "" {
		source.Name = card.Dataset.Name
	}
	answer := drawing.Answer()
	if drawing.Meta.Table != nil && drawing.Meta.Table.More {
		answer.Truncated = true
	}
	made := &sketch{figures: insight.Figures{}, page: models.StudyPage{
		Title: card.Name, Block: block, Source: source, GeneratedAt: drawing.Meta.GeneratedAt, Rows: drawing.Meta.RowCount,
		Incomplete: answer.Truncated || answer.CellsCut, Scope: scope,
	}}
	series := insight.FiguresOf(answer, w.reader, maxSeries, maxPoints)
	for _, one := range series {
		maps.Copy(made.figures, one.Figures)
	}
	w.charts = append(w.charts, made)
	shown := &drawn{Chart: "c" + strconv.Itoa(len(w.charts)), Name: source.Name, Series: series, Rows: made.page.Rows, Incomplete: made.page.Incomplete}
	switch {
	case made.page.Rows == 0:
		shown.Note = "It has no rows."
	case len(series) == 0:
		shown.Note = "It has no figures to tell. Write about it without numbers, or draw it in another way."
	}

	return shown, nil
}

// chartOf finds one by the name that draw gave it.
func (w *worker) chartOf(name string) (*sketch, error) {
	for i, made := range w.charts {
		if name == "c"+strconv.Itoa(i+1) {
			return made, nil
		}
	}

	return nil, wrong("There is no chart " + strconv.Quote(name) + ". Use the name that came with it.")
}

// letters are the most of a title and of a text.
const maxHeading, maxText = 160, 900

// write checks a page about a chart.
func (made *sketch) write(title, text string) (page models.StudyPage, err error) {
	page = made.page
	if page.Title, err = tell(title, made.figures, maxHeading); err != nil {
		return page, err
	}
	page.Text, err = tell(text, made.figures, maxText)

	return page, err
}

func tell(text string, figures insight.Figures, most int) (string, error) {
	told, err := insight.Tell(text, figures)
	switch size := len([]rune(told)); {
	case err != nil:
		return "", err
	case size == 0:
		return "", wrong("Write a title and a text.")
	case size > most:
		return "", wrong("It is too long: " + strconv.Itoa(most) + " letters at most.")
	}

	return told, nil
}

// research looks into each question of the plan, and then writes about all of it.
func (w *worker) research(ctx context.Context) error {
	instructions := researching + "\n\n" + numbers + "\n\n" + reference("widget-spec")
	var ended error
	for i, question := range w.study.Plan.V {
		known := []map[string]string{}
		for _, page := range w.study.Pages.V {
			known = append(known, map[string]string{"title": page.Title, "text": page.Text})
		}
		found := 0
		err := w.ask(ctx, job{
			instructions: instructions, reads: true,
			document: map[string]any{
				"language": w.study.Locale, "research": w.study.Question, "question": question, "today": w.today(ctx),
				"chartsLeft": w.settings.Queries - w.study.Queries, "foundBefore": known,
			},
			functions: []function{w.drawing(), w.finding(&found)},
		})
		if err != nil {
			return w.kept(ctx, err)
		}
		if w.study.Queries >= w.settings.Queries && i < len(w.study.Plan.V)-1 {
			ended = outOfChecks

			break
		}
	}
	if len(w.study.Pages.V) == 0 {
		return ended
	}
	slices.SortStableFunc(w.study.Pages.V, func(a, b models.StudyPage) int { return cmp.Compare(b.Score, a.Score) })
	if err := w.savePages(ctx); err != nil {
		return err
	}
	if err := w.report(ctx); err != nil {
		return w.kept(ctx, err)
	}

	return ended
}

// kept is an error that does not matter as much as what is already there.
func (w *worker) kept(ctx context.Context, err error) error {
	if len(w.study.Pages.V) > 0 {
		slices.SortStableFunc(w.study.Pages.V, func(a, b models.StudyPage) int { return cmp.Compare(b.Score, a.Score) })

		return cmp.Or(w.savePages(context.WithoutCancel(ctx)), err)
	}

	return err
}

func (w *worker) today(ctx context.Context) string {
	day, err := tenant.Today(ctx)
	if err != nil {
		return ""
	}

	return day.Format("2006-01-02")
}

func (w *worker) savePages(ctx context.Context) error {
	return w.save(ctx, db.Values{"pages": w.study.Pages, "queries": w.study.Queries})
}

func (w *worker) drawing() function {
	return function{
		Function: llm.Function{
			Name: "draw_chart",
			Description: "Draw a chart of a model, or a saved widget, and get its figures. Send `dataset`, `kind` and `spec`, or `widget`. " +
				"It counts against the limit of queries.",
			Schema: schema(map[string]any{
				"dataset": said("The ulid of a model."), "kind": map[string]any{"type": "string", "enum": kinds},
				"spec":   map[string]any{"type": "object", "description": "As in mad-dash://reference/widget-spec."},
				"widget": said("The ulid of a widget, in place of the others."), "dashboard": said("The ulid of the dashboard where the widget is, when it is on one."),
			}),
		},
		run: func(ctx context.Context, sent jsontext.Value) (any, bool, error) {
			var asked struct {
				Dataset, Kind, Widget, Dashboard string
				Spec                             jsontext.Value
			}
			if err := read(sent, &asked); err != nil {
				return nil, false, err
			}
			source := models.StudySource{Widget: asked.Widget, Dashboard: asked.Dashboard}
			if asked.Widget == "" {
				if asked.Dataset == "" || !slices.Contains(kinds, asked.Kind) {
					return nil, false, wrong("Send dataset, kind and spec, or widget. The kind is model or pivot.")
				}
				spec, err := document(asked.Spec)
				if err != nil {
					return nil, false, err
				}
				source = models.StudySource{Dataset: asked.Dataset, Kind: asked.Kind, Spec: spec}
			}
			shown, err := w.draw(ctx, source, nil)
			if err == outOfChecks {
				err = wrong("There are no charts left. Save what you have, or end.")
			}

			return shown, false, err
		},
	}
}

// document is an object, which some models write as a text.
func document(sent jsontext.Value) (jsontext.Value, error) {
	text := ""
	if sent.Kind() == '"' && json.Unmarshal(sent, &text) == nil {
		sent = jsontext.Value(text)
	}
	if read, err := ordered.Decode(sent); err == nil {
		if _, isObject := read.(*ordered.Map); isObject {
			return sent, nil
		}
	}

	return nil, wrong("The spec must be a JSON object.")
}

func (w *worker) finding(found *int) function {
	return function{
		Function: llm.Function{
			Name:        "save_finding",
			Description: "Keep a chart that answers the question, with what it says.",
			Schema: schema(map[string]any{
				"chart": said("The name of the chart, such as c1."), "title": said("What it shows, in one line."),
				"text":  said("Two or three sentences about what the chart says."),
				"score": map[string]any{"type": "integer", "minimum": 0, "maximum": 10, "description": "How much it helps to answer the research."},
				"why":   said("One sentence about the score."),
			}, "chart", "title", "text", "score", "why"),
		},
		run: func(ctx context.Context, sent jsontext.Value) (any, bool, error) {
			var asked struct {
				Chart, Title, Text, Why string
				Score                   float64
			}
			if err := read(sent, &asked); err != nil {
				return nil, false, err
			}
			made, err := w.chartOf(asked.Chart)
			if err != nil {
				return nil, false, err
			}
			page, err := made.write(asked.Title, asked.Text)
			if err != nil {
				return nil, false, err
			}
			if page.Why, err = tell(asked.Why, made.figures, maxText); err != nil {
				return nil, false, err
			}
			page.Score = int(min(max(asked.Score, 0), 10))
			w.study.Pages.V = append(w.study.Pages.V, page)
			*found++

			return "Saved.", *found == perQuestion, w.savePages(ctx)
		},
	}
}

// report writes the text about all of the pages, and says which ones each part is about.
func (w *worker) report(ctx context.Context) error {
	type finding struct {
		Finding int             `json:"finding"`
		Title   string          `json:"title"`
		Text    string          `json:"text"`
		Score   int             `json:"score"`
		Figures insight.Figures `json:"figures"`
	}
	findings, figures := []finding{}, insight.Figures{}
	for i, page := range w.study.Pages.V {
		of := w.figuresOf(&page).Under("f" + strconv.Itoa(i+1))
		maps.Copy(figures, of)
		findings = append(findings, finding{i + 1, page.Title, page.Text, page.Score, of})
	}
	paragraph := schema(map[string]any{
		"text": said("One paragraph."), "findings": map[string]any{"type": "array", "minItems": 1, "items": map[string]any{"type": "integer"}},
	}, "text", "findings")

	return w.ask(ctx, job{
		instructions: reporting + "\n\n" + numbers,
		document:     map[string]any{"language": w.study.Locale, "question": w.study.Question, "findings": findings},
		functions: []function{{
			Function: llm.Function{Name: "write_report", Description: "The report, from the answer to the details.", Schema: schema(map[string]any{
				"paragraphs": map[string]any{"type": "array", "minItems": 1, "maxItems": maxParagraphs, "items": paragraph},
			}, "paragraphs")},
			run: func(ctx context.Context, sent jsontext.Value) (any, bool, error) {
				var asked struct {
					Paragraphs []struct {
						Text     string
						Findings []int
					}
				}
				if err := read(sent, &asked); err != nil {
					return nil, false, err
				}
				if len(asked.Paragraphs) == 0 || len(asked.Paragraphs) > maxParagraphs {
					return nil, false, wrong("Write from 1 to " + strconv.Itoa(maxParagraphs) + " paragraphs.")
				}
				summary := []models.StudyParagraph{}
				for _, one := range asked.Paragraphs {
					text, err := tell(one.Text, figures, maxText)
					if err != nil {
						return nil, false, err
					}
					if len(one.Findings) == 0 || slices.ContainsFunc(one.Findings, func(n int) bool { return n < 1 || n > len(findings) }) {
						return nil, false, wrong("Each paragraph says which findings it is about, by their numbers.")
					}
					slices.Sort(one.Findings)
					summary = append(summary, models.StudyParagraph{Text: text, Pages: slices.Compact(one.Findings)})
				}

				return "Saved.", true, w.save(ctx, db.Values{"summary": db.NewJSON(summary)})
			},
		}},
	})
}

const maxParagraphs = 6

// figuresOf are the ones of the chart of a page.
func (w *worker) figuresOf(page *models.StudyPage) insight.Figures {
	for _, made := range w.charts {
		if slices.Equal(made.page.Block, page.Block) {
			return made.figures
		}
	}

	return insight.Figures{}
}

func reference(name string) string {
	for _, one := range tools.References {
		if one.Name == name {
			return one.Text()
		}
	}

	return ""
}

// present tells what a dashboard shows, with a slide for each card that matters.
func (w *worker) present(ctx context.Context) error {
	board, err := content.Find[models.Dashboard](ctx, w.may, *w.study.DashboardULID)
	if err != nil {
		return err
	}
	document, err := boards.Open(ctx, w.may, board, false)
	if err != nil {
		return err
	}
	decoded, err := ordered.Decode([]byte(w.study.Filters))
	if err != nil {
		return err
	}
	filters := map[string]any{}
	for name, value := range ordered.Entries(decoded) {
		filters[name] = value
	}
	var ended error
	cards := []*drawn{}
	for _, ulid := range document.Layout.Widgets() {
		if len(cards) == maxCards {
			break
		}
		shown, err := w.draw(ctx, models.StudySource{Widget: ulid, Dashboard: board.ULID}, filters)
		if err == outOfChecks {
			ended = outOfChecks

			break
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		// One that cannot be drawn, or that the person may not see, is not told.
		if err != nil && !gone(err) {
			return err
		}
		if err == nil && shown.Rows > 0 {
			cards = append(cards, shown)
		}
	}
	if len(cards) == 0 {
		return ended
	}
	slide := schema(map[string]any{
		"chart": said("The name of the chart, such as c1."), "title": said("What it says, in one line."), "text": said("One to three sentences."),
	}, "chart", "title", "text")
	published := document.Published()
	err = w.ask(ctx, job{
		instructions: presenting + "\n\n" + numbers,
		document: map[string]any{
			"language": w.study.Locale, "dashboard": published.Name, "description": published.Description, "wish": w.study.Question, "charts": cards,
		},
		functions: []function{{
			Function: llm.Function{Name: "write_slides", Description: "The slides, in the order that tells the story.", Schema: schema(map[string]any{
				"title": said("Of the presentation, without numbers."), "slides": map[string]any{"type": "array", "minItems": 1, "maxItems": maxCards, "items": slide},
			}, "title", "slides")},
			run: func(ctx context.Context, sent jsontext.Value) (any, bool, error) {
				var asked struct {
					Title  string
					Slides []struct{ Chart, Title, Text string }
				}
				if err := read(sent, &asked); err != nil {
					return nil, false, err
				}
				if len(asked.Slides) == 0 || len(asked.Slides) > maxCards {
					return nil, false, wrong("Write from 1 to " + strconv.Itoa(maxCards) + " slides.")
				}
				title, err := tell(asked.Title, insight.Figures{}, maxHeading)
				if err != nil {
					return nil, false, err
				}
				pages := []models.StudyPage{}
				for _, one := range asked.Slides {
					made, err := w.chartOf(one.Chart)
					if err != nil {
						return nil, false, err
					}
					page, err := made.write(one.Title, one.Text)
					if err != nil {
						return nil, false, err
					}
					pages = append(pages, page)
				}
				w.study.Pages.V = pages
				if err := w.save(ctx, db.Values{"title": title}); err != nil {
					return nil, false, err
				}

				return "Saved.", true, w.savePages(ctx)
			},
		}},
	})

	return cmp.Or(err, ended)
}

// maxCards are the first ones of a dashboard that have rows, and the most slides.
const maxCards = 16
