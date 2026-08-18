<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * Presentation metadata for ONE physical table of one connection.
 *
 * Advisory only: nothing here is a query input. `hidden` removes the table
 * from browse lists, model pickers and generated models; every widget that
 * already queries it keeps working unchanged.
 *
 * Identity is the pair (data source, table name) — never a foreign key to
 * `browse_tables`, which is rebuilt wholesale on every schema sync.
 */
class TableMetadata extends Model
{
    use BelongsToOrganization;

    protected $table = 'table_metadata';

    protected $fillable = [
        'organization_id', 'data_source_id', 'table_name', 'display_name',
        'description', 'is_hidden', 'label_column', 'orphaned_at',
    ];

    protected function casts(): array
    {
        return [
            'is_hidden' => 'boolean',
            'orphaned_at' => 'datetime',
        ];
    }

    public function dataSource(): BelongsTo
    {
        return $this->belongsTo(DataSource::class);
    }

    /** True when every attribute is at its default — the row carries nothing. */
    public function isEmpty(): bool
    {
        return $this->display_name === null
            && $this->description === null
            && $this->label_column === null
            && ! $this->is_hidden;
    }

    /**
     * Wire payload. `null` display name means "no override" — clients fall
     * back to the physical name, so the API never invents a label.
     *
     * @return array<string, mixed>
     */
    public function toApiArray(): array
    {
        return [
            'table' => $this->table_name,
            'displayName' => $this->display_name,
            'description' => $this->description,
            'hidden' => (bool) $this->is_hidden,
            'labelColumn' => $this->label_column,
            'orphanedAt' => $this->orphaned_at?->toIso8601String(),
        ];
    }
}
