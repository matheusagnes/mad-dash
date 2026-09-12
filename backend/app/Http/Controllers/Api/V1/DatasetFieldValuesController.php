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
use App\Support\ErrorCodes;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Cache;
use Throwable;

/**
 * GET /datasets/{ulid}/field-values?field=name&search=&limit=
 *
 * Distinct values of one dataset field (filter option sources: dashboard
 * filter dropdowns, the builder's value pickers). Compiled through the SAME
 * semantic pipeline as any model query — a single-dimension, no-metric query
 * whose GROUP BY yields SELECT DISTINCT semantics — so the field ref resolves
 * only by dataset lookup (unknown → 422 dataset.unknown_field + suggestion).
 * NULL is excluded (useless as a filter option); `search` narrows string
 * fields with a `contains` filter (LIKE-escaped, bound).
 *
 * Results are capped at limits.field_values_rows and cached for 60 seconds
 * per (dataset ulid + definition hash + field + search + limit) — its own
 * small cache, independent of QueryCache.
 */
class DatasetFieldValuesController extends ApiController
{
    private const CACHE_TTL_SECONDS = 60;

    public function __construct(
        private readonly DatasetCompiler $compiler,
        private readonly SqlBuilder $builder,
        private readonly QueryRunner $runner,
        private readonly ResultNormalizer $normalizer,
        private readonly ResultLimiter $limiter,
        private readonly QueryErrorTranslator $errors,
        private readonly AccessPolicy $access,
    ) {}

    public function index(Request $request, string $dataset): JsonResponse
    {
        // Tenant AND access scope — a dataset over a restricted data source (or
        // in a restricted collection) is a 404, exactly like a cross-tenant ulid.
        $model = $this->access
            ->scopeItems(Dataset::query()->with('dataSource'), $request->user())
            ->where('ulid', $dataset)
            ->firstOrFail();

        $params = $request->validate([
            'field' => ['required', 'string', 'max:64'],
            'search' => ['sometimes', 'nullable', 'string', 'max:255'],
            'limit' => ['sometimes', 'integer', 'min:1'],
        ]);

        $field = $params['field'];
        $search = trim((string) ($params['search'] ?? ''));
        $cap = (int) config('mad-dash.limits.field_values_rows', 200);
        $limit = min((int) ($params['limit'] ?? $cap), $cap);

        $dataSource = $model->dataSource;
        if ($dataSource === null) {
            throw new ApiException(
                ErrorCodes::DATASOURCE_INVALID,
                'The dataset\'s data source no longer exists.',
                422,
            );
        }

        $rowAccess = app(RowAccessResolver::class)->resolve($dataSource, ['user' => $request->user()]);
        $cacheKey = 'md:fv:'.$model->ulid.':'.$model->definition_hash.':'
            .sha1($field.'|'.$search.'|'.$limit)
            .($rowAccess === null ? '' : ':'.$rowAccess->fingerprint);

        $cached = Cache::get($cacheKey);
        if (is_array($cached)) {
            return $this->ok($cached, ['cache' => 'hit', 'rowCount' => count($cached['values'] ?? [])]);
        }

        $compiledDataset = $this->compiler->compile(
            is_array($model->definition) ? $model->definition : [],
            $dataSource->engine,
        );

        $filters = [['field' => $field, 'op' => 'is_not_null']];
        if ($search !== ''
            && $compiledDataset->hasField($field)
            && $compiledDataset->field($field)['type'] === 'string') {
            $filters[] = ['field' => $field, 'op' => 'contains', 'value' => $search];
        }

        // Single dimension, no metrics: GROUP BY d0 == SELECT DISTINCT.
        // An unknown field fails ref resolution → 422 dataset.unknown_field.
        // SQL-based datasets run on their param DEFAULTS here (a required
        // param without one is a 422 params.invalid — declare a default to
        // feed filter option sources).
        $compiled = $this->builder->build($compiledDataset, [
            'dimensions' => [$field],
            'metrics' => [],
            'filters' => $filters,
            'orderBy' => [['ref' => $field, 'dir' => 'asc']],
            'limit' => $limit,
        ], $dataSource->engine, $dataSource->server_version, $cap, $this->builder->resolveBaseParams($compiledDataset, []),
            rowScope: $rowAccess?->scope);

        try {
            $result = $this->runner->run($dataSource, $compiled->sql, $compiled->bindings, [
                'source' => 'preview',
                'dataset_id' => $model->id,
                'user_id' => $request->user()?->id,
                'user' => $request->user(),
                'row_permit' => $rowAccess === null ? null : RowQueryPermit::issue($rowAccess, $compiled),
            ]);
        } catch (Throwable $e) {
            throw $this->errors->translate($e, exposeDriverMessage: false);
        }

        $normalized = $this->normalizer->normalize(
            $result['rows'] ?? [],
            array_map(
                fn (array $c) => ['name' => $c['name'], 'native_type' => $c['type']],
                $result['columns'] ?? [],
            ),
        );

        ['rows' => $rows, 'truncated' => $truncated] = $this->limiter->truncate($normalized['rows'], $compiled->limit);

        $payload = [
            'field' => $field,
            'values' => array_column($rows, 0),
        ];

        Cache::put($cacheKey, $payload, self::CACHE_TTL_SECONDS);

        return $this->ok($payload, [
            'cache' => 'miss',
            'rowCount' => count($payload['values']),
            'truncated' => $truncated,
        ]);
    }
}
