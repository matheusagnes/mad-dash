<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\Dataset;
use App\Models\DatasetRollup;
use App\Services\Access\AccelerationAccess;
use App\Services\Access\AccessPolicy;
use App\Services\Materialization\RollupBuilder;
use App\Services\Materialization\RollupDefinition;
use App\Services\Materialization\RollupSuggester;
use App\Services\Semantic\DatasetCompiler;
use App\Support\ErrorCodes;
use App\Support\ScheduleDoc;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Throwable;

/**
 * Pre-aggregations of one model.
 *
 *   GET    /datasets/{dataset}/rollups                    list + suggestions
 *   POST   /datasets/{dataset}/rollups                    {name, definition, schedule}
 *   PUT    /datasets/{dataset}/rollups/{rollup}           same payload
 *   DELETE /datasets/{dataset}/rollups/{rollup}           drops the stored table too
 *   POST   /datasets/{dataset}/rollups/{rollup}/refresh   "atualizar agora"
 *
 * A definition is validated TWICE on write: once for shape
 * ({@see RollupDefinition::validate}) and once against the model itself
 * ({@see RollupBuilder::assertBuildable}), which compiles the aggregate query
 * without executing it. That second pass is what turns "unknown metric",
 * "countDistinct cannot be pre-aggregated" and "this dimension sits on the
 * to-many side of a join" into a 422 the editor sees while the form is still
 * open, instead of a failed refresh an hour later.
 *
 * Changing a definition DROPS the stored table: the numbers in it answer the
 * previous question. The rollup goes back to `idle` and the next run (or the
 * "atualizar agora" button) rebuilds it.
 *
 * The refresh runs INLINE, exactly like the materialization one and for the
 * same reasons: one query plus one bulk write, a human watching a spinner, and
 * a documented default stack with no queue worker. It carries the heavy-query
 * throttle bucket.
 */
class DatasetRollupController extends ApiController
{
    public function __construct(
        private readonly RollupBuilder $builder,
        private readonly RollupSuggester $suggester,
        private readonly AccessPolicy $access,
        private readonly DatasetCompiler $compiler = new DatasetCompiler,
    ) {}

    public function index(Request $request, string $dataset): JsonResponse
    {
        $model = $this->dataset($request, $dataset);
        if (! app(AccelerationAccess::class)->allowed($model)) {
            return $this->ok([], ['suggestions' => [], 'detailsRestricted' => true]);
        }
        $rollups = $this->rollups($model);
        $analysis = $this->analyze($model, $rollups);

        return $this->ok(
            array_map(
                // `usage` answers the question the panel could not: is this
                // stored summary actually answering anything, and if not why.
                fn (DatasetRollup $rollup) => $rollup->toApiArray()
                    + ['usage' => $analysis['verdicts'][$rollup->ulid] ?? null],
                $rollups,
            ),
            ['suggestions' => $analysis['suggestions']],
        );
    }

    public function store(Request $request, string $dataset): JsonResponse
    {
        $model = $this->dataset($request, $dataset);
        $this->access->assertResourceEditable($request->user(), $model);
        app(AccelerationAccess::class)->assertAllowed($model);

        $existing = DatasetRollup::query()->where('dataset_id', $model->id)->count();
        if ($existing >= DatasetRollup::MAX_PER_DATASET) {
            throw new ApiException(
                ErrorCodes::ROLLUP_INVALID,
                'A model may have at most '.DatasetRollup::MAX_PER_DATASET.' pre-aggregations.',
                422,
                ['field' => 'name', 'reason' => 'too_many'],
            );
        }

        $payload = $this->payload($request, $model);

        $rollup = new DatasetRollup([
            'organization_id' => $model->organization_id,
            'dataset_id' => $model->id,
            'created_by' => $request->user()?->id,
            'name' => $payload['name'],
            'definition' => $payload['definition'],
            'schedule' => $payload['schedule'],
        ]);
        $this->save($rollup);

        return $this->created($rollup->toApiArray());
    }

    public function update(Request $request, string $dataset, string $rollup): JsonResponse
    {
        $model = $this->dataset($request, $dataset);
        $this->access->assertResourceEditable($request->user(), $model);
        app(AccelerationAccess::class)->assertAllowed($model);
        $target = $this->rollup($model, $rollup);
        $payload = $this->payload($request, $model);

        $definitionChanged = $target->definition !== $payload['definition'];

        $target->fill([
            'name' => $payload['name'],
            'definition' => $payload['definition'],
            'schedule' => $payload['schedule'],
        ]);
        $this->save($target);

        if ($definitionChanged) {
            // The stored numbers answer the previous question.
            $this->builder->purge($target);
        }

        return $this->ok($target->fresh()->toApiArray());
    }

    public function destroy(Request $request, string $dataset, string $rollup): JsonResponse
    {
        $model = $this->dataset($request, $dataset);
        $this->access->assertResourceEditable($request->user(), $model);
        app(AccelerationAccess::class)->assertAllowed($model);
        $target = $this->rollup($model, $rollup);

        // Drop the table BEFORE the row: the row is how the store knows which
        // table belonged to this rollup.
        $this->builder->purge($target);
        $target->delete();

        return $this->ok(['deleted' => true]);
    }

    /** "Atualizar agora" — build the pre-aggregation immediately. */
    public function refresh(Request $request, string $dataset, string $rollup): JsonResponse
    {
        $model = $this->dataset($request, $dataset);
        $this->access->assertResourceEditable($request->user(), $model);
        app(AccelerationAccess::class)->assertAllowed($model);
        $target = $this->rollup($model, $rollup);

        return $this->ok($this->builder->run($target)->toApiArray());
    }

    /**
     * Shape + model validation in one place, so create and update refuse
     * exactly the same things.
     *
     * @return array{name: string, definition: array, schedule: array}
     */
    private function payload(Request $request, Dataset $dataset): array
    {
        $name = $request->input('name');
        if (! is_string($name) || trim($name) === '' || mb_strlen($name) > 120) {
            throw new ApiException(
                ErrorCodes::ROLLUP_INVALID,
                'A pre-aggregation needs a name (up to 120 characters).',
                422,
                ['field' => 'name'],
            );
        }

        $definition = RollupDefinition::validate($request->input('definition'));

        // A pre-aggregation with no cadence is a table that is written once
        // and then quietly rots. Refused rather than invented, exactly as
        // materialization refuses `table` without a schedule.
        $schedule = ScheduleDoc::validate($request->input('schedule'), ErrorCodes::ROLLUP_INVALID);

        $this->builder->assertBuildable($dataset, $definition);

        return [
            'name' => trim($name),
            'definition' => $definition->toArray(),
            'schedule' => $schedule,
        ];
    }

    /** Saves, translating the (dataset_id, name) uniqueness into a 422. */
    private function save(DatasetRollup $rollup): void
    {
        $duplicate = DatasetRollup::query()
            ->where('dataset_id', $rollup->dataset_id)
            ->where('name', $rollup->name)
            ->when($rollup->exists, fn ($query) => $query->whereKeyNot($rollup->getKey()))
            ->exists();

        if ($duplicate) {
            throw new ApiException(
                ErrorCodes::ROLLUP_INVALID,
                'This model already has a pre-aggregation with that name.',
                422,
                ['field' => 'name', 'reason' => 'duplicate_name'],
            );
        }

        $rollup->save();
    }

    /** @return list<DatasetRollup> */
    private function rollups(Dataset $dataset): array
    {
        return DatasetRollup::query()
            ->where('dataset_id', $dataset->id)
            ->orderBy('name')
            ->limit(DatasetRollup::MAX_PER_DATASET)
            ->get()
            ->all();
    }

    /**
     * Usage-derived suggestions plus the per-rollup verdict, in one pass over
     * the model's widgets. A model whose definition no longer compiles still
     * lists its rollups — it simply has nothing to say about them, rather than
     * failing the whole screen.
     *
     * @param  list<DatasetRollup>  $existing
     * @return array{
     *     suggestions: list<array<string, mixed>>,
     *     verdicts: array<string, array{matches: int, reason: string|null}>,
     * }
     */
    private function analyze(Dataset $dataset, array $existing): array
    {
        try {
            $compiled = $this->compiler->compile(
                is_array($dataset->definition) ? $dataset->definition : [],
                $dataset->dataSource?->engine,
            );

            return $this->suggester->analyze($dataset, $compiled, $existing);
        } catch (Throwable) {
            return ['suggestions' => [], 'verdicts' => []];
        }
    }

    private function rollup(Dataset $dataset, string $ulid): DatasetRollup
    {
        return DatasetRollup::query()
            ->where('dataset_id', $dataset->id)
            ->where('ulid', $ulid)
            ->firstOrFail();
    }

    /** Tenant + collection + data-source scoped; unreachable is a 404. */
    private function dataset(Request $request, string $ulid): Dataset
    {
        return $this->access
            ->scopeItems(Dataset::query(), $request->user())
            ->where('ulid', $ulid)
            ->firstOrFail();
    }
}
