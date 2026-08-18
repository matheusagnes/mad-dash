<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Services\Usage\UsageRecorder;
use App\Services\Usage\UsageSummary;
use Illuminate\Database\Eloquent\Model;

/**
 * One recorded product-usage fact: a dashboard was viewed, or a widget was
 * rendered, on one channel, at one instant.
 *
 * Append-only and aggregate-only — nothing updates a row, and nothing reads
 * one by id. Written exclusively by {@see UsageRecorder}
 * AFTER the response has been sent, read exclusively by
 * {@see UsageSummary}, deleted exclusively by
 * `mad-dash:prune-usage`.
 *
 * Tenancy comes from BelongsToOrganization like every other model, so the
 * admin summary is scoped without the controller having to remember. There is
 * no HasUlid and no SoftDeletes on purpose — see the migration's docblock.
 * `$timestamps = false` because `occurred_at` is the only time this table has.
 */
class UsageEvent extends Model
{
    use BelongsToOrganization;

    public const CHANNEL_STUDIO = 'studio';

    public const CHANNEL_EMBED = 'embed';

    public const CHANNEL_PUBLIC = 'public';

    /** Every channel a usage event can arrive on, in reporting order. */
    public const CHANNELS = [self::CHANNEL_STUDIO, self::CHANNEL_EMBED, self::CHANNEL_PUBLIC];

    public const KIND_DASHBOARD_VIEW = 'dashboard_view';

    public const KIND_WIDGET_RENDER = 'widget_render';

    public const SUBJECT_DASHBOARD = 'dashboard';

    public const SUBJECT_WIDGET = 'widget';

    public $timestamps = false;

    protected $fillable = [
        'organization_id', 'user_id', 'channel', 'kind',
        'subject_type', 'subject_id', 'occurred_at', 'meta',
    ];

    protected function casts(): array
    {
        return [
            'subject_id' => 'integer',
            'occurred_at' => 'datetime',
            'meta' => 'array',
        ];
    }
}
