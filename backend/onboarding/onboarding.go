// Package onboarding guides who is new: what they did in the first steps, and what the
// organization already has.
package onboarding

import (
	"context"
	"encoding/json/v2"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/models"
	"app/permissions"
	"app/samples"
	"app/tenant"
)

type Step string

const (
	Connect   Step = "connect"
	Dashboard Step = "dashboard"
	Invite    Step = "invite" // may be left undone
)

var (
	steps    = []Step{Connect, Dashboard, Invite}
	required = []Step{Connect, Dashboard}
)

// Intents are what somebody may say that they came for. It gives no permission.
var Intents = []string{"business", "embed"}

// Snapshot is all that the studio shows about the first steps.
type Snapshot struct {
	Steps        map[Step]*string `json:"steps"`
	Intent       *string          `json:"intent"`
	StartedAt    *string          `json:"startedAt"`
	SkippedAt    *string          `json:"skippedAt"`
	CompletedAt  *string          `json:"completedAt"`
	SampleDataAt *string          `json:"sampleDataAt"`
	Done         map[Step]bool    `json:"done"`
	NextStep     *Step            `json:"nextStep"`
	Facts        Facts            `json:"facts"`
	RequiredDone bool             `json:"requiredDone"`
	ShouldPrompt bool             `json:"shouldPrompt"` // the studio takes them there by itself
}

// Facts are what the organization has now, whoever made it.
type Facts struct {
	HasDataSource         bool    `json:"hasDataSource"`
	HasModel              bool    `json:"hasModel"`
	HasDashboard          bool    `json:"hasDashboard"`
	HasPublishedDashboard bool    `json:"hasPublishedDashboard"`
	SampleData            bool    `json:"sampleData"`
	SampleDashboard       *string `json:"sampleDashboard"`
	SampleModel           *string `json:"sampleModel"`
	MemberCount           int     `json:"memberCount"`
}

// Progress is what a member did. Each moment is the first time.
type Progress struct {
	*models.OnboardingState

	now   time.Time
	steps map[Step]string
}

func (p *Progress) Start() { p.first(&p.StartedAt) }

func (p *Progress) Skip() {
	p.Start()
	p.first(&p.SkippedAt)
}

// Finish takes no note of a step that does not exist.
func (p *Progress) Finish(step Step) {
	if !slices.Contains(steps, step) {
		return
	}
	p.Start()
	if p.steps[step] == "" {
		p.steps[step] = *api.Time(&p.now)
	}
	for _, step := range required {
		if p.steps[step] == "" {
			return
		}
	}
	p.first(&p.CompletedAt)
}

func (p *Progress) LoadSample() {
	p.first(&p.SampleDataAt)
	p.Finish(Connect)
}

// Reset shows the first steps again. The example is still there, so its moment stays.
func (p *Progress) Reset() {
	clear(p.steps)
	p.StartedAt, p.SkippedAt, p.CompletedAt = nil, nil, nil
}

func (p *Progress) first(at **time.Time) {
	if *at == nil {
		*at = &p.now
	}
}

// Change applies change to what the member did, and gives the first steps as they are then.
func Change(ctx context.Context, may *permissions.Permissions, change func(*Progress)) (*Snapshot, error) {
	progress, err := stored(ctx, change)
	if db.IsUniqueViolation(err) { // two tabs opened at once, and the other one made the row
		progress, err = stored(ctx, change)
	}
	if err != nil {
		return nil, err
	}
	facts, err := factsOf(ctx, may)
	if err != nil {
		return nil, err
	}

	return progress.snapshot(facts), nil
}

func stored(ctx context.Context, change func(*Progress)) (*Progress, error) {
	var progress *Progress
	err := db.Transaction(ctx, func(ctx context.Context) error {
		state, err := tenant.Query[models.OnboardingState](ctx).WhereEq("user_id", tenant.UserID(ctx)).LockForUpdate().First(ctx)
		created := db.IsNotFound(err)
		if err != nil && !created {
			return err
		}
		if created {
			state = models.OnboardingState{UserID: tenant.UserID(ctx), Steps: "{}"}
		}
		progress = &Progress{&state, date.Now(ctx), map[Step]string{}}
		if err := json.Unmarshal([]byte(state.Steps), &progress.steps); err != nil {
			return err
		}
		before := state
		change(progress)
		written, err := json.Marshal(progress.steps, json.Deterministic(true))
		if err != nil {
			return err
		}
		state.Steps = string(written)
		if created {
			return tenant.Create(ctx, &state)
		}
		if state == before {
			return nil
		}

		return model.Update(ctx, &before, db.Values{
			"steps": state.Steps, "intent": state.Intent, "started_at": state.StartedAt, "skipped_at": state.SkippedAt,
			"completed_at": state.CompletedAt, "sample_data_at": state.SampleDataAt,
		})
	})

	return progress, err
}

func (p *Progress) snapshot(facts *Facts) *Snapshot {
	snapshot := &Snapshot{
		Steps: map[Step]*string{}, Intent: p.Intent, StartedAt: api.Time(p.StartedAt), SkippedAt: api.Time(p.SkippedAt),
		CompletedAt: api.Time(p.CompletedAt), SampleDataAt: api.Time(p.SampleDataAt),
		Done: map[Step]bool{
			Connect:   p.steps[Connect] != "" || facts.HasDataSource,
			Dashboard: p.steps[Dashboard] != "" || facts.HasDashboard,
			Invite:    p.steps[Invite] != "" || facts.MemberCount > 1,
		},
		Facts:        *facts,
		ShouldPrompt: p.StartedAt == nil && !facts.HasDashboard,
	}
	for _, step := range steps {
		snapshot.Steps[step] = nil
		if at, done := p.steps[step]; done {
			snapshot.Steps[step] = &at
		}
		if !snapshot.Done[step] && snapshot.NextStep == nil {
			snapshot.NextStep = &step
		}
	}
	snapshot.RequiredDone = !slices.ContainsFunc(required, func(step Step) bool { return !snapshot.Done[step] })

	return snapshot
}

func factsOf(ctx context.Context, may *permissions.Permissions) (*Facts, error) {
	facts := &Facts{}
	for _, fact := range []struct {
		is     *bool
		exists func(context.Context) (bool, error)
	}{
		{&facts.HasDataSource, tenant.Query[models.DataSource](ctx).Exists},
		{&facts.HasModel, tenant.Query[models.Dataset](ctx).Exists},
		{&facts.HasDashboard, tenant.Query[models.Dashboard](ctx).Exists},
		{&facts.HasPublishedDashboard, tenant.Query[models.Dashboard](ctx).WhereNotNull("published_version_id").Exists},
	} {
		var err error
		if *fact.is, err = fact.exists(ctx); err != nil {
			return nil, err
		}
	}
	sample, err := samples.Find(ctx, may)
	if err != nil {
		return nil, err
	}
	if sample != nil {
		facts.SampleData, facts.SampleDashboard, facts.SampleModel = true, &sample.Dashboard.ULID, &sample.Dataset.ULID
	}
	facts.MemberCount, err = tenant.People(ctx).WhereNull("deactivated_at").WhereEq("external", false).Count(ctx)

	return facts, err
}
