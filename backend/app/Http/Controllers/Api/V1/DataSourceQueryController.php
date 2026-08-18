<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\DataSource;
use App\Services\Access\AccessPolicy;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\Query\NamedParamBinder;
use App\Services\Query\ResultLimiter;
use App\Services\Query\ResultNormalizer;
use App\Services\Query\SqlGuard;
use App\Services\Widgets\QueryErrorTranslator;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Throwable;

/**
 * POST /datasources/{ulid}/query — the SQL studio: ad-hoc read-only
 * execution for editors building a widget. Same fences as a widget render
 * (SqlGuard → NamedParamBinder → forced LIMIT at the preview cap →
 * audited QueryRunner → normalization → cell caps), without a widget spec:
 * placeholders are free-form here (an unbound one binds null, supporting the
 * optional-filter idiom) — the declared-set equality only applies at save
 * time. Driver errors go through the same QueryErrorTranslator.
 */
class DataSourceQueryController extends ApiController
{
    public function __construct(
        private readonly QueryRunner $runner,
        private readonly SqlGuard $sqlGuard,
        private readonly NamedParamBinder $binder,
        private readonly ResultLimiter $limiter,
        private readonly ResultNormalizer $normalizer,
        private readonly QueryErrorTranslator $errors,
        private readonly AccessPolicy $access,
    ) {}

    public function query(Request $request, string $datasource): JsonResponse
    {
        $data = $request->validate([
            'sql' => ['required', 'string', 'max:65535'],
            'params' => ['sometimes', 'array'],
        ]);

        // Tenant AND access scope — a restricted connector the caller was not
        // granted is a 404, exactly like a cross-tenant ulid.
        $dataSource = $this->access
            ->scopeDataSources(DataSource::query(), $request->user())
            ->where('ulid', $datasource)
            ->firstOrFail();

        $this->sqlGuard->validate($data['sql'], $dataSource->engine);

        // Scalars only; the binder splices nothing but `?` into the SQL.
        $values = [];
        foreach (($data['params'] ?? []) as $name => $value) {
            if (is_string($name) && (is_scalar($value) || $value === null)) {
                $values[$name] = $value === '' ? null : $value;
            }
        }

        [$boundSql, $bindings] = $this->binder->bind($data['sql'], $values, $dataSource->engine);

        $limit = (int) config('mad-dash.limits.preview_rows', 100);
        $wrapped = $this->limiter->wrap($boundSql, $limit);

        try {
            $result = $this->runner->run($dataSource, $wrapped, $bindings, [
                'source' => 'preview',
                'user_id' => $request->user()?->id,
            ]);
        } catch (Throwable $e) {
            throw $this->errors->translate($e, $this->mayExposeDriverErrors($request));
        }

        $normalized = $this->normalizer->normalize(
            $result['rows'] ?? [],
            array_map(
                fn (array $c) => ['name' => $c['name'], 'native_type' => $c['type']],
                $result['columns'] ?? [],
            ),
        );

        ['rows' => $rows, 'truncated' => $truncated] = $this->limiter->truncate($normalized['rows'], $limit);
        ['rows' => $rows] = $this->limiter->capCells($rows, (int) config('mad-dash.limits.cell_bytes', 4096));

        return $this->ok([
            'columns' => $normalized['columns'],
            'rows' => $rows,
            'rowCount' => count($rows),
            'execMs' => $result['execMs'] ?? null,
            'truncated' => $truncated,
        ]);
    }

    /** Raw driver messages are owner/admin-only (plus the global config gate). */
    private function mayExposeDriverErrors(Request $request): bool
    {
        if (! config('mad-dash.security.expose_driver_errors', true)) {
            return false;
        }

        $organization = app(TenantContext::class)->organization();
        $role = $organization !== null ? $request->user()?->roleIn($organization) : null;

        return in_array($role, ['owner', 'admin'], true);
    }
}
