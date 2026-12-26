package transforms

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"

	"app/api"
	"app/audit"
	"app/catalog"
	"app/engine/lake"
	"app/engine/runner"
	"app/engine/transport"
	"app/lakes"
	"app/models"
	"app/rowaccess"
	"app/services"
	"app/sources"
	"app/tenant"
)

const (
	// Tried is how many rows of each table a code gets when somebody tries it, and Shown how many
	// of its own they see.
	Tried = 1_000
	Shown = 100

	mostInputs = 20
	longest    = 5 * time.Minute // of a code, and less when the program says so
	toTry      = 20 * time.Second
)

// MayRunPython tells whether an administrator lets the tables of the organization be made by Python,
// in an installation that has where to run it.
func MayRunPython(ctx context.Context) (installed, on bool) {
	return services.From(ctx).Runner != nil, tenant.Organization(ctx).Python
}

// mustBePerson refuses whoever is not a person in the studio: no key and no agent brings code, changes
// it nor makes it run.
func mustBePerson(ctx context.Context, byService bool) error {
	if byService || audit.Channel(ctx) != models.StudioChannel {
		return personOnly()
	}

	return nil
}

func personOnly() error {
	return api.Fail(http.StatusForbidden, api.AuthForbidden, "Only a person, in the studio, may write or run Python.", map[string]string{"reason": "person_only"})
}

// mustRunPython refuses the code where it may not run, and to whoever may not bring it.
func mustRunPython(ctx context.Context, byService bool) error {
	if err := mustBePerson(ctx, byService); err != nil {
		return err
	}
	installed, on := MayRunPython(ctx)
	switch {
	case !installed:
		return refused("code", "python_missing", "This installation has nowhere to run Python.")
	case !on:
		return refused("code", "python_off", "Python is off in this organization. An administrator turns it on.")
	}

	return nil
}

// MayStart refuses to make a code run to whoever may not write one.
func MayStart(ctx context.Context, made *models.Transform, byService bool) error {
	if made.Code == nil {
		return nil
	}

	return mustRunPython(ctx, byService)
}

// ofCode writes a wish that is made of code. What the table has is only known when it runs.
func (w *Wish) ofCode(ctx context.Context, source *models.DataSource, made *models.Transform) error {
	if err := mustRunPython(ctx, w.ByService); err != nil {
		return err
	}
	if made.Mode != models.TransformWhole {
		return refused("mode", "python_whole", "A table that is made by Python is made whole each time.")
	}
	reads := slices.Compact(slices.Sorted(slices.Values(w.Reads)))
	if slices.Contains(reads, made.Name) {
		return refused("reads", "cycle", "This table would be made of itself.")
	}
	_, err := inputs(ctx, source, reads, 1, false)
	if err != nil {
		return err
	}
	made.Code, made.Reads = w.Code, *listed(reads)
	made.Checks, err = checksOf(w.Checks, nil)

	return err
}

// inputs are the tables that a code gets, without what is hidden or says something of a person. The code
// does not choose them: another one that it asks for is not there. Whole is to fail when a table has more
// rows than that.
func inputs(ctx context.Context, source *models.DataSource, names []string, rows int, whole bool) ([]runner.Input, error) {
	if len(names) == 0 || len(names) > mostInputs {
		return nil, refused("reads", "reads", fmt.Sprintf("Choose from 1 to %d tables for the code.", mostInputs))
	}
	tables, err := tenant.Query[models.LakeTable](ctx).WhereIn("name", names).WhereNotNull("published_at").OrderBy("name").Get(ctx)
	if err != nil {
		return nil, err
	}
	known, err := catalog.Of(ctx, source.ID)
	if err != nil {
		return nil, err
	}
	var given []runner.Input
	for _, name := range names {
		at := slices.IndexFunc(tables, func(one models.LakeTable) bool { return one.Name == name && one.Fields != nil })
		if at < 0 || known[source.ID].Table(name).Hidden {
			return nil, refused("reads", "table", fmt.Sprintf("The lake has no table %q with rows.", name))
		}
		personal, err := lakes.PersonalOf(ctx, []string{name})
		if err != nil {
			return nil, err
		}
		var columns []lake.Column
		var quoted []string
		for _, field := range tables[at].Fields.V {
			if personal[strings.ToLower(field.Name)] == "" && !known[source.ID].Column(name, field.Name).Hidden {
				columns = append(columns, lake.Column{Name: field.Name, Type: field.Type})
				quoted = append(quoted, `"`+strings.ReplaceAll(field.Name, `"`, `""`)+`"`)
			}
		}
		if len(columns) == 0 {
			return nil, refused("reads", "nothing", fmt.Sprintf("Every column of %q is hidden, or about people.", name))
		}
		question := sources.Question{
			SQL:   fmt.Sprintf(`SELECT %s FROM "%s"`, strings.Join(quoted, ", "), strings.ReplaceAll(name, `"`, `""`)),
			Limit: rows,
		}
		given = append(given, runner.Input{Name: name, Columns: columns, Rows: func(ctx context.Context, give func([]any) error) error {
			_, more, err := services.From(ctx).Databases.Produce(sources.WithoutPersonal(ctx), source, question, sources.Origin{Name: origin}, func(_ []transport.Column, row []any) error {
				return give(row)
			})
			if err == nil && more && whole {
				err = lakes.Problem(api.TransformTooManyRows)
			}

			return err
		}})
	}

	return given, nil
}

// Trial is what a code does with the first rows of its tables. Nothing of it is kept.
type Trial struct {
	Columns []TrialColumn `json:"columns"`
	Rows    [][]any       `json:"rows"`
	Count   int           `json:"count"`
	MS      int64         `json:"ms"`
	Said    string        `json:"said"`
	Failure *Failed       `json:"failure"`
}

type TrialColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Failed is why a code gave no table.
type Failed struct {
	Code    string `json:"code"` // one of api
	Message string `json:"message"`
	Line    int    `json:"line"`
}

// Try runs a code that is not of a table yet. Who asks reads every row of the tables: see Source.
func Try(ctx context.Context, source *models.DataSource, code string, reads []string, byService bool) (*Trial, error) {
	if err := mustRunPython(ctx, byService); err != nil {
		return nil, err
	}
	if err := rowaccess.MustReadAll(ctx, source); err != nil {
		return nil, err
	}
	given, err := inputs(ctx, source, reads, Tried, false)
	if err != nil {
		return nil, err
	}
	trial := &Trial{Columns: []TrialColumn{}, Rows: [][]any{}}
	columns, done, err := services.From(ctx).Runner.Run(ctx, runner.Work{Code: code, Seconds: int(toTry.Seconds()), Rows: 100 * Tried, Inputs: given}, func(_ []transport.Column, row []any) error {
		if len(trial.Rows) < Shown {
			trial.Rows = append(trial.Rows, row)
		}

		return nil
	})
	if failure, ok := errors.AsType[*runner.Failure](err); ok {
		return &Trial{Columns: []TrialColumn{}, Rows: [][]any{}, Said: failure.Said, Failure: &Failed{codeOf(failure), failure.Message, failure.Line}}, nil
	}
	if err != nil {
		return nil, err
	}
	for _, column := range columns {
		trial.Columns = append(trial.Columns, TrialColumn{column.Name, column.Type})
	}
	trial.Count, trial.MS, trial.Said = done.Rows, done.MS, done.Said

	return trial, nil
}

func codeOf(failure *runner.Failure) string {
	switch failure.Code {
	case runner.Shape:
		return api.TransformCodeShape
	case runner.Memory:
		return api.TransformCodeMemory
	case runner.Timeout:
		return api.TransformCodeTimeout
	case runner.TooLarge:
		return api.TransformCodeLarge
	case runner.Off, runner.Busy:
		return api.TransformRunnerOff
	}

	return api.TransformCodeFailed
}

// python makes the rows of a table with its code, as Produce does with a query.
func (j *job) python(take func(columns []transport.Column, row []any) error) ([]transport.Column, error) {
	installed, on := MayRunPython(j.ctx)
	if !installed {
		return nil, &runner.Failure{Code: runner.Off}
	}
	if !on {
		return nil, lakes.Problem(api.TransformCodeOff)
	}
	most := int(services.From(j.ctx).Settings.Lake.Rows)
	given, err := inputs(j.ctx, j.source, j.made.Reads.V, most, true)
	if err != nil {
		return nil, err
	}
	columns, done, err := services.From(j.ctx).Runner.Run(j.ctx, runner.Work{Code: *j.made.Code, Seconds: int(longest.Seconds()), Rows: most, Inputs: given}, take)
	if err != nil {
		return nil, err
	}
	_, err = j.going().Update(j.ctx, db.Values{"output": printed("", 0, done.Said)})

	return columns, err
}

// printed is what whoever wrote the code reads of a run. It may have rows, so it is never in a log.
func printed(message string, line int, said string) *string {
	if line > 0 {
		message = fmt.Sprintf("%d: %s", line, message)
	}
	text := strings.TrimSpace(message + "\n\n" + said)
	if text == "" {
		return nil
	}

	return &text
}
