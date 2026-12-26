package studies

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/aikeys"
	"app/api"
	"app/audit"
	"app/engine/failure"
	"app/engine/insight"
	"app/engine/llm"
	"app/engine/locale"
	"app/models"
	"app/permissions"
	"app/services"
	"app/sources"
	"app/tenant"
	"app/tools"
)

// Work makes the plan of a study, or does what is in it, as the person who asked.
type Work struct{ StudyID int64 }

func (Work) JobName() string           { return "studies.work" }
func (Work) JobOptions() queue.Options { return queue.Options{Timeout: services.StudyJob} }

func (j Work) Handle(ctx context.Context) error {
	study, err := tenant.Unscoped[models.Study]("a job only knows the id, and works in the organization of the row").
		WhereEq("id", j.StudyID).First(ctx)
	if db.IsNotFound(err) {
		return nil // the person deleted it
	}
	if err != nil {
		return err
	}
	if study.Status != models.StudyPlanning && study.Status != models.StudyRunning {
		return nil
	}
	ctx, err = as(ctx, &study)
	if db.IsNotFound(err) || errors.Is(err, errLeft) {
		return j.fail(ctx, api.ResourceNotFound)
	}
	if err != nil {
		return err
	}

	return work(ctx, &study)
}

var errLeft = errors.New("studies: the person is gone, or may not ask any more")

// as is the context of the person, who may have left since.
func as(ctx context.Context, study *models.Study) (context.Context, error) {
	organization, err := model.Query[models.Organization]().WhereEq("id", study.OrganizationID).WhereNull("deleted_at").First(ctx)
	if err != nil {
		return ctx, err
	}
	membership, err := tenant.Query[models.Membership](tenant.WithOrganization(ctx, &organization)).
		WhereEq("user_id", study.UserID).WhereNull("deactivated_at").With("user").First(ctx)
	if err == nil && (membership.User == nil || membership.User.DeactivatedAt != nil || !membership.Role.Includes(models.Editor)) {
		err = errLeft
	}
	if err != nil {
		return ctx, err
	}
	membership.Organization = &organization

	return sources.WithoutPersonal(audit.From(tenant.WithMembership(ctx, &membership), models.AssistantChannel, "")), nil
}

// Failed is for what nobody expected.
func (j Work) Failed(ctx context.Context, _ error) error { return j.fail(ctx, api.InternalUnexpected) }

func (j Work) fail(ctx context.Context, code string) error {
	_, err := tenant.Unscoped[models.Study]("a job only knows the id").WhereEq("id", j.StudyID).
		Update(ctx, db.Values{"status": models.StudyFailed, "error": code})

	return err
}

// cut is what ended a study before its end.
type cut string

const (
	stopped     cut = "stopped" // by the person
	outOfTime   cut = "time"
	outOfChecks cut = "queries"
	outOfTokens cut = "tokens"
	outOfMonth  cut = "limit" // of the questions of the organization
)

func (c cut) Error() string { return "studies: ended by " + string(c) }

// worker does one study.
type worker struct {
	study    *models.Study
	chosen   *aikeys.Chosen
	settings services.StudySettings
	reader   locale.Locale
	may      *permissions.Permissions
	r        *web.Request // for the tools, which call handlers
	charts   []*sketch
}

func work(ctx context.Context, study *models.Study) error {
	w := &worker{study: study, settings: services.From(ctx).Settings.AI.Studies, reader: tenant.Reader(ctx, study.Locale)}
	limited, cancel := context.WithTimeoutCause(ctx, w.settings.Time, outOfTime)
	defer cancel()
	watched, end := context.WithCancelCause(limited)
	defer end(nil)
	if study.StoppedAt != nil {
		end(stopped)
	}
	go w.watch(watched, end)

	err := w.do(watched)
	if cause, ended := errors.AsType[cut](context.Cause(watched)); ended {
		err = cause
	}

	return w.finish(ctx, err)
}

// watch looks for whether the person still wants it.
func (w *worker) watch(ctx context.Context, end context.CancelCauseFunc) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		wanted, err := tenant.Query[models.Study](ctx).WhereEq("id", w.study.ID).WhereNull("stopped_at").Count(ctx)
		if err == nil && wanted == 0 {
			end(stopped)
		}
	}
}

func (w *worker) do(ctx context.Context) (err error) {
	if w.chosen, err = aikeys.ForMember(ctx, "", ""); err != nil {
		return err
	}
	if w.may, err = permissions.Of(ctx); err != nil {
		return err
	}
	sent, err := http.NewRequestWithContext(ctx, http.MethodPost, "/api/study", nil)
	if err != nil {
		return err
	}
	w.r = web.NewRequest(sent).WithContext(ctx)
	switch {
	case w.study.Status == models.StudyPlanning:
		return w.plan(ctx)
	case w.study.Kind == models.Presentation:
		return w.present(ctx)
	default:
		return w.research(ctx)
	}
}

// finish writes how it ended. What was found is worth keeping, whatever stopped the rest.
func (w *worker) finish(ctx context.Context, err error) error {
	study := w.study
	values := db.Values{}
	reason, isCut := errors.AsType[cut](err)
	switch {
	case err != nil && !isCut:
		code := known(ctx, err)
		if code == "" {
			return err
		}
		study.Error = &code
	case isCut:
		study.Cut = new(string(reason))
		values["cut"] = string(reason)
	}
	switch {
	case study.Status == models.StudyPlanning && err == nil:
		study.Status = models.StudyPlanned
	case len(study.Pages.V) > 0:
		study.Status = models.StudyReady
	default:
		study.Status = models.StudyFailed
		if study.Error == nil && !isCut {
			study.Error = new(api.AIStudyEmpty)
		}
	}
	values["status"], values["error"] = study.Status, study.Error

	return w.save(ctx, values)
}

// save changes the row, if it is still there.
func (w *worker) save(ctx context.Context, values db.Values) error {
	values["updated_at"] = date.Now(ctx)
	_, err := tenant.Query[models.Study](ctx).WhereEq("id", w.study.ID).Update(ctx, values)

	return err
}

// known is the code of what a person can do something about, or "".
func known(ctx context.Context, err error) string {
	if refused, ok := errors.AsType[*llm.Error](err); ok {
		slog.WarnContext(ctx, "A language model did not finish a study.", "provider", refused.Provider, "problem", string(refused.Problem), "status", refused.Status)

		return string(refused.Problem)
	}
	if refused, ok := errors.AsType[*api.Error](err); ok {
		return refused.Code
	}
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		return refused.Code
	}

	return ""
}

func gone(err error) bool {
	_, refused := errors.AsType[*api.Error](err)
	_, failed := errors.AsType[*failure.Error](err)

	return refused || failed || db.IsNotFound(err)
}

// job is one conversation with the model, which ends when one of its functions took what it is
// for.
type job struct {
	instructions string
	document     any // what it is about, for the model to read
	functions    []function
	reads        bool // with the tools that look for content
}

// function is what the model may do in a job. Its answer is for the model to read, and so is an
// error that the model can do something about. It is the last one when it says done.
type function struct {
	llm.Function
	run func(ctx context.Context, sent jsontext.Value) (answer any, done bool, err error)
}

// readers are the tools that find content, without its numbers.
var readers = []string{"search", "list_datasets", "get_dataset", "get_glossary", "list_dashboards", "get_dashboard", "list_widgets", "get_widget"}

var errDone = errors.New("studies: the model gave what it was asked for")

// steps are the answers that a model has for one job.
const steps = 14

func (w *worker) ask(ctx context.Context, j job) error {
	if err := context.Cause(ctx); err != nil {
		return err
	}
	left := w.settings.Tokens - w.study.Tokens
	if left <= 0 {
		return outOfTokens
	}
	document, err := json.Marshal(j.document, json.Deterministic(true))
	if err != nil {
		return err
	}
	reserved, err := aikeys.Reserve(ctx, w.chosen.Surface())
	if _, over := errors.AsType[*aikeys.Exhausted](err); over {
		return outOfMonth
	}
	if err != nil {
		return err
	}

	question, of := w.chosen.Question(), tenant.Organization(ctx).Assistant()
	question.Instructions = of.Guide(j.instructions, of.Instructions)
	question.Messages = []llm.Message{{Role: llm.User, Text: string(document)}}
	question.MaxTokens = services.From(ctx).Settings.AI.Answer
	if j.reads {
		for _, name := range readers {
			if tool := tools.Find(name); tool != nil {
				question.Tools = append(question.Tools, llm.Function{Name: tool.Name, Description: tool.Description, Schema: tool.Schema()})
			}
		}
	}
	for _, f := range j.functions {
		question.Tools = append(question.Tools, f.Function)
	}
	done := false
	talk := llm.Talk{
		Client: services.From(ctx).Models, Question: question, MaxSteps: steps, MaxTokens: left,
		Run: func(ctx context.Context, call llm.Call) llm.Result {
			for _, f := range j.functions {
				if f.Name != call.Name {
					continue
				}
				answer, last, err := f.run(ctx, call.Arguments)
				done = done || last && err == nil

				return w.told(answer, err)
			}
			for _, name := range readers {
				if j.reads && name == call.Name {
					result := tools.Find(name).Run(w.r, call.Arguments)

					return llm.Result{Value: result.JSON, Failed: result.Code != ""}
				}
			}

			return w.told(nil, tools.Unknown(call.Name))
		},
		On: func(_ context.Context, event llm.Event) error {
			if _, ran := event.(llm.Ran); ran && done {
				return errDone
			}

			return nil
		},
	}
	outcome, err := talk.Go(ctx)
	if errors.Is(err, errDone) {
		err = nil
	}
	w.study.Calls, w.study.Tokens = w.study.Calls+1, w.study.Tokens+outcome.Usage.Input+outcome.Usage.Output
	stays := context.WithoutCancel(ctx)
	// What was stopped was asked all the same.
	settled := reserved.Settle(stays, outcome.Usage, err == nil || ctx.Err() != nil)

	return errors.Join(err, settled, w.save(stays, db.Values{"calls": w.study.Calls, "tokens": w.study.Tokens, "queries": w.study.Queries}))
}

// told is what the model reads of an answer or of an error.
func (w *worker) told(answer any, err error) llm.Result {
	if wrong, ok := errors.AsType[*insight.Unwritten](err); ok {
		err = api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, wrong.Reason)
	}
	if err != nil {
		result := tools.Refuse(w.r, err)

		return llm.Result{Value: result.JSON, Failed: true}
	}
	written, err := json.Marshal(answer, json.Deterministic(true))
	if err != nil {
		return w.told(nil, err)
	}

	return llm.Result{Value: written}
}
