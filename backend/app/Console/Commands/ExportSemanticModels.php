<?php

namespace App\Console\Commands;

use App\Console\Commands\Concerns\ResolvesOrganization;
use App\Exceptions\ApiException;
use App\Services\Semantic\Code\ModelExporter;
use App\Support\TenantContext;
use Illuminate\Console\Command;

/**
 * `mad-dash:export --org=acme --out=semantic/`
 *
 * Writes the organization's semantic layer as YAML: one file per model plus an
 * index, ready to be committed.
 *
 * DETERMINISM IS THE POINT. Running this twice with nothing changed produces
 * byte-identical files, which is the only reason a `git diff` over the output
 * means anything at all. Everything variable is excluded by construction — no
 * timestamps, no ULIDs, no export metadata — and a test pins it.
 *
 * The intended loop is: export → commit → review the diff → apply elsewhere
 * with `mad-dash:import`. Running the export on a schedule against production
 * and committing the result also works, and turns "who changed this metric"
 * into a `git log`.
 */
class ExportSemanticModels extends Command
{
    use ResolvesOrganization;

    protected $signature = 'mad-dash:export
        {--org= : Organization slug or ulid (optional when there is only one)}
        {--out= : Destination directory (created if missing)}
        {--model=* : Export only these model slugs}';

    protected $description = 'Export an organization\'s semantic models as YAML (models as code)';

    public function handle(ModelExporter $exporter, TenantContext $tenant): int
    {
        $organization = $this->resolveOrganization($this->option('org'));
        if ($organization === null) {
            return self::INVALID;
        }

        $out = trim((string) $this->option('out'));
        if ($out === '') {
            $this->error('--out=<dir> is required: it is the directory the YAML files are written to.');

            return self::INVALID;
        }

        // The exporter reads through the tenant-scoped models; prime the
        // context from the RESOLVED organization, never from anything ambient.
        $tenant->set($organization);

        try {
            $written = $exporter->write($organization, $out, array_values((array) $this->option('model')));
        } catch (ApiException $exception) {
            $this->error($exception->getMessage());

            return self::FAILURE;
        } finally {
            $tenant->clear();
        }

        foreach ($written as $path) {
            $this->line('  '.$path);
        }

        $models = count($written) - 1; // the index is not a model

        $this->info("Exported {$models} model(s) from '{$organization->slug}' into ".rtrim($out, '/').'/.');

        return self::SUCCESS;
    }
}
