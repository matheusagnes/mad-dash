// Package studies lets a language model work by itself for one person: it answers a question
// with several charts and a report, or tells what a dashboard shows, slide by slide. The model
// chooses what to look at and writes the words. Every number comes from a query, made with the
// access of the person, and is put in the text by this package.
package studies

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"net/http"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/aikeys"
	"app/api"
	"app/boards"
	"app/content"
	"app/engine/dashboard"
	"app/engine/ordered"
	"app/engine/widget"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/tenant"
)

// MaxPlan is how many questions a plan may have, and maxUnfinished how many studies a person may
// wait for: the queue is for everybody.
const MaxPlan, maxUnfinished = 8, 2

// Mine are the ones of the member in the current organization.
func Mine(ctx context.Context) *model.Builder[models.Study] {
	return tenant.Query[models.Study](ctx).WhereEq("user_id", tenant.UserID(ctx))
}

func Find(ctx context.Context, ulid string) (*models.Study, error) {
	found, err := Mine(ctx).WhereEq("ulid", ulid).First(ctx)
	if db.IsNotFound(err) {
		return nil, api.NotFound()
	}

	return &found, err
}

// Ask leaves a question for the queue, which first makes a plan.
func Ask(ctx context.Context, question, locale string) (*models.Study, error) {
	return begin(ctx, &models.Study{Kind: models.Research, Question: question, Title: titled(question), Locale: locale, Filters: "{}", Status: models.StudyPlanning})
}

// Present leaves the published version of a dashboard for the queue, with the values that the
// person gave to its filters. The wish is what they want it to be about, or empty.
func Present(ctx context.Context, may *permissions.Permissions, ulid, wish, locale string, filters map[string]any) (*models.Study, error) {
	board, err := content.Find[models.Dashboard](ctx, may, ulid)
	if err != nil {
		return nil, err
	}
	if err := content.MustBeTrusted(ctx, board.Verification); err != nil {
		return nil, err
	}
	document, err := boards.Open(ctx, may, board, false)
	if err != nil {
		return nil, err
	}
	written, err := json.Marshal(filters, json.Deterministic(true))
	if err != nil {
		return nil, err
	}

	return begin(ctx, &models.Study{
		Kind: models.Presentation, Question: wish, Title: titled(document.Published().Name), Locale: locale, DashboardULID: &ulid,
		Filters: string(written), Status: models.StudyRunning,
	})
}

func titled(text string) string {
	letters := []rune(strings.Join(strings.Fields(text), " "))

	return string(letters[:min(len(letters), 200)])
}

func begin(ctx context.Context, study *models.Study) (*models.Study, error) {
	// Who has no account hears of it now, and not from the queue.
	if _, err := aikeys.ForMember(ctx, "", ""); err != nil {
		return nil, err
	}
	study.UserID = tenant.UserID(ctx)
	study.Plan.V, study.Pages.V, study.Summary.V = []string{}, []models.StudyPage{}, []models.StudyParagraph{}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		working, err := Mine(ctx).WhereIn("status", []string{models.StudyPlanning, models.StudyRunning}).Count(ctx)
		if err != nil {
			return err
		}
		if working >= maxUnfinished {
			return api.Fail(http.StatusTooManyRequests, api.AIStudyTooMany, "Wait for the ones that are being made, or stop them.")
		}

		return tenant.Create(ctx, study)
	})
	if err != nil {
		return nil, err
	}

	return study, send(ctx, study)
}

func send(ctx context.Context, study *models.Study) error {
	_, err := queue.Dispatch(ctx, Work{study.ID})

	return err
}

// Start does what is in the plan, as the person left it.
func Start(ctx context.Context, study *models.Study, plan []string) error {
	changed, err := Mine(ctx).WhereEq("id", study.ID).WhereEq("status", models.StudyPlanned).
		Update(ctx, db.Values{"status": models.StudyRunning, "plan": db.NewJSON(plan), "stopped_at": nil, "updated_at": date.Now(ctx)})
	if err != nil {
		return err
	}
	if changed == 0 {
		return api.Fail(http.StatusConflict, api.AIStudyNotPlanned, "This has no plan that waits for you.")
	}

	return send(ctx, study)
}

// Stop ends it as soon as whoever works on it looks. What was found stays.
func Stop(ctx context.Context, study *models.Study) error {
	_, err := Mine(ctx).WhereEq("id", study.ID).WhereNull("stopped_at").WhereIn("status", []string{models.StudyPlanning, models.StudyRunning}).
		Update(ctx, db.Values{"stopped_at": date.Now(ctx)})

	return err
}

// Seen are the pages that the person may still read. The others are nil. With one of them go all
// of the texts: who wrote about a chart had seen the others, and may have named what is in them.
func Seen(ctx context.Context, study *models.Study) (pages []*models.StudyPage, summary []models.StudyParagraph, err error) {
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, nil, err
	}
	hidden := false
	pages = make([]*models.StudyPage, len(study.Pages.V))
	for i := range study.Pages.V {
		page := &study.Pages.V[i]
		scope := ""
		card, _, err := open(ctx, may, &page.Source)
		if err == nil {
			scope, err = scopeOf(ctx, card)
		}
		switch {
		case err != nil && !gone(err):
			return nil, nil, err
		case err == nil && scope == page.Scope:
			pages[i] = page
		default:
			hidden = true
		}
	}
	if !hidden {
		return pages, study.Summary.V, nil
	}
	for i, page := range pages {
		if page != nil {
			bare := *page
			bare.Title, bare.Text, bare.Why = page.Source.Name, "", ""
			pages[i] = &bare
		}
	}

	return pages, nil, nil
}

// open finds what a chart is made of, where the person sees it.
func open(ctx context.Context, may *permissions.Permissions, source *models.StudySource) (*boards.Card, *boards.Request, error) {
	request := &boards.Request{Origin: "render", Access: dashboard.Access{Studio: true}, Table: &boards.Reading{Page: 1, Size: tableRows}}
	if source.Widget != "" {
		card, err := boards.Find(ctx, may, request, source.Widget, source.Dashboard, false)

		return card, request, err
	}
	dataset, err := content.Find[models.Dataset](ctx, may, source.Dataset)
	if err != nil {
		return nil, nil, err
	}
	from, err := tenant.Query[models.DataSource](ctx).WhereEq("id", dataset.DataSourceID).First(ctx)
	if err != nil {
		return nil, nil, err
	}
	spec, err := ordered.Decode(source.Spec)
	if err != nil {
		return nil, nil, err
	}
	card, err := boards.Try(ctx, source.Kind, spec, dataset, &from)

	return card, request, err
}

// kinds are the ones of a chart that a model may ask for. It writes no SQL: what a model
// defines is what its numbers mean.
var kinds = []string{string(widget.Model), string(widget.Pivot)}

// scopeOf tells apart what the person may read of a card at one time and at another. A card with
// something that they may not know of is not for a study.
func scopeOf(ctx context.Context, card *boards.Card) (string, error) {
	hidden, err := card.Conceals(ctx)
	if err != nil {
		return "", err
	}
	if hidden {
		return "", api.NotFound()
	}
	if card.Source == nil {
		return "", nil
	}
	scope, err := rowaccess.Scope(ctx, card.Source)
	if err != nil {
		return "", err
	}

	key, err := scope.Key()
	sum := sha256.Sum256([]byte(key))

	return hex.EncodeToString(sum[:]), err
}

// verified tells whether an administrator answers for the model or for the dashboard of a card.
func verified(card *boards.Card, board *models.Dashboard) bool {
	return card.Dataset != nil && card.Dataset.Stands() || board != nil && board.Stands()
}

// Tidy is a plan without what is empty.
func Tidy(plan []string) []string {
	kept := []string{}
	for _, question := range plan {
		if question = titled(question); question != "" {
			kept = append(kept, question)
		}
	}

	return kept
}
