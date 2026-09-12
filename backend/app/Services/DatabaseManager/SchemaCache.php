<?php

namespace App\Services\DatabaseManager;

use App\Models\DataSource;
use App\Models\DataSourceSchema;
use App\Services\Access\RowAccessResolver;

/**
 * Read-through cache of client schema introspection into
 * `data_source_schemas` (one row per data source).
 *
 * FRESHNESS. A cached row is served only while it is younger than
 * `mad-dash.schema.ttl_hours` (default 24h). Past that the row is re-read from
 * the client database on the next request — so a schema nobody looks at costs
 * nothing, and a schema somebody opens is never wildly out of date. The
 * scheduled sweep (`mad-dash:sync-schemas`, every six hours) normally refills
 * rows BEFORE they expire, which makes this expiry the fallback path rather
 * than the common one.
 *
 * `$refresh` (the UI's refresh button, `?refresh=1`) bypasses the row entirely
 * and re-introspects regardless of age.
 */
class SchemaCache
{
    /** Fallback when config is missing — matches config/mad-dash.php. */
    public const DEFAULT_TTL_HOURS = 24;

    public function __construct(private readonly QueryRunner $runner = new QueryRunner) {}

    /**
     * @param  array<string, mixed>  $context  audit attribution forwarded to QueryRunner
     * @return array{schema:array,tablesCount:int,introspectedAt:?string,syncedAt:?string,cached:bool}
     */
    public function get(DataSource $dataSource, bool $refresh = false, array $context = []): array
    {
        $rowAccess = app(RowAccessResolver::class)->resolve($dataSource, $context);
        $row = DataSourceSchema::query()->where('data_source_id', $dataSource->id)->first();

        if (! $refresh && $row !== null && $this->isFresh($row)) {
            return [
                'schema' => $rowAccess === null ? (array) json_decode($row->schema_json, true)
                    : SchemaMetadata::only((array) json_decode($row->schema_json, true)),
                'tablesCount' => (int) $row->tables_count,
                'introspectedAt' => $row->introspected_at?->toIso8601String(),
                'syncedAt' => $row->introspected_at?->toIso8601String(),
                'cached' => true,
            ];
        }

        return $this->sync($dataSource, $context);
    }

    /**
     * Introspect the client database and overwrite the cached row. This is the
     * one place that writes `data_source_schemas`; the scheduled job calls it
     * directly, the read path falls through to it.
     *
     * @param  array<string, mixed>  $context  audit attribution forwarded to QueryRunner
     * @return array{schema:array,tablesCount:int,introspectedAt:?string,syncedAt:?string,cached:bool}
     */
    public function sync(DataSource $dataSource, array $context = []): array
    {
        $rowAccess = app(RowAccessResolver::class)->resolve($dataSource, $context);
        // Structure is shared and unfiltered; a restricted refresh stores
        // metadata without global counts, never a person's sampled records.
        $schema = $this->runner->introspect($dataSource, $rowAccess === null, $context);
        $tablesCount = count($schema['tables'] ?? []);

        $row = DataSourceSchema::updateOrCreate(
            ['data_source_id' => $dataSource->id],
            [
                'schema_json' => json_encode($schema, JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES),
                'tables_count' => $tablesCount,
                'introspected_at' => now(),
            ],
        );

        return [
            'schema' => $schema,
            'tablesCount' => $tablesCount,
            'introspectedAt' => $row->introspected_at?->toIso8601String(),
            'syncedAt' => $row->introspected_at?->toIso8601String(),
            'cached' => false,
        ];
    }

    /** A row with no timestamp is treated as stale — it predates the sync feature. */
    private function isFresh(DataSourceSchema $row): bool
    {
        $syncedAt = $row->introspected_at;

        if ($syncedAt === null) {
            return false;
        }

        $hours = (int) config('mad-dash.schema.ttl_hours', self::DEFAULT_TTL_HOURS);

        // A non-positive TTL disables caching entirely (every read re-introspects).
        return $hours > 0 && $syncedAt->greaterThan(now()->subHours($hours));
    }

    /** Cached table count without touching the client database (null = never introspected). */
    public function tablesCount(DataSource $dataSource): ?int
    {
        $count = DataSourceSchema::query()
            ->where('data_source_id', $dataSource->id)
            ->value('tables_count');

        return $count === null ? null : (int) $count;
    }
}
