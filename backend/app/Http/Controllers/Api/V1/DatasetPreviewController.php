<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\Dataset;
use App\Services\Access\AccessPolicy;
use App\Services\Access\RowAccessResolver;
use App\Services\Access\RowQueryPermit;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\Query\ResultLimiter;
use App\Services\Query\ResultNormalizer;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\SqlBuilder;
use App\Services\Widgets\QueryErrorTranslator;
use App\Services\Widgets\WidgetRenderer;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Throwable;

/**
 * POST /datasets/{ulid}/preview {query: {dimensions, metrics, filters?,
 * orderBy?, limit?}, params?: {name: value}} — runs the query spec against
 * the SAVED dataset through the semantic pipeline (DatasetCompiler →
 * SqlBuilder → QueryRunner → ResultNormalizer), capped at the preview row
 * limit. Never cached, always audited (source 'preview'). `params` feeds a
 * SQL-BASED dataset's declared base params (request → default → null;
 * required missing → 422 params.invalid); it is ignored for table-based
 * datasets.
 *
 * Response (frontend contract, features/datasets/types.ts):
 *   data:  {columns: string[] (display labels in SELECT order), rows}
 *   meta:  {rowCount, truncated, execMs, warnings, columns, fanoutSafe,
 *          dedupedAliases} — meta.columns carries the full CompiledQuery
 *          column objects ({key, ref, label, type, bucket?}) merged with the
 *          executed result's normalized types; fanoutSafe/dedupedAliases
 *          report whether a to-many join could inflate these numbers.
 * The response NEVER contains the SQL.
 */
class DatasetPreviewController extends ApiController
{
    public function __construct(
        private readonly DatasetCompiler $compiler,
        private readonly SqlBuilder $builder,
        private readonly QueryRunner $runner,
        private readonly ResultNormalizer $normalizer,
        private readonly ResultLimiter $limiter,
        private readonly QueryErrorTranslator $errors,
        private readonly AccessPolicy $access,
    ) {}

    public function preview(Request $request, string $dataset): JsonResponse
    {
        // Tenant AND access scope — a dataset over a restricted data source (or
        // in a restricted collection) is a 404, exactly like a cross-tenant ulid.
        $model = $this->access
            ->scopeItems(Dataset::query()->with('dataSource'), $request->user())
            ->where('ulid', $dataset)
            ->firstOrFail();

        $data = $request->validate([
            'query' => ['required', 'array'],
            'params' => ['sometimes', 'array'],
        ]);

        $dataSource = $model->dataSource;
        if ($dataSource === null) {
            throw new ApiException(
                ErrorCodes::DATASOURCE_INVALID,
                'The dataset\'s data source no longer exists.',
                422,
            );
        }

        $rowAccess = app(RowAccessResolver::class)->resolve($dataSource, ['user' => $request->user()]);
        $compiledDataset = $this->compiler->compile(
            is_array($model->definition) ? $model->definition : [],
            $dataSource->engine,
        );
        $compiled = $this->builder->build(
            $compiledDataset,
            $data['query'],
            $dataSource->engine,
            $dataSource->server_version,
            (int) config('mad-dash.limits.preview_rows', 100),
            $this->builder->resolveBaseParams($compiledDataset, $data['params'] ?? []),
            // Same bucketing zone as a render, so the preview a modeller sees
            // is the one the dashboard will show.
            app(TenantContext::class)->organization()?->timezone ?: null,
            $rowAccess?->scope,
        );

        try {
            $result = $this->runner->run($dataSource, $compiled->sql, $compiled->bindings, [
                'source' => 'preview',
                'dataset_id' => $model->id,
                'user_id' => $request->user()?->id,
                'user' => $request->user(),
                'row_permit' => $rowAccess === null ? null : RowQueryPermit::issue($rowAccess, $compiled),
            ]);
        } catch (Throwable $e) {
            // The audit row was already written by the runner; translate for the wire.
            throw $this->errors->translate($e, $this->mayExposeDriverErrors($request));
        }

        $normalized = $this->normalizer->normalize(
            $result['rows'] ?? [],
            array_map(
                fn (array $c) => ['name' => $c['name'], 'native_type' => $c['type']],
                $result['columns'] ?? [],
            ),
        );

        ['rows' => $rows, 'truncated' => $truncated] = $this->limiter->truncate($normalized['rows'], $compiled->limit);
        ['rows' => $rows, 'truncatedCells' => $truncatedCells] = $this->limiter->capCells(
            $rows,
            (int) config('mad-dash.limits.cell_bytes', 4096),
        );

        // CompiledQuery columns merged with the result's normalized types.
        $columns = [];
        foreach ($compiled->columns as $i => $column) {
            $columns[] = ['resultType' => $normalized['columns'][$i]['type'] ?? $column['type']] + $column;
        }

        $warnings = $compiled->warnings;
        if ($truncatedCells) {
            $warnings = [...$warnings, 'cells_truncated'];
        }

        $payload = [
            'data' => [
                'columns' => array_column($compiled->columns, 'label'),
                'rows' => $rows,
            ],
            'meta' => [
                'rowCount' => count($rows),
                'truncated' => $truncated,
                'execMs' => $result['execMs'] ?? null,
                'warnings' => $warnings,
                'columns' => $columns,
                // Fan-out trust signal: whether a to-many join could still
                // inflate these numbers, and which aliases were deduplicated
                // to make sure it cannot (see FanoutPlanner).
                'fanoutSafe' => $compiled->fanoutSafe,
                'dedupedAliases' => $compiled->deduplicatedAliases,
            ],
        ];

        WidgetRenderer::assertNoSqlKey($payload);

        return $this->ok($payload['data'], $payload['meta']);
    }

    /** Raw driver messages are owner/admin-only (same gate as WidgetRenderer). */
    private function mayExposeDriverErrors(Request $request): bool
    {
        if (! config('mad-dash.security.expose_driver_errors', true)) {
            return false;
        }

        $organization = app(TenantContext::class)->organization();
        if ($organization === null) {
            return false;
        }

        return in_array($request->user()?->roleIn($organization), ['owner', 'admin'], true);
    }
}
