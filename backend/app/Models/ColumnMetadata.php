<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * Presentation metadata for ONE physical column of one table.
 *
 * Advisory only, exactly like {@see TableMetadata}: hiding `is_del` removes it
 * from pickers, previews and generated models, and changes nothing about a
 * saved widget that already selects it. `semantic_type` reuses the dataset
 * field vocabulary (DatasetValidator::SEMANTIC_TYPES) so a currency column
 * formats as money in the browser the same way it does in a model.
 */
class ColumnMetadata extends Model
{
    use BelongsToOrganization;

    protected $table = 'column_metadata';

    protected $fillable = [
        'organization_id', 'data_source_id', 'table_name', 'column_name',
        'display_name', 'description', 'is_hidden', 'semantic_type',
        'format_options', 'fk_table', 'fk_key_column', 'fk_label_column',
        'orphaned_at',
    ];

    protected function casts(): array
    {
        return [
            'is_hidden' => 'boolean',
            'format_options' => 'array',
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
            && $this->semantic_type === null
            && $this->format_options === null
            && $this->fk_table === null
            && ! $this->is_hidden;
    }

    /**
     * Wire payload. The FK block is present only when a target is configured,
     * so a client can test one key instead of three.
     *
     * @return array<string, mixed>
     */
    public function toApiArray(): array
    {
        $options = $this->format_options;

        return [
            'table' => $this->table_name,
            'column' => $this->column_name,
            'displayName' => $this->display_name,
            'description' => $this->description,
            'hidden' => (bool) $this->is_hidden,
            'semanticType' => $this->semantic_type,
            'formatOptions' => is_array($options) && $options !== [] ? $options : null,
            'fk' => $this->fk_table === null ? null : [
                'table' => $this->fk_table,
                'keyColumn' => $this->fk_key_column,
                'labelColumn' => $this->fk_label_column,
            ],
            'orphanedAt' => $this->orphaned_at?->toIso8601String(),
        ];
    }
}
