<?php

namespace App\Models;

use App\Services\DatabaseManager\QueryRunner;
use Illuminate\Database\Eloquent\Model;

/**
 * Append-only audit of one execution against a client database (who/source/
 * status/rows/timing). Written by {@see QueryRunner}
 * on EVERY execution — success or error. `created_at` only; audit rows are
 * never updated or deleted, and carry raw ids (no FKs) so they outlive their
 * subjects.
 */
class QueryRun extends Model
{
    public const UPDATED_AT = null;

    protected $fillable = [
        'organization_id', 'data_source_id', 'widget_id', 'dashboard_id', 'dataset_id',
        'source', 'source_fingerprint', 'user_id', 'embed_jti', 'sql', 'bindings_count',
        'status', 'row_count', 'exec_ms', 'cache_hit', 'error', 'created_at',
    ];

    protected function casts(): array
    {
        return [
            'bindings_count' => 'integer',
            'row_count' => 'integer',
            'exec_ms' => 'integer',
            'cache_hit' => 'boolean',
            'created_at' => 'datetime',
        ];
    }
}
