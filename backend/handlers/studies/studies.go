// Package studies answers about the work that a language model does by itself for a person: its
// plan, how far it is, and what it found.
package studies

import (
	"bytes"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/engine/sheet"
	"app/handlers/exports"
	"app/input"
	"app/models"
	"app/permissions"
	"app/services"
	"app/studies"
)

type summary struct {
	ULID      string  `json:"ulid"`
	Kind      string  `json:"kind"`
	Title     string  `json:"title"`
	Question  string  `json:"question"`
	Dashboard *string `json:"dashboard"`
	Status    string  `json:"status"`
	// Cut is the limit that ended it early, or "stopped". Error is why there is nothing, or why
	// a part is missing.
	Cut       *string `json:"cut"`
	Error     *string `json:"error"`
	Stopping  bool    `json:"stopping"`
	Pages     int     `json:"pages"`
	CreatedAt *string `json:"createdAt"`
}

func brief(s *models.Study) summary {
	return summary{
		ULID: s.ULID, Kind: s.Kind, Title: s.Title, Question: s.Question, Dashboard: s.DashboardULID, Status: s.Status, Cut: s.Cut, Error: s.Error,
		Stopping: s.StoppedAt != nil && (s.Status == models.StudyPlanning || s.Status == models.StudyRunning),
		Pages:    len(s.Pages.V), CreatedAt: api.Time(&s.CreatedAt),
	}
}

type page struct {
	models.StudyPage
	// Scope only matters here.
	Scope string `json:"scope,omitzero"`
}

type limits struct {
	Queries int   `json:"queries"`
	Tokens  int64 `json:"tokens"`
	Seconds int   `json:"seconds"`
}

type whole struct {
	summary
	Plan []string `json:"plan"`
	// Found has null for a page whose data the person may not read any more.
	Found   []*page                 `json:"found"`
	Report  []models.StudyParagraph `json:"report"`
	Queries int                     `json:"queries"`
	Calls   int                     `json:"calls"`
	Tokens  int64                   `json:"tokens"`
	Limits  limits                  `json:"limits"`
}

func shown(r *web.Request, study *models.Study) *web.Response {
	found, report, err := studies.Seen(r, study)
	if err != nil {
		return web.Fail(err)
	}
	pages := make([]*page, len(found))
	for i, one := range found {
		if one != nil {
			pages[i] = &page{StudyPage: *one}
		}
	}
	most := services.From(r).Settings.AI.Studies

	return api.OK(whole{
		summary: brief(study), Plan: study.Plan.V, Found: pages, Report: append([]models.StudyParagraph{}, report...),
		Queries: study.Queries, Calls: study.Calls, Tokens: study.Tokens, Limits: limits{most.Queries, most.Tokens, int(most.Time.Seconds())},
	})
}

// Index has the ones of the person, the last one first.
func Index(r *web.Request) *web.Response {
	found, err := studies.Mine(r).OrderByDesc("id").Limit(50).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	all := make([]summary, len(found))
	for i := range found {
		all[i] = brief(&found[i])
	}

	return api.OK(all)
}

// Store begins a research with a question, or a presentation of a dashboard.
func Store(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("question", "required_without:dashboard|nullable|string|max:2000"),
		input.F("dashboard", "sometimes|nullable|string|max:26"),
		input.F("filters", "sometimes|nullable|array"),
		input.F("locale", "sometimes|nullable|string", input.In(exports.Locales...)),
	)
	if err != nil {
		return web.Fail(err)
	}
	locale := *exports.Reader(r, data)
	var study *models.Study
	if board := data.String("dashboard"); board != "" {
		may, err := permissions.Of(r)
		if err != nil {
			return web.Fail(err)
		}
		study, err = studies.Present(r, may, board, data.String("question"), locale, data.Map("filters"))
		if err != nil {
			return web.Fail(err)
		}
	} else if study, err = studies.Ask(r, data.String("question"), locale); err != nil {
		return web.Fail(err)
	}

	return shown(r, study).WithStatus(http.StatusAccepted)
}

func find(r *web.Request) (*models.Study, error) { return studies.Find(r, r.PathValue("ulid")) }

func Show(r *web.Request) *web.Response {
	study, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return shown(r, study)
}

// Start does what is in the plan, which the person may have changed.
func Start(r *web.Request) *web.Response {
	study, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("plan", "required|array|min:1|max:8"), input.F("plan.*", "required|string|max:200"))
	if err != nil {
		return web.Fail(err)
	}
	if err := studies.Start(r, study, studies.Tidy(data.Strings("plan"))); err != nil {
		return web.Fail(err)
	}

	return Show(r)
}

// Stop ends it. What was found until then stays.
func Stop(r *web.Request) *web.Response {
	study, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := studies.Stop(r, study); err != nil {
		return web.Fail(err)
	}

	return Show(r)
}

func Destroy(r *web.Request) *web.Response {
	study, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, study); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// File is all of it in PDF.
func File(r *web.Request) *web.Response {
	study, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := permissions.MustDownload(r); err != nil {
		return web.Fail(err)
	}
	var file bytes.Buffer
	if err := studies.Print(r, study, &file); err != nil {
		return web.Fail(err)
	}
	subject := audit.Subject{Kind: audit.Study, Ref: study.ULID, Name: study.Title}
	if err := audit.Record(r, models.DownloadedAction, subject, audit.Details{"format": string(sheet.PDF), "rows": len(study.Pages.V)}); err != nil {
		return web.Fail(err)
	}
	name := sheet.FileName(study.Title+" "+date.Now(r).Format("2006-01-02"), sheet.PDF)

	return web.Attachment(name, &file).WithHeader("Cache-Control", "private, no-store")
}
