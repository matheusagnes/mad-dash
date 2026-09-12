<?php

namespace App\Services\Query;

use App\Models\DataSource;
use App\Models\User;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\Widgets\QueryErrorTranslator;
use App\Support\TenantContext;
use Throwable;

/**
 * "Detect fields" probe for a DRAFT base SELECT — the SQL-dataset editor's
 * scaffold helper and the AI assistant's probe_dataset_sql tool.
 *
 * Validates the SQL (SqlGuard, fail-closed) before any dataset exists, binds
 * the declared params' DEFAULTS (missing → null, which is the
 * `(:x IS NULL OR …)` idiom; the exact-set placeholder rule only applies at
 * dataset save), executes at the preview cap and returns the result COLUMNS
 * (+ up to SAMPLE_ROWS sample rows). Nothing persists; the result never
 * echoes the SQL back.
 */
class SqlProbeRunner
{
    public const SAMPLE_ROWS = 20;

    public function __construct(
        private readonly QueryRunner $runner,
        private readonly SqlGuard $sqlGuard,
        private readonly NamedParamBinder $binder,
        private readonly ResultLimiter $limiter,
        private readonly ResultNormalizer $normalizer,
        private readonly QueryErrorTranslator $errors,
    ) {}

    /**
     * @param  list<array<string, mixed>>  $params  declared param descriptors ({name, default?})
     * @return array{columns: list<array{name: string, type: string}>, rows: list<list<mixed>>, meta: array{rowCount: int, execMs: ?int, truncated: bool}}
     */
    public function probe(DataSource $dataSource, string $sql, array $params = [], ?User $user = null): array
    {
        $this->sqlGuard->validate($sql, $dataSource->engine);

        // Declared DEFAULTS only (scalars) — probe runs before values exist.
        $values = [];
        foreach ($params as $param) {
            if (is_array($param) && is_string($param['name'] ?? null)) {
                $default = $param['default'] ?? null;
                $values[$param['name']] = is_scalar($default) && $default !== '' ? $default : null;
            }
        }

        // The binder splices nothing but `?` into the SQL; values bind via PDO.
        [$boundSql, $bindings] = $this->binder->bind($sql, $values, $dataSource->engine);

        $limit = (int) config('mad-dash.limits.preview_rows', 100);
        $wrapped = $this->limiter->wrap($boundSql, $limit);

        try {
            $result = $this->runner->run($dataSource, $wrapped, $bindings, [
                'source' => 'preview',
                'user' => $user,
                'user_id' => $user?->id,
            ]);
        } catch (Throwable $e) {
            throw $this->errors->translate($e, $this->mayExposeDriverErrors($user));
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

        return [
            'columns' => $normalized['columns'],
            'rows' => array_slice($rows, 0, self::SAMPLE_ROWS),
            'meta' => [
                'rowCount' => count($rows),
                'execMs' => $result['execMs'] ?? null,
                'truncated' => $truncated || count($rows) > self::SAMPLE_ROWS,
            ],
        ];
    }

    /** Raw driver messages are owner/admin-only (plus the global config gate). */
    public function mayExposeDriverErrors(?User $user): bool
    {
        if (! config('mad-dash.security.expose_driver_errors', true)) {
            return false;
        }

        $organization = app(TenantContext::class)->organization();
        $role = $organization !== null ? $user?->roleIn($organization) : null;

        return in_array($role, ['owner', 'admin'], true);
    }
}
