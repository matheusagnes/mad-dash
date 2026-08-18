<?php

namespace App\Services\Metadata;

use App\Models\ColumnMetadata;
use App\Models\DataSource;
use App\Models\TableMetadata;
use Illuminate\Support\Facades\Cache;

/**
 * Read side of the metadata layer: one connection's overrides as a
 * {@see MetadataMap}, in ONE round trip, cached.
 *
 * WHY A MAP AND NOT A LOOKUP PER COLUMN. Every screen that renders names
 * renders MANY of them — a 200-column preview, a schema tree, a model picker.
 * A per-column read would be the textbook N+1, so the only supported access
 * pattern is "load the whole connection, then read arrays". `maps()` extends
 * that to a list of connections (the browse catalog spans all of them) with a
 * single query for whatever the cache missed.
 *
 * CACHING. The map is memoised in the request AND in the shared cache next to
 * the schema cache it decorates (`md:metadata:{dataSourceId}`), for
 * `mad-dash.metadata.ttl` seconds. Every writer calls {@see forget()}, so the
 * TTL is a safety net rather than the correctness mechanism: an admin who
 * renames a column sees it renamed on the next request, not five minutes
 * later.
 *
 * TENANCY. It runs from queue workers (the schema sync reconciles orphans)
 * as often as from requests, so it never relies on the ambient TenantContext:
 * rows are addressed by `data_source_id`, which already belongs to exactly one
 * organization, with the global scope dropped.
 */
class MetadataRepository
{
    /** Cache namespace — one prefix, easy to reason about when flushing. */
    private const CACHE_PREFIX = 'md:metadata:';

    /** Per-request memo, keyed by data source id. @var array<int, MetadataMap> */
    private array $memo = [];

    public function forDataSource(DataSource $dataSource): MetadataMap
    {
        return $this->maps([(int) $dataSource->id])[(int) $dataSource->id] ?? MetadataMap::empty();
    }

    public function forDataSourceId(int $dataSourceId): MetadataMap
    {
        return $this->maps([$dataSourceId])[$dataSourceId] ?? MetadataMap::empty();
    }

    /**
     * Maps for several connections at once.
     *
     * @param  list<int>  $dataSourceIds
     * @return array<int, MetadataMap>
     */
    public function maps(array $dataSourceIds): array
    {
        $ids = array_values(array_unique(array_map(intval(...), $dataSourceIds)));
        $out = [];
        $missing = [];

        foreach ($ids as $id) {
            if (isset($this->memo[$id])) {
                $out[$id] = $this->memo[$id];

                continue;
            }

            $cached = Cache::get(self::CACHE_PREFIX.$id);

            if (is_array($cached)) {
                $map = MetadataMap::fromArray($cached);
                $this->memo[$id] = $map;
                $out[$id] = $map;

                continue;
            }

            $missing[] = $id;
        }

        if ($missing !== []) {
            foreach ($this->load($missing) as $id => $payload) {
                Cache::put(self::CACHE_PREFIX.$id, $payload, $this->ttl());
                $map = MetadataMap::fromArray($payload);
                $this->memo[$id] = $map;
                $out[$id] = $map;
            }
        }

        return $out;
    }

    /** Drops one connection's cached map (called by every writer). */
    public function forget(int $dataSourceId): void
    {
        unset($this->memo[$dataSourceId]);
        Cache::forget(self::CACHE_PREFIX.$dataSourceId);
    }

    /**
     * Both tables, unscoped, for a batch of connections — two queries total,
     * whatever the batch size.
     *
     * @param  list<int>  $ids
     * @return array<int, array{tables: array<string, mixed>, columns: array<string, mixed>, fingerprint: string}>
     */
    private function load(array $ids): array
    {
        $payloads = [];

        foreach ($ids as $id) {
            $payloads[$id] = ['tables' => [], 'columns' => [], 'stamp' => []];
        }

        $tables = TableMetadata::query()
            ->withoutGlobalScope('organization')
            ->whereIn('data_source_id', $ids)
            ->get();

        foreach ($tables as $row) {
            $id = (int) $row->data_source_id;
            $payloads[$id]['tables'][(string) $row->table_name] = [
                'displayName' => $row->display_name,
                'description' => $row->description,
                'hidden' => (bool) $row->is_hidden,
                'labelColumn' => $row->label_column,
                'orphanedAt' => $row->orphaned_at?->toIso8601String(),
            ];
            $payloads[$id]['stamp'][] = 't'.$row->id.':'.($row->updated_at?->getTimestamp() ?? 0);
        }

        $columns = ColumnMetadata::query()
            ->withoutGlobalScope('organization')
            ->whereIn('data_source_id', $ids)
            ->get();

        foreach ($columns as $row) {
            $id = (int) $row->data_source_id;
            $options = $row->format_options;
            $payloads[$id]['columns'][(string) $row->table_name][(string) $row->column_name] = [
                'displayName' => $row->display_name,
                'description' => $row->description,
                'hidden' => (bool) $row->is_hidden,
                'semanticType' => $row->semantic_type,
                'formatOptions' => is_array($options) && $options !== [] ? $options : null,
                'fkTable' => $row->fk_table,
                'fkKeyColumn' => $row->fk_key_column,
                'fkLabelColumn' => $row->fk_label_column,
                'orphanedAt' => $row->orphaned_at?->toIso8601String(),
            ];
            $payloads[$id]['stamp'][] = 'c'.$row->id.':'.($row->updated_at?->getTimestamp() ?? 0);
        }

        $out = [];

        foreach ($payloads as $id => $payload) {
            $stamp = $payload['stamp'];
            sort($stamp);

            $out[$id] = [
                'tables' => $payload['tables'],
                'columns' => $payload['columns'],
                'fingerprint' => $stamp === [] ? 'none' : sha1(implode('|', $stamp)),
            ];
        }

        return $out;
    }

    private function ttl(): int
    {
        return max(1, (int) config('mad-dash.metadata.ttl', 300));
    }
}
