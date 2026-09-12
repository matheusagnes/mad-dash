<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasGovernance;
use App\Models\Concerns\HasUlid;
use App\Models\Concerns\TracksDeleter;
use App\Services\Query\QueryCache;
use App\Support\Json;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\SoftDeletes;

/**
 * A saved visualization. `kind` selects the spec dialect (model|sql|pivot —
 * M1 supports sql only) and `spec` holds the canonical widget spec
 * ({sql, params, map, display, limit?}). `spec_hash` is recomputed on every
 * save from the canonical JSON encoding (key order does not matter), so
 * result-cache keys and change detection stay stable.
 *
 * The API `show` response includes `spec` (the builder needs the SQL), but a
 * render/preview response NEVER carries the SQL — see WidgetRenderer.
 */
class Widget extends Model
{
    use BelongsToOrganization;

    // Favorites / pins (per-list state, no N+1). A widget carries no verified
    // badge: it is a cell of a dashboard, and the dashboard is what is claimed.
    use HasGovernance;
    use HasUlid;
    use SoftDeletes;
    use TracksDeleter;

    /** Subject token shared with the favorites/pins tables and the API paths. */
    public const GOVERNANCE_SUBJECT = 'widget';

    public const KINDS = ['model', 'sql', 'pivot'];

    /** Trusted, transient dashboard document for rendering; never stored or serialized. */
    public ?array $dashboardRenderDocument = null;

    protected $fillable = [
        'organization_id', 'collection_id', 'dataset_id', 'data_source_id',
        'kind', 'name', 'description', 'spec', 'created_by',
    ];

    protected function casts(): array
    {
        return [
            'spec' => 'array',
        ];
    }

    protected static function booted(): void
    {
        static::saving(function (Widget $widget): void {
            $widget->spec_hash = Json::hash($widget->spec ?? []);
        });

        // Result-cache invalidation: any persisted change may reshape the
        // render (spec, dataset link, data source), so the widget's cached
        // results are flushed. Stale keys would miss anyway (spec_hash is a
        // key ingredient) — flushing keeps the store clean.
        static::saved(function (Widget $widget): void {
            if ($widget->wasChanged() || $widget->wasRecentlyCreated) {
                app(QueryCache::class)->forgetWidget($widget->id);
            }
        });

        static::deleted(function (Widget $widget): void {
            app(QueryCache::class)->forgetWidget($widget->id);
        });
    }

    public function dataSource(): BelongsTo
    {
        return $this->belongsTo(DataSource::class);
    }

    public function dataset(): BelongsTo
    {
        return $this->belongsTo(Dataset::class);
    }

    /** The folder this widget is filed under (null = uncollected). */
    public function collection(): BelongsTo
    {
        return $this->belongsTo(Collection::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }
}
