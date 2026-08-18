<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use Illuminate\Database\Eloquent\Model;

/**
 * One (organization, dashboard, day) bucket of cache health: how many cell
 * renders were answered from the result cache, how many had to execute, and
 * the total pipeline wall time behind both.
 *
 * Counters, not events — see the migration for why. The AVERAGE render time is
 * derived at read time (`render_ms / (hits + misses)`) so the stored numbers
 * stay additive under concurrent increments.
 */
class DashboardCacheStat extends Model
{
    use BelongsToOrganization;

    protected $fillable = [
        'organization_id', 'dashboard_id', 'day', 'hits', 'misses', 'render_ms',
    ];

    /**
     * `day` is deliberately NOT cast to a date. It is the third column of the
     * upsert's unique key, and a date cast would round-trip it through the
     * connection's datetime format ("2026-08-18 00:00:00") — so the recorder's
     * `where('day', '2026-08-18')` would match nothing, every increment would
     * fall through to an insert, and the counters would silently stop adding
     * up. It stays a plain `YYYY-MM-DD` string on both sides of the wire.
     */
    protected function casts(): array
    {
        return [
            'hits' => 'integer',
            'misses' => 'integer',
            'render_ms' => 'integer',
        ];
    }
}
