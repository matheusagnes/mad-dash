<?php

namespace App\Models;

use App\Services\Browse\SchemaIndexer;
use App\Services\DatabaseManager\SchemaCache;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Throwable;

/**
 * Cached introspection result for a data source (one row per source, filled
 * read-through by {@see SchemaCache}).
 *
 * Saving one also refreshes the flattened `browse_tables` index behind
 * "Explorar dados" ({@see SchemaIndexer}) — hooked here rather than inside
 * SchemaCache so EVERY writer of this row (the scheduled sweep, the
 * read-through miss, a forced refresh) keeps the browser current without
 * knowing the browser exists.
 */
class DataSourceSchema extends Model
{
    protected $fillable = ['data_source_id', 'schema_json', 'tables_count', 'introspected_at'];

    protected function casts(): array
    {
        return [
            'tables_count' => 'integer',
            'introspected_at' => 'datetime',
        ];
    }

    protected static function booted(): void
    {
        // The browse index is DERIVED data: a failure to rebuild it must never
        // fail the schema sync that produced the source of truth. A stale index
        // self-heals on the next sync.
        static::saved(function (DataSourceSchema $row): void {
            try {
                app(SchemaIndexer::class)->indexFromCache($row);
            } catch (Throwable) {
                // Intentionally swallowed — see above.
            }
        });

        static::deleted(function (DataSourceSchema $row): void {
            try {
                app(SchemaIndexer::class)->forget((int) $row->data_source_id);
            } catch (Throwable) {
                // Same reasoning.
            }
        });
    }

    public function dataSource(): BelongsTo
    {
        return $this->belongsTo(DataSource::class);
    }
}
