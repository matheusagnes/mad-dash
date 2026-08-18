<?php

namespace App\Http\Controllers\Api\V1\Browse;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\XrayRun;
use App\Services\Access\AccessPolicy;
use App\Services\Browse\BrowseCatalog;
use App\Services\Browse\TableModelBuilder;
use App\Services\Browse\XrayBuilder;
use App\Services\Browse\XrayPlanner;
use App\Support\ErrorCodes;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * POST   /browse/xray              — generate a dashboard from a table or model
 * GET    /browse/xray/{dashboard}  — the provenance row, for the editor banner
 * DELETE /browse/xray/{dashboard}  — "descartar": trash everything it created
 *
 * The generator is deterministic and free: no LLM, no key, no network beyond
 * the one sampled profile query. The response is the new dashboard's ulid, and
 * the studio navigates straight into its editor.
 *
 * `labels` is the naming vocabulary the client sends in the user's language
 * (`kpis`, `rowCount`, `overTime`, `by`, `sample` for the widget titles;
 * `sum`, `avg`, `of` for the metric labels of a model X-ray generates); the
 * server composes names from it and falls back to neutral English when it is
 * absent. The API has no translation catalog of its own, and generated object
 * names are content the user will edit, not UI strings.
 */
class XrayController extends ApiController
{
    /**
     * Keys of the naming vocabulary. The first five are consumed by
     * {@see XrayPlanner} (widget titles), the rest by
     * {@see TableModelBuilder::DEFAULT_LABELS} (metric
     * labels) — and the widget titles are composed FROM those metric labels,
     * so both halves have to arrive together or a title ends up bilingual.
     */
    private const LABEL_KEYS = ['kpis', 'rowCount', 'overTime', 'by', 'sample', 'sum', 'avg', 'of'];

    public function __construct(
        private readonly BrowseCatalog $catalog,
        private readonly XrayBuilder $xray,
        private readonly AccessPolicy $access,
    ) {}

    public function store(Request $request): JsonResponse
    {
        $data = $request->validate([
            'datasource' => ['sometimes', 'nullable', 'string', 'max:64'],
            'table' => ['sometimes', 'nullable', 'string', 'max:191'],
            'dataset' => ['sometimes', 'nullable', 'string', 'max:64'],
            'name' => ['sometimes', 'nullable', 'string', 'max:120'],
            'modelName' => ['sometimes', 'nullable', 'string', 'max:120'],
            'labels' => ['sometimes', 'array'],
            'labels.*' => ['string', 'max:60'],
        ]);

        $labels = array_intersect_key(
            is_array($data['labels'] ?? null) ? $data['labels'] : [],
            array_flip(self::LABEL_KEYS),
        );

        $result = isset($data['dataset']) && $data['dataset'] !== null
            ? $this->fromDataset($request, $data, $labels)
            : $this->fromTable($request, $data, $labels);

        return $this->created(
            $result['dashboard']->toApiArray(),
            ['xray' => $result['run']->toApiArray()],
        );
    }

    public function show(Request $request, string $dashboard): JsonResponse
    {
        $model = $this->dashboard($request, $dashboard);
        $run = $this->xray->runFor($model);

        // Absent provenance is a normal answer, not an error: most dashboards
        // were built by hand and the editor asks about every one of them.
        return $this->ok($run?->toApiArray());
    }

    public function destroy(Request $request, string $dashboard): JsonResponse
    {
        $model = $this->dashboard($request, $dashboard);
        $run = $this->xray->runFor($model);

        if ($run === null) {
            throw (new ModelNotFoundException)->setModel(Dashboard::class);
        }

        $this->xray->discard($run);

        return $this->noContent();
    }

    /**
     * @param  array<string, mixed>  $data
     * @param  array<string, string>  $labels
     * @return array{dashboard: Dashboard, run: XrayRun}
     */
    private function fromTable(Request $request, array $data, array $labels): array
    {
        if (! isset($data['datasource'], $data['table'])) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'Send either {dataset} or {datasource, table}.',
                422,
                ['field' => 'table'],
            );
        }

        $table = $this->catalog->table($request->user(), $data['datasource'], $data['table']);
        $dataSource = $table->dataSource;

        if ($dataSource === null) {
            throw (new ModelNotFoundException)->setModel(DataSource::class);
        }

        return $this->xray->fromTable(
            $dataSource,
            $table,
            $request->user(),
            $data['name'] ?? null,
            $data['modelName'] ?? null,
            $labels,
        );
    }

    /**
     * @param  array<string, mixed>  $data
     * @param  array<string, string>  $labels
     * @return array{dashboard: Dashboard, run: XrayRun}
     */
    private function fromDataset(Request $request, array $data, array $labels): array
    {
        $dataset = $this->access
            ->scopeItems(Dataset::query()->with('dataSource'), $request->user())
            ->where('ulid', $data['dataset'])
            ->firstOrFail();

        return $this->xray->fromDataset($dataset, $request->user(), $data['name'] ?? null, $labels);
    }

    /** Tenant + access scoped: a dashboard the member cannot see is a 404. */
    private function dashboard(Request $request, string $ulid): Dashboard
    {
        return $this->access
            ->scopeByCollection(Dashboard::query(), $request->user())
            ->where('ulid', $ulid)
            ->firstOrFail();
    }
}
