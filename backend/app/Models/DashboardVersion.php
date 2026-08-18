<?php

namespace App\Models;

use App\Models\Concerns\HasUlid;
use App\Services\Dashboards\LayoutDoc;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use LogicException;

/**
 * An IMMUTABLE frozen snapshot of a dashboard (see VersionSnapshotter for the
 * shape). Versions are append-only history: publishing appends, rollback
 * appends — nothing ever mutates or deletes a row through Eloquent (both
 * throw). The only way a version disappears is the database-level cascade
 * when its dashboard is force-deleted.
 *
 * No BelongsToOrganization: tenancy is inherited through the dashboard, and
 * every code path reaches versions via an already-scoped Dashboard.
 */
class DashboardVersion extends Model
{
    use HasUlid;

    public const SOURCES = ['manual', 'publish', 'rollback'];

    /** Append-only: created_at exists, updated_at does not. */
    public const UPDATED_AT = null;

    protected $fillable = [
        'dashboard_id', 'version', 'snapshot', 'content_hash',
        'source', 'notes', 'created_by',
    ];

    protected function casts(): array
    {
        return [
            'snapshot' => 'array',
            'version' => 'integer',
        ];
    }

    protected static function booted(): void
    {
        static::updating(function (): void {
            throw new LogicException('Dashboard versions are immutable.');
        });

        static::deleting(function (): void {
            throw new LogicException('Dashboard versions are append-only and cannot be deleted.');
        });
    }

    public function dashboard(): BelongsTo
    {
        return $this->belongsTo(Dashboard::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    /** List/detail payload; `current` marks the published pointer. */
    public function toApiArray(bool $current): array
    {
        return [
            'ulid' => $this->ulid,
            'version' => (int) $this->version,
            'source' => $this->source,
            'notes' => $this->notes,
            'contentHash' => $this->content_hash,
            'createdBy' => $this->creator === null ? null : [
                'ulid' => $this->creator->ulid,
                'name' => $this->creator->name,
            ],
            'createdAt' => $this->created_at?->toIso8601String(),
            'current' => $current,
        ];
    }

    /**
     * Detail payload: the raw snapshot minus the dataset DEFINITIONS (they are
     * by far the largest part and the version list/compare UI doesn't need
     * them — the full snapshot stays server-side for rendering/rollback).
     *
     * The layout is served in the current `{tabs, items}` shape even when the
     * frozen document is the legacy bare list. This payload is already a
     * PROJECTION of the snapshot rather than the frozen bytes (see the dataset
     * trimming right below), and everything that depends on the bytes —
     * `content_hash`, rollback, render resolution — reads the column, never
     * this method.
     */
    public function toDetailArray(bool $current): array
    {
        $snapshot = $this->snapshot ?? [];

        $snapshot['layout'] = LayoutDoc::normalize($snapshot['layout'] ?? null);

        $snapshot['datasets'] = array_map(
            fn (array $dataset) => ['name' => $dataset['name'] ?? null, 'version' => $dataset['version'] ?? null],
            is_array($snapshot['datasets'] ?? null) ? $snapshot['datasets'] : [],
        );

        return $this->toApiArray($current) + ['snapshot' => $snapshot];
    }
}
