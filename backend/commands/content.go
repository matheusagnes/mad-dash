package commands

import (
	"context"
	"flag"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"app/contentcode"
	"app/engine/modelcode"
	"app/permissions"
	"app/tenant"
)

// ExportContent writes everything that people make in an organization as files.
type ExportContent struct{ organization, out string }

func (*ExportContent) Name() string { return "mad-dash:export-content" }
func (*ExportContent) Description() string {
	return "Write dashboards, cards, models and the rest of the content as YAML files"
}

func (e *ExportContent) Flags(flags *flag.FlagSet) {
	flags.StringVar(&e.organization, "org", "", "The `slug` of the organization, if there is more than one")
	flags.StringVar(&e.out, "out", "", "The `folder` to write to, created if missing")
}

func (e *ExportContent) Run(ctx context.Context, c *console.Console) error {
	if e.out == "" {
		c.Error("Say where to write the files with --out.")

		return misused
	}
	ctx, err := within(ctx, c, e.organization)
	if err != nil {
		return err
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(e.out, 0o755); err != nil {
		return err
	}
	existing, err := contentcode.Set.ReadFolder(os.DirFS(e.out))
	if err != nil {
		return err
	}
	content, err := contentcode.Read(ctx, may)
	if err != nil {
		return err
	}
	files, unreadable, err := content.Files(ctx, existing)
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if err := os.MkdirAll(filepath.Join(e.out, filepath.FromSlash(path.Dir(name))), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(e.out, filepath.FromSlash(name)), []byte(files[name]), 0o644); err != nil {
			return err
		}
	}
	for _, name := range unreadable {
		c.Warnf("%s was not written: what is stored of it cannot be read.", name)
	}
	for _, name := range slices.Sorted(maps.Keys(existing)) {
		if _, written := files[name]; !written && !slices.Contains(unreadable, name) {
			c.Warnf("%s was not written now: nothing has this file name any more.", name)
		}
	}
	c.Successf("Wrote %d files of %s.", len(files), tenant.Organization(ctx).Slug)

	return nil
}

// ImportContent applies files to the content of an organization.
type ImportContent struct {
	organization                   string
	dryRun, prune, publish, asJSON bool
}

func (*ImportContent) Name() string { return "mad-dash:import-content" }
func (*ImportContent) Description() string {
	return "Apply YAML files to the content of an organization"
}
func (*ImportContent) Arguments() []laravel.Argument { return folder }

func (i *ImportContent) Flags(flags *flag.FlagSet) {
	flags.StringVar(&i.organization, "org", "", "The `slug` of the organization, if there is more than one")
	flags.BoolVar(&i.dryRun, "dry-run", false, "Show the plan and change nothing")
	flags.BoolVar(&i.prune, "prune", false, "Move what no file has to the trash")
	flags.BoolVar(&i.publish, "publish", false, "Publish the dashboards whose files say that they are published")
	flags.BoolVar(&i.asJSON, "json", false, "Write the plan as JSON")
}

func (i *ImportContent) Run(ctx context.Context, c *console.Console) error {
	directory := c.Args[0]
	if info, err := os.Stat(directory); err != nil || !info.IsDir() {
		c.Errorf("There is no folder %q.", directory)

		return misused
	}
	files, err := contentcode.Set.ReadFolder(os.DirFS(directory))
	if err != nil {
		return err
	}
	ctx, err = within(ctx, c, i.organization)
	if err != nil {
		return err
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return err
	}
	plan, err := contentcode.NewPlan(ctx, may, files, i.prune)
	if err != nil {
		return err
	}
	if !i.asJSON {
		showContent(c, plan)
	}
	if removed := plan.Counts[string(modelcode.Removed)]; plan.CanApply && !i.dryRun && removed > 0 {
		sure, err := c.Confirm(ctx, "What has no file goes to the trash. Continue?", true)
		if err != nil {
			return err
		}
		if !sure {
			c.Warn("Nothing was written.")

			return console.Exit(1)
		}
	}
	if plan.CanApply && !i.dryRun {
		plan, err = contentcode.Apply(ctx, may, files, contentcode.Options{Prune: i.prune, Publish: i.publish, Review: plan.Review})
		if err != nil {
			return err
		}
		c.Successf("Applied: %d created, %d updated, %d moved to the trash, %d published.", plan.Counts[string(modelcode.Created)],
			plan.Counts[string(modelcode.Updated)], plan.Counts[string(modelcode.Removed)], plan.Published)
	}
	if i.asJSON {
		if err := writeJSON(c, plan); err != nil {
			return err
		}
	}
	if !plan.CanApply {
		c.Error("Some files cannot be applied, so nothing was written.")

		return console.Exit(1)
	}

	return nil
}

func showContent(c *console.Console, plan *contentcode.Plan) {
	var rows [][]string
	for _, entry := range plan.Entries {
		if entry.Status == modelcode.Unchanged {
			continue
		}
		about := strings.Join(entry.Changes, ", ")
		if entry.Error != nil {
			about = entry.Error.Message
		}
		rows = append(rows, []string{string(entry.Status), string(entry.Kind), entry.Key, about})
	}
	if rows != nil {
		c.Table([]string{"Status", "Kind", "Name", "Detail"}, rows)
	}
	for _, notice := range plan.Notices {
		c.Warn(notice.Message)
	}
}
