package commands

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"flag"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"app/engine/modelcode"
	"app/engine/sqlgen"
	"app/models"
	"app/permissions"
	"app/semantic"
	"app/tenant"
)

var folder = []laravel.Argument{{Name: "DIR", Description: "Where the files are", Required: true}}

// ExportModels writes the models of an organization as files, to keep them in git.
type ExportModels struct {
	organization, out string
	only              []string
}

func (*ExportModels) Name() string        { return "mad-dash:export" }
func (*ExportModels) Description() string { return "Write the semantic models as YAML files" }

func (e *ExportModels) Flags(flags *flag.FlagSet) {
	e.only = nil
	flags.StringVar(&e.organization, "org", "", "The `slug` of the organization, if there is more than one")
	flags.StringVar(&e.out, "out", "", "The `folder` to write to, created if missing")
	flags.Func("model", "Export only the model with this `slug`; may be repeated", func(slug string) error {
		e.only = append(e.only, slug)

		return nil
	})
}

func (e *ExportModels) Run(ctx context.Context, c *console.Console) error {
	if e.out == "" {
		c.Error("Say where to write the files with --out.")

		return misused
	}
	ctx, err := within(ctx, c, e.organization)
	if err != nil {
		return err
	}
	code, err := read(ctx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(e.out, "models"), 0o755); err != nil {
		return err
	}
	existing, err := modelcode.ReadFolder(os.DirFS(e.out))
	if err != nil {
		return err
	}
	files, err := code.Files(e.only, existing)
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if err := os.WriteFile(filepath.Join(e.out, filepath.FromSlash(name)), []byte(files[name]), 0o644); err != nil {
			return err
		}
		c.Line(name)
	}
	for _, slug := range code.Unreadable {
		c.Warnf("%s was not written: what is stored of it cannot be read.", slug)
	}
	if e.only == nil {
		for _, name := range slices.Sorted(maps.Keys(existing)) {
			if _, written := files[name]; !written {
				c.Warnf("%s was not written now: no model has this file name any more.", name)
			}
		}
	}
	c.Successf("Exported %d models of %s.", len(files)-1, tenant.Organization(ctx).Slug) // and the index

	return nil
}

// ImportModels applies files to the models of an organization.
type ImportModels struct {
	organization          string
	dryRun, prune, asJSON bool
}

func (*ImportModels) Name() string                  { return "mad-dash:import" }
func (*ImportModels) Description() string           { return "Apply YAML files to the semantic models" }
func (*ImportModels) Arguments() []laravel.Argument { return folder }

func (i *ImportModels) Flags(flags *flag.FlagSet) {
	flags.StringVar(&i.organization, "org", "", "The `slug` of the organization, if there is more than one")
	flags.BoolVar(&i.dryRun, "dry-run", false, "Show the plan and change nothing")
	flags.BoolVar(&i.prune, "prune", false, "Move the models that have no file to the trash")
	flags.BoolVar(&i.asJSON, "json", false, "Write the plan as JSON")
}

func (i *ImportModels) Run(ctx context.Context, c *console.Console) error {
	files, err := readFolder(c)
	if err != nil {
		return err
	}
	ctx, err = within(ctx, c, i.organization)
	if err != nil {
		return err
	}
	code, err := read(ctx)
	if err != nil {
		return err
	}
	plan, err := code.Plan(files, i.prune)
	if err != nil {
		return err
	}
	counts := plan.Counts()
	if !i.asJSON {
		show(c, plan, counts)
	}

	refused := plan.Refusal()
	changes := counts[modelcode.Created] + counts[modelcode.Updated] + counts[modelcode.Removed]
	if refused == nil && !i.dryRun && changes > 0 {
		if n := counts[modelcode.Removed]; n > 0 {
			sure, err := c.Confirm(ctx, "Some models have no file and go to the trash. Continue?", true)
			if err != nil {
				return err
			}
			if !sure {
				c.Warn("Nothing was written.")

				return console.Exit(1)
			}
		}
		if err := code.Apply(ctx, plan); err != nil {
			return err
		}
		plan.Applied = true
		c.Successf("Applied: %d created, %d updated, %d moved to the trash.",
			counts[modelcode.Created], counts[modelcode.Updated], counts[modelcode.Removed])
	}
	if i.asJSON {
		if err := writeJSON(c, plan); err != nil {
			return err
		}
	}
	if refused != nil {
		c.Error(refused.Error())

		return console.Exit(1)
	}

	return nil
}

func show(c *console.Console, plan *modelcode.Plan, counts map[modelcode.Status]int) {
	var rows [][]string
	for _, entry := range plan.Entries {
		if entry.Status != modelcode.Unchanged {
			rows = append(rows, []string{string(entry.Status), entry.Model, detail(entry)})
		}
	}
	if rows != nil {
		c.Table([]string{"Status", "Model", "Detail"}, rows)
	}
	for _, notice := range plan.Notices {
		c.Warn(notice.Message)
	}
	c.Linef("%d created, %d updated, %d unchanged, %d conflicting, %d to the trash, %d without a file.",
		counts[modelcode.Created], counts[modelcode.Updated], counts[modelcode.Unchanged],
		counts[modelcode.Conflict], counts[modelcode.Removed], counts[modelcode.Unmanaged])
}

func detail(entry modelcode.Entry) string {
	if entry.Error != nil {
		return entry.Error.Code + ": " + entry.Error.Message
	}
	if entry.Changes == nil {
		return entry.Path
	}
	var parts []string
	for _, change := range entry.Changes {
		var names []string
		for _, group := range []struct {
			sign  string
			names []string
		}{{"+", change.Added}, {"-", change.Removed}, {"~", change.Changed}} {
			for _, name := range group.names {
				names = append(names, group.sign+name)
			}
		}
		part := change.Section
		if names != nil {
			part += " (" + strings.Join(names, " ") + ")"
		}
		parts = append(parts, part)
	}

	return strings.Join(parts, ", ")
}

// ValidateModels checks files alone, without a database, as in the check of a pull request.
type ValidateModels struct {
	engine string
	asJSON bool
}

func (*ValidateModels) Name() string                  { return "mad-dash:validate" }
func (*ValidateModels) Description() string           { return "Check the YAML files of semantic models" }
func (*ValidateModels) Arguments() []laravel.Argument { return folder }

func (v *ValidateModels) Flags(flags *flag.FlagSet) {
	flags.StringVar(&v.engine, "engine", "", "The `database` of the models written in SQL, or else they must be fine in all of them")
	flags.BoolVar(&v.asJSON, "json", false, "Write what was found as JSON")
}

func (v *ValidateModels) Run(_ context.Context, c *console.Console) error {
	if v.engine != "" && !slices.Contains(sqlgen.Engines(), v.engine) {
		c.Errorf("The engine is one of %s.", strings.Join(sqlgen.Engines(), ", "))

		return misused
	}
	files, err := readFolder(c)
	if err != nil {
		return err
	}
	report, err := modelcode.Lint(files, v.engine)
	if err != nil {
		return err
	}
	if v.asJSON {
		if err := writeJSON(c, report); err != nil {
			return err
		}
	}
	for _, finding := range report.Findings {
		text := finding.Message
		if finding.File != "" {
			text = finding.File + ": " + text
		}
		if finding.Severity == "error" {
			c.Error(text)
		} else {
			c.Warn(text)
		}
	}
	if !report.OK {
		c.Errorf("%d models, %d errors, %d warnings.", report.Models, report.Errors, report.Warnings)

		return console.Exit(1)
	}
	c.Successf("%d models, no errors, %d warnings.", report.Models, report.Warnings)

	return nil
}

func read(ctx context.Context) (*semantic.Code, error) {
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}

	return semantic.ReadCode(ctx, may)
}

// readFolder tells a wrong path from a folder without models.
func readFolder(c *console.Console) (modelcode.Files, error) {
	directory := c.Args[0]
	if info, err := os.Stat(directory); err != nil || !info.IsDir() {
		c.Errorf("There is no folder %q.", directory)

		return nil, misused
	}

	return modelcode.ReadFolder(os.DirFS(directory))
}

func writeJSON(c *console.Console, value any) error {
	text, err := json.Marshal(value, jsontext.WithIndent("  "))
	if err == nil {
		c.Line(string(text))
	}

	return err
}
