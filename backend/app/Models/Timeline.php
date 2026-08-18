<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasUlid;
use App\Models\Concerns\TracksDeleter;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\HasMany;
use Illuminate\Database\Eloquent\SoftDeletes;

/**
 * A named, colored collection of dated events ("Releases", "Campanhas",
 * "Incidentes") drawn as vertical markers on every time chart it applies to.
 *
 * SCOPE decides WHERE the timeline's events may appear:
 *   org       both FKs null — every temporal chart in the organization;
 *   dashboard `dashboard_id` set — only that dashboard's charts;
 *   dataset   `dataset_id` set — only charts reading that dataset (on any
 *             dashboard, including ad-hoc renders of those widgets).
 * The scope lives here rather than on the individual event because the unit a
 * dashboard turns on and off is a timeline, not a note.
 *
 * ARCHIVED vs DELETED are different states on purpose. Archiving keeps the
 * history (a finished campaign) but stops drawing it; deleting moves the whole
 * timeline — events included — to the trash, from where it is restorable.
 */
class Timeline extends Model
{
    use BelongsToOrganization;
    use HasUlid;
    use SoftDeletes;
    use TracksDeleter;

    /** Marker glyphs the studio and the block renderers both understand. */
    public const ICONS = ['flag', 'rocket', 'alert', 'star', 'bell', 'cart', 'wrench', 'calendar'];

    public const DEFAULT_ICON = 'flag';

    public const DEFAULT_COLOR = 'var(--c-1)';

    protected $fillable = [
        'organization_id', 'name', 'description', 'icon', 'color', 'archived',
        'dataset_id', 'dashboard_id', 'created_by',
    ];

    protected $attributes = [
        'icon' => self::DEFAULT_ICON,
        'color' => self::DEFAULT_COLOR,
        'archived' => false,
    ];

    protected function casts(): array
    {
        return [
            'archived' => 'boolean',
        ];
    }

    public function events(): HasMany
    {
        return $this->hasMany(TimelineEvent::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    public function dataset(): BelongsTo
    {
        return $this->belongsTo(Dataset::class);
    }

    public function dashboard(): BelongsTo
    {
        return $this->belongsTo(Dashboard::class);
    }

    /** 'org' | 'dashboard' | 'dataset' — derived, never stored twice. */
    public function scopeKind(): string
    {
        if ($this->dashboard_id !== null) {
            return 'dashboard';
        }

        return $this->dataset_id === null ? 'org' : 'dataset';
    }

    /**
     * Wire shape. `eventsCount` rides along when the caller eager-loaded the
     * count (the listing does; a single show does not).
     */
    public function toApiArray(): array
    {
        return [
            'ulid' => $this->ulid,
            'name' => $this->name,
            'description' => $this->description,
            'icon' => $this->icon,
            'color' => $this->color,
            'archived' => (bool) $this->archived,
            'scope' => $this->scopeKind(),
            // The subject a scoped timeline is attached to, by public id, so
            // the studio can name it without a second round trip.
            'dashboard' => $this->relationLoaded('dashboard') && $this->dashboard !== null
                ? ['ulid' => $this->dashboard->ulid, 'name' => $this->dashboard->name]
                : null,
            'dataset' => $this->relationLoaded('dataset') && $this->dataset !== null
                ? ['ulid' => $this->dataset->ulid, 'name' => $this->dataset->name]
                : null,
            'eventsCount' => $this->events_count === null ? null : (int) $this->events_count,
            'createdAt' => $this->created_at?->toIso8601String(),
            'updatedAt' => $this->updated_at?->toIso8601String(),
        ];
    }
}
