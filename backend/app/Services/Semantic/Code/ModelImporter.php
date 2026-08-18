<?php

namespace App\Services\Semantic\Code;

use App\Exceptions\ApiException;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Organization;
use App\Services\Materialization\DatasetMaterialization;
use App\Services\Materialization\DatasetMaterializer;
use App\Services\Semantic\DatasetValidator;
use App\Services\Semantic\DatasetWriter;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Support\Facades\DB;

/**
 * A directory of YAML files → this organization's semantic layer.
 *
 * TWO PHASES, ALWAYS. {@see plan()} reads, resolves and VALIDATES everything
 * without writing a byte; {@see apply()} walks the plan it was given. `--dry-run`
 * is therefore not a simulation of the import — it *is* the import, minus the
 * last step, so a green dry-run in CI means the apply will land.
 *
 * VALIDATION IS THE EXISTING VALIDATOR. Every definition goes through
 * {@see DatasetValidator}, the same instance the model builder and the AI tools
 * save through, and every failure keeps its original code and details. A
 * calculated field that does not parse reports `dataset.invalid_expression`
 * with its {line, col}; a metric over a missing field reports
 * `dataset.unknown_field` with the same "did you mean" suggestion. There is no
 * second validator here and there must never be one: two of them would drift,
 * and the day they did, a model would import successfully and then refuse to
 * render.
 *
 * ALL OR NOTHING. The apply runs inside one transaction. A directory is a
 * coherent description of a semantic layer — half of it applied is a state
 * nobody described and nobody reviewed.
 *
 * WHAT IMPORT NEVER DOES:
 *  - create a connection (it carries credentials and points at a database that
 *    only an operator can choose) — an unresolved `source:` is a conflict;
 *  - move a model to a different connection (the studio does not allow it
 *    either: every widget, cache key and materialized table hangs off it);
 *  - delete anything, unless `--prune` was passed explicitly, and even then it
 *    is a soft delete — the models land in the trash, restorable.
 */
class ModelImporter
{
    public function __construct(
        private readonly DatasetValidator $validator,
        private readonly DatasetWriter $writer,
        private readonly ModelExporter $exporter,
        private readonly DatasetMaterializer $materializer,
    ) {}

    /**
     * Read a file set and describe what applying it would do. Never writes.
     *
     * @param  array<string, string>  $files  relative path → contents
     */
    public function plan(Organization $organization, array $files, bool $prune = false): ModelPlan
    {
        $plan = new ModelPlan($prune);
        $bundle = ModelBundle::split($files);

        if ($bundle['models'] === []) {
            $plan->warn(
                'no_models',
                'No model files found. Expected models/*.yaml (or *.yaml at the root).',
                ['files' => count($files)],
            );
        }

        $refs = new ModelRefs($organization);
        $existing = $this->existing($organization);
        $trashed = $this->trashed($organization);

        $seen = [];

        foreach ($bundle['models'] as $path => $contents) {
            $slug = $this->peekSlug($contents) ?? pathinfo($path, PATHINFO_FILENAME);

            try {
                $entry = $this->planFile($path, $contents, $refs, $existing, $trashed, $seen);
            } catch (ApiException $exception) {
                $plan->add(ModelPlanEntry::conflict($slug, $slug, $path, $exception));

                continue;
            }

            $seen[$entry->model] = $path;
            $plan->add($entry);

            if (basename($path, '.'.pathinfo($path, PATHINFO_EXTENSION)) !== $entry->model) {
                $plan->warn(
                    'file_name_mismatch',
                    "$path declares model '{$entry->model}'; exports name the file after the model.",
                    ['file' => $path, 'model' => $entry->model],
                );
            }
        }

        foreach ($existing as $slug => $dataset) {
            if (isset($seen[$slug])) {
                continue;
            }

            $plan->add($prune
                ? ModelPlanEntry::removed($slug, (string) $dataset->name, (int) $dataset->id)
                : ModelPlanEntry::unmanaged($slug, (string) $dataset->name));
        }

        $this->checkIndex($plan, $bundle['index'], array_keys($seen));

        return $plan;
    }

    /**
     * Apply a plan. Either every change lands or none does.
     *
     * @return array<string, int> the counts that were actually written
     *
     * @throws ApiException when the plan still holds conflicts
     */
    public function apply(Organization $organization, ModelPlan $plan, ?int $userId = null): array
    {
        if ($plan->hasConflicts()) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'Refusing to apply: '.count($plan->of(ModelPlan::CONFLICT)).' model file(s) cannot be applied.',
                422,
                ['conflicts' => array_map(
                    fn (ModelPlanEntry $entry) => ['model' => $entry->model, 'error' => $entry->error],
                    $plan->of(ModelPlan::CONFLICT),
                )],
            );
        }

        $tenant = app(TenantContext::class);
        $previous = $tenant->organization();
        $tenant->set($organization);

        // Dropping a materialized copy touches the managed store, not the app
        // database, so it cannot take part in the transaction — it runs after
        // the commit. The worst a crash in between can do is leave a table
        // nothing reads; the next scheduled run rebuilds it.
        $purge = [];

        try {
            $counts = DB::transaction(function () use ($organization, $plan, $userId, &$purge): array {
                $refs = new ModelRefs($organization);

                foreach ($plan->of(ModelPlan::CREATED) as $entry) {
                    $this->write($entry, $refs, $userId, $purge);
                }
                foreach ($plan->of(ModelPlan::UPDATED) as $entry) {
                    $this->write($entry, $refs, $userId, $purge);
                }
                foreach ($plan->of(ModelPlan::REMOVED) as $entry) {
                    $dataset = Dataset::query()
                        ->withoutGlobalScope('organization')
                        ->find($entry->payload['dataset_id']);
                    $dataset?->delete();
                }

                return $plan->counts();
            });
        } finally {
            $previous === null ? $tenant->clear() : $tenant->set($previous);
        }

        foreach ($purge as $dataset) {
            $this->materializer->purge($dataset);
        }

        return $counts;
    }

    /**
     * One file → one plan entry. Throws ApiException for anything that makes
     * the file inapplicable; the caller turns that into a conflict entry.
     *
     * @param  array<string, Dataset>  $existing
     * @param  array<string, Dataset>  $trashed
     * @param  array<string, string>  $seen
     */
    private function planFile(
        string $path,
        string $contents,
        ModelRefs $refs,
        array $existing,
        array $trashed,
        array $seen,
    ): ModelPlanEntry {
        $document = ModelYaml::parse($contents, $path);

        ModelFormat::assertVersion($document['version'] ?? null);
        ModelFormat::assertKeys($document, ModelFormat::DOCUMENT_KEYS, $path);

        $header = ModelFormat::header($document);
        $slug = $header['model'];
        $name = $header['name'];
        $description = $header['description'];
        $status = $header['status'];
        $collection = $header['collection'];

        if (isset($seen[$slug])) {
            $this->fail("Model '$slug' is declared twice ({$seen[$slug]} and $path).", [
                'model' => $slug,
                'reason' => 'duplicate_model',
                'files' => [$seen[$slug], $path],
            ]);
        }

        $sourceRef = $header['source'];
        $dataSource = $refs->source($sourceRef);
        if ($dataSource === null) {
            $this->fail(
                "Connection '$sourceRef' does not exist in this organization. Connections are never created by an import — they carry credentials.",
                ['model' => $slug, 'field' => 'source', 'reason' => 'unknown_source', 'available' => $refs->sourceSlugs()],
            );
        }
        if ($dataSource->trashed()) {
            $this->fail(
                "Connection '$sourceRef' is in the trash. Restore it before importing models that read from it.",
                ['model' => $slug, 'field' => 'source', 'reason' => 'source_in_trash'],
            );
        }

        // The SAME validator the model builder saves through — same codes,
        // same details, same "did you mean" suggestions.
        $definition = $this->validator->validate(
            ModelFormat::toDefinition($document),
            $dataSource->engine,
        );

        $materialization = $this->materialization($document['materialization'] ?? null, $path);

        $incoming = ModelFormat::toDocument([
            'model' => $slug,
            'name' => $name,
            'description' => $description,
            'source' => $refs->sourceSlugById($dataSource->id),
            'collection' => $collection,
            'status' => $status,
        ], $definition, $materialization);

        $payload = [
            'dataset_id' => null,
            'data_source_id' => $dataSource->id,
            'slug' => $slug,
            'name' => $name,
            'description' => $description,
            'status' => $status,
            'collection' => $collection,
            'definition' => $definition,
            'materialization' => $materialization,
        ];

        $dataset = $existing[$slug] ?? null;

        if ($dataset === null) {
            if (isset($trashed[$slug])) {
                $this->fail(
                    "Model '$slug' is in the trash. Restore it (or empty the trash) before importing a model under the same slug.",
                    ['model' => $slug, 'reason' => 'slug_in_trash'],
                );
            }

            return ModelPlanEntry::created($slug, $name, $path, $payload);
        }

        if ((int) $dataset->data_source_id !== (int) $dataSource->id) {
            $this->fail(
                "Model '$slug' already reads from a different connection. Moving a model between connections is not supported — every widget, cache key and materialized table hangs off it.",
                ['model' => $slug, 'field' => 'source', 'reason' => 'source_change_unsupported'],
            );
        }

        $payload['dataset_id'] = (int) $dataset->id;
        $changes = ModelDiff::between($this->exporter->document($dataset, $refs), $incoming);

        return $changes === []
            ? ModelPlanEntry::unchanged($slug, $name, $path)
            : ModelPlanEntry::updated($slug, $name, $path, $changes, $payload);
    }

    /** Create or update one model from its plan entry. */
    private function write(ModelPlanEntry $entry, ModelRefs $refs, ?int $userId, array &$purge): void
    {
        $payload = $entry->payload;

        $collectionId = $payload['collection'] === null
            ? null
            : $refs->ensureCollection($payload['collection'])->id;

        if ($payload['dataset_id'] === null) {
            $dataSource = DataSource::query()
                ->withoutGlobalScope('organization')
                ->findOrFail($payload['data_source_id']);

            $dataset = $this->writer->create($dataSource, [
                'name' => $payload['name'],
                'description' => $payload['description'],
                'definition' => $payload['definition'],
                'slug' => $payload['slug'],
                'status' => $payload['status'],
                'collection_id' => $collectionId,
            ], $userId);
        } else {
            $dataset = Dataset::query()
                ->withoutGlobalScope('organization')
                ->with('dataSource')
                ->findOrFail($payload['dataset_id']);

            $dataset = $this->writer->update($dataset, [
                'name' => $payload['name'],
                'description' => $payload['description'],
                'definition' => $payload['definition'],
                'status' => $payload['status'],
                'collection_id' => $collectionId,
            ]);
        }

        $this->applyMaterialization($dataset, $payload['materialization'], $purge);
    }

    /**
     * The CONFIG half of the persistence document (mode + schedule). Run state
     * is never imported: it describes a job that ran against a specific
     * database, and claiming a freshness the target environment does not have
     * is the one lie a BI tool must not tell.
     */
    private function applyMaterialization(Dataset $dataset, ?array $config, array &$purge): void
    {
        $current = DatasetMaterialization::of($dataset);
        $next = $current->withConfig($config ?? ['mode' => DatasetMaterialization::MODE_OFF]);

        if ($current->isEnabled() && ! $next->isEnabled()) {
            $purge[] = $dataset;
            $next = $next->withoutRun();
        }

        if ($current->toStorageArray() === $next->toStorageArray()) {
            return;
        }

        $dataset->materialization = $next->toStorageArray();
        $dataset->saveQuietly();
    }

    /** @return array{mode: string, schedule: ?array}|null */
    private function materialization(mixed $node, string $path): ?array
    {
        if ($node === null) {
            return null;
        }

        ModelFormat::assertKeys($node, ModelFormat::MATERIALIZATION_KEYS, "$path.materialization");
        if (isset($node['schedule'])) {
            ModelFormat::assertKeys($node['schedule'], ModelFormat::SCHEDULE_KEYS, "$path.materialization.schedule");
        }

        $state = DatasetMaterialization::off()->withConfig($node);

        return $state->mode === DatasetMaterialization::MODE_OFF
            ? null
            : ['mode' => $state->mode, 'schedule' => $state->schedule];
    }

    /** @return array<string, Dataset> slug → dataset */
    private function existing(Organization $organization): array
    {
        return Dataset::query()
            ->withoutGlobalScope('organization')
            ->where('organization_id', $organization->id)
            ->orderBy('slug')
            ->get()
            ->keyBy('slug')
            ->all();
    }

    /** @return array<string, Dataset> */
    private function trashed(Organization $organization): array
    {
        return Dataset::query()
            ->withoutGlobalScope('organization')
            ->onlyTrashed()
            ->where('organization_id', $organization->id)
            ->get()
            ->keyBy('slug')
            ->all();
    }

    /**
     * Cheap peek at `model:` so a file that fails to parse can still be
     * reported under a name a human recognises.
     */
    private function peekSlug(string $contents): ?string
    {
        return preg_match('/^model:\s*["\']?([a-z0-9-]+)["\']?\s*$/m', $contents, $matches) === 1
            ? $matches[1]
            : null;
    }

    /** The index is advisory: drift is a warning, never a failed import. */
    private function checkIndex(ModelPlan $plan, ?string $index, array $applied): void
    {
        if ($index === null) {
            return;
        }

        try {
            $parsed = ModelYaml::parse($index, ModelExporter::INDEX_FILE);
            ModelFormat::assertVersion($parsed['version'] ?? null);
        } catch (ApiException $exception) {
            $plan->warn('index_unreadable', $exception->getMessage(), $exception->details);

            return;
        }

        $listed = [];
        foreach ($parsed['models'] ?? [] as $entry) {
            if (is_array($entry) && is_string($entry['model'] ?? null)) {
                $listed[] = $entry['model'];
            }
        }

        sort($listed);
        sort($applied);

        if ($listed !== $applied) {
            $plan->warn(
                'index_drift',
                'index.yaml lists a different set of models than the directory holds. Regenerate it with mad-dash:export.',
                ['listed' => $listed, 'found' => $applied],
            );
        }
    }

    private function fail(string $message, array $details = []): never
    {
        throw new ApiException(ErrorCodes::VALIDATION_FAILED, $message, 422, $details);
    }
}
