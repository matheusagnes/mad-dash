<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Services\Browse\SchemaIndexer;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * One row per table/view of one data source — the flattened, indexed
 * projection of `data_source_schemas.schema_json` that "Explorar dados"
 * lists and searches. Written exclusively by {@see SchemaIndexer}.
 *
 * Derived data: it carries no user content, so it has no ulid, no soft
 * deletes and no trash entry. The public identity of a table is the pair
 * (data source ulid, table name).
 */
class BrowseTable extends Model
{
    use BelongsToOrganization;

    protected $fillable = [
        'organization_id', 'data_source_id', 'schema_name', 'table_name',
        'table_type', 'row_estimate', 'columns_count', 'columns_json',
        'search_text', 'synced_at',
    ];

    protected function casts(): array
    {
        return [
            'columns_json' => 'array',
            'row_estimate' => 'integer',
            'columns_count' => 'integer',
            'synced_at' => 'datetime',
        ];
    }

    public function dataSource(): BelongsTo
    {
        return $this->belongsTo(DataSource::class);
    }

    /**
     * Column descriptors as stored ({name, type, isPrimary, isForeign,
     * allowNull}). Always a list, even for a row indexed before columns were
     * readable.
     *
     * @return list<array<string, mixed>>
     */
    public function columns(): array
    {
        $columns = $this->columns_json;

        return is_array($columns) ? array_values(array_filter($columns, is_array(...))) : [];
    }

    /**
     * Wire payload for the browse list. `rowEstimate` is deliberately named
     * an estimate: it is whatever the engine's introspection reported.
     *
     * @return array<string, mixed>
     */
    public function toApiArray(): array
    {
        return [
            'dataSource' => [
                'ulid' => $this->dataSource?->ulid,
                'name' => $this->dataSource?->name,
                'engine' => $this->dataSource?->engine,
            ],
            'schema' => $this->schema_name,
            'name' => $this->table_name,
            'type' => $this->table_type,
            'rowEstimate' => $this->row_estimate,
            'columnsCount' => $this->columns_count,
            'syncedAt' => $this->synced_at?->toIso8601String(),
        ];
    }
}
