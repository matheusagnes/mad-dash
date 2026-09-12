<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasGovernance;
use App\Models\Concerns\HasUlid;
use App\Models\Concerns\TracksDeleter;
use App\Services\Access\AccessPolicy;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\HasMany;
use Illuminate\Database\Eloquent\SoftDeletes;
use Illuminate\Support\Facades\Auth;

/**
 * A folder grouping dashboards, widgets and datasets of one organization.
 * Membership lives on the item (`collection_id`, null = uncollected), so a
 * collection never owns its content: deleting one UNCOLLECTS the items
 * (CollectionWriter::delete) instead of cascading.
 *
 * `color` is a token NAME from {@see COLORS} — never a hex value. The frontend
 * maps each token onto a theme color so collections stay readable in both
 * light and dark mode; an unknown/absent color renders as the neutral chip.
 */
class Collection extends Model
{
    use BelongsToOrganization;

    // Favorites / pins (per-list state, no N+1).
    use HasGovernance;
    use HasUlid;
    use SoftDeletes;
    use TracksDeleter;

    /** Subject token shared with the favorites/pins tables and the API paths. */
    public const GOVERNANCE_SUBJECT = 'collection';

    /** The fixed palette. Adding a token here is an API contract change. */
    public const COLORS = ['blue', 'teal', 'amber', 'violet', 'pink', 'green', 'red', 'slate'];

    protected $fillable = [
        'organization_id', 'name', 'slug', 'description', 'color', 'created_by',
        // `restricted` is deliberately NOT fillable: only the /access endpoint
        // (AccessGrantWriter) flips it, so an ordinary rename cannot.
    ];

    protected $attributes = [
        'restricted' => false,
    ];

    protected function casts(): array
    {
        return ['restricted' => 'boolean'];
    }

    protected static function booted(): void
    {
        // Access grants carry no FK (their subject is polymorphic) and this
        // fires on a soft delete too, so they are pruned explicitly.
        static::deleted(function (Collection $collection): void {
            AccessGrant::purge(AccessGrant::SUBJECT_COLLECTION, (int) $collection->id);
        });
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    public function dashboards(): HasMany
    {
        return $this->hasMany(Dashboard::class);
    }

    public function widgets(): HasMany
    {
        return $this->hasMany(Widget::class);
    }

    public function datasets(): HasMany
    {
        return $this->hasMany(Dataset::class);
    }

    /**
     * Full payload. `counts` reflects what withCount() loaded; the one path
     * that does not load it is `store`, where a brand-new collection really
     * does hold nothing, so the zeros are accurate rather than a placeholder.
     */
    public function toApiArray(): array
    {
        return [
            'ulid' => $this->ulid,
            'permissions' => app(AccessPolicy::class)->permissionsFor(Auth::user(), $this),
            'name' => $this->name,
            'slug' => $this->slug,
            'description' => $this->description,
            'color' => $this->color,
            // Granular permissions: the chips show a lock on a restricted
            // folder. A member who cannot see one never receives it at all.
            'restricted' => (bool) $this->restricted,
            'counts' => [
                'dashboards' => (int) ($this->dashboards_count ?? 0),
                'widgets' => (int) ($this->widgets_count ?? 0),
                'datasets' => (int) ($this->datasets_count ?? 0),
            ],
            'createdAt' => $this->created_at?->toIso8601String(),
            'updatedAt' => $this->updated_at?->toIso8601String(),
            // Governance: the star/pin state travels WITH the object, never as
            // a second round trip per chip (see HasGovernance).
        ] + $this->governanceArray();
    }

    /** Compact reference embedded in dashboard/widget/dataset payloads. */
    public function toRefArray(): array
    {
        return [
            'ulid' => $this->ulid,
            'permissions' => app(AccessPolicy::class)->permissionsFor(Auth::user(), $this),
            'name' => $this->name,
            'color' => $this->color,
        ];
    }
}
