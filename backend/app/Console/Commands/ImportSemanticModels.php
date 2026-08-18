<?php

namespace App\Console\Commands;

use App\Console\Commands\Concerns\ResolvesOrganization;
use App\Exceptions\ApiException;
use App\Services\Semantic\Code\ModelBundle;
use App\Services\Semantic\Code\ModelImporter;
use App\Services\Semantic\Code\ModelPlan;
use App\Services\Semantic\Code\ModelPlanEntry;
use Illuminate\Console\Command;

/**
 * `mad-dash:import semantic/ --org=acme [--dry-run] [--prune]`
 *
 * Applies a directory of model files to one organization.
 *
 * `--dry-run` prints the real plan — created / updated / unchanged /
 * conflicting, with the changed fields and metrics named — and writes nothing.
 * It is the same plan the apply walks, so a clean dry-run in CI is a promise,
 * not an estimate.
 *
 * `--prune` is the only way to delete. Without it, a model that exists here and
 * has no file is reported as `unmanaged` and left alone — which is the right
 * default for an organization that keeps some models in git and builds others
 * in the UI. With it, those models are moved to the TRASH (a soft delete), so
 * a mistaken prune is undone from the /lixeira screen rather than from a
 * backup.
 *
 * Exit codes: 0 applied (or nothing to do), 1 conflicts / failure,
 * 2 bad invocation. `--json=<file>` writes the machine-readable plan for a CI
 * step to annotate a pull request with; `--json=-` puts it on stdout instead
 * of the human summary.
 */
class ImportSemanticModels extends Command
{
    use ResolvesOrganization;

    protected $signature = 'mad-dash:import
        {dir : Directory holding the model files (models/*.yaml)}
        {--org= : Organization slug or ulid (optional when there is only one)}
        {--dry-run : Print the plan and change nothing}
        {--prune : Trash models that exist here and have no file}
        {--json= : Write the machine-readable plan to this path ("-" for stdout)}';

    protected $description = 'Import semantic models from YAML files (models as code)';

    public function handle(ModelImporter $importer): int
    {
        $organization = $this->resolveOrganization($this->option('org'));
        if ($organization === null) {
            return self::INVALID;
        }

        $dir = (string) $this->argument('dir');

        try {
            $files = ModelBundle::read($dir);
            $plan = $importer->plan($organization, $files, (bool) $this->option('prune'));
        } catch (ApiException $exception) {
            $this->error($exception->getMessage());

            return $exception->status === 404 ? self::INVALID : self::FAILURE;
        }

        $json = trim((string) $this->option('json'));
        $quiet = $json === '-';

        if (! $quiet) {
            $this->render($plan, $organization->slug, (bool) $this->option('dry-run'));
        }

        $applied = false;

        if (! $this->option('dry-run') && ! $plan->hasConflicts() && ! $plan->isNoop()) {
            if (! $this->confirmed($plan)) {
                if (! $quiet) {
                    $this->warn('Aborted; nothing was written.');
                }

                return self::FAILURE;
            }

            try {
                $importer->apply($organization, $plan);
                $applied = true;
            } catch (ApiException $exception) {
                $this->error($exception->getMessage());

                return self::FAILURE;
            }
        }

        $this->emit($plan, $json, $applied);

        if (! $quiet && $applied) {
            $counts = $plan->counts();
            $this->info(sprintf(
                'Applied: %d created, %d updated, %d trashed.',
                $counts[ModelPlan::CREATED],
                $counts[ModelPlan::UPDATED],
                $counts[ModelPlan::REMOVED],
            ));
        }

        return $plan->hasConflicts() ? self::FAILURE : self::SUCCESS;
    }

    /**
     * Deleting is confirmed interactively and never in CI: a pipeline that
     * asked a question would hang, so a non-interactive run with --prune is
     * taken at its word — the flag IS the confirmation there.
     */
    private function confirmed(ModelPlan $plan): bool
    {
        $removals = count($plan->of(ModelPlan::REMOVED));

        if ($removals === 0 || ! $this->input->isInteractive()) {
            return true;
        }

        return $this->confirm("--prune will move {$removals} model(s) to the trash. Continue?", false);
    }

    private function render(ModelPlan $plan, string $organization, bool $dryRun): void
    {
        $counts = $plan->counts();

        $this->line(($dryRun ? 'Plan (dry run) for ' : 'Plan for ').$organization.':');

        $rows = [];
        foreach ($plan->entries as $entry) {
            if ($entry->status === ModelPlan::UNCHANGED) {
                continue;
            }
            $rows[] = [$entry->status, $entry->model, $this->describe($entry)];
        }

        if ($rows !== []) {
            $this->table(['status', 'model', 'detail'], $rows);
        }

        foreach ($plan->warnings as $warning) {
            $this->warn('warning: '.$warning['message']);
        }

        $this->line(sprintf(
            '%d created, %d updated, %d unchanged, %d conflicting, %d %s, %d unmanaged.',
            $counts[ModelPlan::CREATED],
            $counts[ModelPlan::UPDATED],
            $counts[ModelPlan::UNCHANGED],
            $counts[ModelPlan::CONFLICT],
            $counts[ModelPlan::REMOVED],
            $plan->prune ? 'to trash' : 'to trash (--prune not given)',
            $counts[ModelPlan::UNMANAGED],
        ));
    }

    private function describe(ModelPlanEntry $entry): string
    {
        if ($entry->error !== null) {
            return $entry->error['code'].': '.$entry->error['message'];
        }

        $parts = [];
        foreach ($entry->changes as $change) {
            $names = array_merge(
                array_map(fn (string $n) => '+'.$n, $change['added'] ?? []),
                array_map(fn (string $n) => '-'.$n, $change['removed'] ?? []),
                array_map(fn (string $n) => '~'.$n, $change['changed'] ?? []),
            );
            $parts[] = $change['section'].($names === [] ? '' : ' ('.implode(' ', $names).')');
        }

        return $parts === [] ? ($entry->file ?? '') : implode(', ', $parts);
    }

    private function emit(ModelPlan $plan, string $json, bool $applied): void
    {
        if ($json === '') {
            return;
        }

        $payload = json_encode(
            $plan->toApiArray() + ['applied' => $applied],
            JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE,
        );

        if ($json === '-') {
            $this->output->writeln((string) $payload);

            return;
        }

        file_put_contents($json, $payload."\n");
    }
}
