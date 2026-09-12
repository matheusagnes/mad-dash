<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasGovernance;
use App\Models\Concerns\HasUlid;
use App\Models\Concerns\HasVerification;
use App\Models\Concerns\TracksDeleter;
use App\Services\Access\AccessPolicy;
use App\Services\Dashboards\LayoutDoc;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\HasMany;
use Illuminate\Database\Eloquent\SoftDeletes;
use Illuminate\Support\Facades\Auth;

/**
 * A dashboard: the mutable DRAFT (layout + global filter definitions, both
 * only ever storing sanitizer output — see LayoutSanitizer) plus the publish
 * pointer. `published_version_id`/`published_at` reference the immutable
 * DashboardVersion snapshot viewers and embeds render from; the draft is what
 * editors keep working on (see DashboardPublisher / SpecSourceResolver).
 */
class Dashboard extends Model
{
    use BelongsToOrganization;

    // Favorites / pins (per-list state, no N+1) and the verified badge.
    use HasGovernance;
    use HasUlid;
    use HasVerification;
    use SoftDeletes;
    use TracksDeleter;

    /** Subject token shared with the favorites/pins tables and the API paths. */
    public const GOVERNANCE_SUBJECT = 'dashboard';

    protected $fillable = [
        'organization_id', 'collection_id', 'name', 'slug', 'description',
        'layout_json', 'filters_json', 'refresh_interval_s', 'draft_updated_at', 'created_by',
        'timelines_json',
    ];

    protected $attributes = [
        'layout_json' => '[]',
        'filters_json' => '[]',
    ];

    protected function casts(): array
    {
        return [
            'layout_json' => 'array',
            'filters_json' => 'array',
            'refresh_interval_s' => 'integer',
            // Which timelines annotate this dashboard's time charts: null =
            // every timeline that applies (the default — a new dashboard needs
            // no setup), a list of timeline ulids restricts it, an empty list
            // turns markers off here. A LIVE setting like refresh_interval_s,
            // deliberately outside the version snapshot.
            'timelines_json' => 'array',
            // Caching policy for this dashboard's renders (null = inherit from
            // the data source, then the organization, then the instance
            // default) and the warm-up watermark. Neither is fillable: both are
            // written only through the cache endpoints and the warm sweep.
            'cache_policy' => 'array',
            'cache_warmed_at' => 'datetime',
            'published_at' => 'datetime',
            'draft_updated_at' => 'datetime',
            // Verified content. Neither is fillable: both move only through
            // VerificationService (an admin's act, or an automatic expiry).
            'verified_at' => 'datetime',
            'verification_revoked_at' => 'datetime',
        ];
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    /** The folder this dashboard is filed under (null = uncollected). */
    public function collection(): BelongsTo
    {
        return $this->belongsTo(Collection::class);
    }

    public function versions(): HasMany
    {
        return $this->hasMany(DashboardVersion::class);
    }

    public function publishedVersion(): BelongsTo
    {
        return $this->belongsTo(DashboardVersion::class, 'published_version_id');
    }

    public function shares(): HasMany
    {
        return $this->hasMany(DashboardShare::class);
    }

    /** Public (anonymous) links, active and revoked — see PublicLink. */
    public function publicLinks(): HasMany
    {
        return $this->hasMany(PublicLink::class);
    }

    /**
     * Unique widget ulids referenced by the draft layout. Text/heading cards
     * carry no widget and are skipped; both layout shapes are read (LayoutDoc).
     *
     * @return list<string>
     */
    public function widgetUlids(): array
    {
        $ulids = [];
        foreach (LayoutDoc::widgetItems($this->layout_json) as $item) {
            $widget = $item['widget'] ?? null;
            if (is_string($widget) && $widget !== '') {
                $ulids[$widget] = true;
            }
        }

        return array_keys($ulids);
    }

    /**
     * Full payload (show/store/update responses). Defaults to the DRAFT
     * document; `show` passes the document SpecSourceResolver::resolveDocument
     * picked (the published snapshot's layout/filters once published) so the
     * cells a client draws always match the source its renders execute from.
     *
     * @param  array{layout: array<mixed>, filters: list<mixed>}|null  $document
     */
    public function toApiArray(?array $document = null): array
    {
        return [
            'ulid' => $this->ulid,
            'permissions' => app(AccessPolicy::class)->permissionsFor(Auth::user(), $this),
            'name' => $this->name,
            'slug' => $this->slug,
            'description' => $this->description,
            // Always the current `{tabs, items}` shape, even when the row (or
            // the published snapshot this resolved to) still holds the legacy
            // bare list — see LayoutDoc::normalize. Storage is untouched.
            'layout' => LayoutDoc::normalize($document['layout'] ?? $this->layout_json),
            'filters' => $document['filters'] ?? $this->filters_json ?? [],
            // Viewer-side auto-refresh cadence in seconds (null = off). A live
            // dashboard SETTING, never frozen into a version snapshot.
            'refreshIntervalS' => $this->refresh_interval_s,
            // null = show every applicable timeline; a list restricts it.
            'timelines' => $this->timelines_json,
            'collection' => $this->collection?->toRefArray(),
            'publishedVersion' => $this->published_version_id === null
                ? null
                : $this->publishedVersion?->version,
            'publishedAt' => $this->published_at?->toIso8601String(),
            'draftUpdatedAt' => $this->draft_updated_at?->toIso8601String(),
            // Governance: the star/pin state travels WITH the object, never as
            // a second round trip per card (see HasGovernance).
            'verification' => $this->verificationArray(),
            'createdAt' => $this->created_at?->toIso8601String(),
            'updatedAt' => $this->updated_at?->toIso8601String(),
        ] + $this->governanceArray();
    }

    /** Lightweight payload for the paginated index. */
    public function toSummaryArray(): array
    {
        return [
            'ulid' => $this->ulid,
            'permissions' => app(AccessPolicy::class)->permissionsFor(Auth::user(), $this),
            'name' => $this->name,
            'slug' => $this->slug,
            'description' => $this->description,
            'widgetsCount' => count($this->widgetUlids()),
            'collection' => $this->collection?->toRefArray(),
            'publishedAt' => $this->published_at?->toIso8601String(),
            'draftUpdatedAt' => $this->draft_updated_at?->toIso8601String(),
            'verification' => $this->verificationArray(),
            'updatedAt' => $this->updated_at?->toIso8601String(),
        ] + $this->governanceArray();
    }
}
