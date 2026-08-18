<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasUlid;
use App\Models\Concerns\TracksDeleter;
use Carbon\CarbonImmutable;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\SoftDeletes;

/**
 * One dated note on a timeline: "v4.2 no ar", "campanha Black Friday",
 * "banco fora do ar 40min".
 *
 * TIME. `occurred_at` is UTC, like every other timestamp in this schema.
 * `all_day` records whether the author gave a time of day: an all-day event is
 * anchored at 00:00 of its LOCAL date (organization timezone), which is what
 * makes "14 de agosto" land on the 14 August bucket of a chart bucketed in
 * São Paulo instead of the 13th. The conversion both ways lives in
 * {@see localAt()} and in TimelineService, never in a controller.
 *
 * ICON/COLOR are per-event OVERRIDES: null means "inherit the timeline", which
 * is what almost every event does — the point of a timeline is that its
 * markers look alike.
 */
class TimelineEvent extends Model
{
    use BelongsToOrganization;
    use HasUlid;
    use SoftDeletes;
    use TracksDeleter;

    protected $fillable = [
        'organization_id', 'timeline_id', 'title', 'description', 'icon',
        'color', 'occurred_at', 'all_day', 'created_by',
    ];

    protected $attributes = [
        'all_day' => true,
    ];

    protected function casts(): array
    {
        return [
            'occurred_at' => 'datetime',
            'all_day' => 'boolean',
        ];
    }

    public function timeline(): BelongsTo
    {
        return $this->belongsTo(Timeline::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    /**
     * The instant this event reads as, in the organization's timezone.
     *
     * A null zone means the organization never chose one, in which case
     * App\Support\Timezone's contract is "no conversion at all" — the stored
     * value is used verbatim, exactly as date buckets are computed on the
     * stored values verbatim. The two have to agree or a marker would land one
     * bucket off for every install that leaves the setting alone.
     */
    public function localAt(?string $timezone): CarbonImmutable
    {
        $at = CarbonImmutable::instance($this->occurred_at ?? now());

        return $timezone === null ? $at : $at->setTimezone($timezone);
    }

    /**
     * Wire shape. `at` is the LOCAL reading (organization timezone) because
     * that is the only one a human can compare against the chart's axis;
     * `atUtc` is kept for clients that need the absolute instant.
     */
    public function toApiArray(?string $timezone = null): array
    {
        $local = $this->localAt($timezone);

        return [
            'ulid' => $this->ulid,
            'timeline' => $this->relationLoaded('timeline') && $this->timeline !== null
                ? ['ulid' => $this->timeline->ulid, 'name' => $this->timeline->name]
                : null,
            'title' => $this->title,
            'description' => $this->description,
            'icon' => $this->icon,
            'color' => $this->color,
            'allDay' => (bool) $this->all_day,
            // 'YYYY-MM-DD' for an all-day event, 'YYYY-MM-DDTHH:MM' otherwise
            // — the two shapes the studio's date/datetime inputs expect back.
            'at' => $this->all_day ? $local->format('Y-m-d') : $local->format('Y-m-d\TH:i'),
            'atUtc' => $this->occurred_at?->toIso8601String(),
            'createdAt' => $this->created_at?->toIso8601String(),
            'updatedAt' => $this->updated_at?->toIso8601String(),
        ];
    }
}
