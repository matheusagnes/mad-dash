<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\Dataset;
use App\Services\Access\AccelerationAccess;
use App\Services\Access\AccessPolicy;
use App\Services\Materialization\DatasetMaterialization;
use App\Services\Materialization\DatasetMaterializer;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * Dataset persistence: read the state, configure it, refresh it now.
 *
 *   GET  /datasets/{dataset}/materialization
 *   PUT  /datasets/{dataset}/materialization   {mode, schedule?}
 *   POST /datasets/{dataset}/materialize
 *
 * Deliberately its OWN controller rather than three more keys on
 * DatasetController: the config half is a small document with its own
 * validation, and the refresh is a long-running action that needs its own
 * throttle bucket. Bolting either onto the dataset PATCH would have made an
 * ordinary rename able to trigger a warehouse query.
 *
 * Switching the mode back to `off` DROPS the table (through the materializer's
 * purge), because a copy of customer data must not survive in the managed
 * store once the user has said they no longer want it persisted.
 *
 * The refresh runs INLINE. It is one query plus one bulk write, the caller is
 * a human watching a spinner who needs the row count and any failure back, and
 * the documented default stack has no queue worker. Guard rails (row cap, byte
 * cap) bound it and the route carries the heavy-query throttle.
 */
class DatasetMaterializationController extends ApiController
{
    public function __construct(
        private readonly DatasetMaterializer $materializer,
        private readonly AccessPolicy $access,
    ) {}

    public function show(Request $request, string $dataset): JsonResponse
    {
        return $this->ok(app(AccelerationAccess::class)->materialization($this->dataset($request, $dataset)));
    }

    public function update(Request $request, string $dataset): JsonResponse
    {
        $model = $this->dataset($request, $dataset);
        $this->access->assertResourceEditable($request->user(), $model);
        app(AccelerationAccess::class)->assertAllowed($model);
        $current = DatasetMaterialization::of($model);

        $next = $current->withConfig($request->all());

        // Turning persistence off: drop the table AND forget the run facts, so
        // the UI stops claiming a freshness it no longer has.
        if ($current->isEnabled() && ! $next->isEnabled()) {
            $this->materializer->purge($model);
            $next = $next->withoutRun();
        }

        $model->materialization = $next->toStorageArray();
        $model->saveQuietly();

        return $this->ok($next->toApiArray());
    }

    /** "Atualizar agora" — run the materialization immediately. */
    public function refresh(Request $request, string $dataset): JsonResponse
    {
        $model = $this->dataset($request, $dataset);

        $this->access->assertResourceEditable($request->user(), $model);
        app(AccelerationAccess::class)->assertAllowed($model);

        // A dataset that is not configured for persistence has nothing to
        // refresh; saying so beats writing a table nothing will ever read.
        if (! DatasetMaterialization::of($model)->isEnabled()) {
            return $this->ok(
                DatasetMaterialization::of($model)->toApiArray(),
                ['skipped' => 'materialization_off'],
            );
        }

        return $this->ok($this->materializer->run($model)->toApiArray());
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
