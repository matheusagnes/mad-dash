<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasGovernance;
use App\Models\Concerns\HasUlid;
use App\Models\Concerns\HasVerification;
use App\Models\Concerns\TracksDeleter;
use App\Services\Access\AccelerationAccess;
use App\Services\Access\AccessPolicy;
use App\Services\Materialization\DatasetMaterialization;
use App\Services\Materialization\DatasetMaterializer;
use App\Services\Materialization\RollupBuilder;
use App\Services\Query\QueryCache;
use App\Support\Json;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\SoftDeletes;
use Illuminate\Support\Facades\Auth;

/**
 * A semantic model ("dataset") over one data source: tables + joins +
 * fields (columns or safe calculated expressions) + named metrics. The
 * definition is validated by DatasetValidator on every save and compiled by
 * DatasetCompiler at query time.
 *
 * Content versioning: `definition_hash` is the canonical-JSON sha1 of the
 * definition and `version` increments ONLY when that hash actually changes —
 * a cosmetic rename (name/description) or a key-order-only edit never bumps.
 * Result-cache keys embed (hash, version), and the saved hook flushes this
 * dataset's cached query results whenever the hash moves.
 */
class Dataset extends Model
{
    use BelongsToOrganization;

    // Favorites / pins (per-list state, no N+1) and the verified badge, whose
    // expiry is wired to `definition_hash` moving — see GovernanceServiceProvider.
    use HasGovernance;
    use HasUlid;
    use HasVerification;
    use SoftDeletes;
    use TracksDeleter;

    /** Subject token shared with the favorites/pins tables and the API paths. */
    public const GOVERNANCE_SUBJECT = 'dataset';

    protected $fillable = [
        'organization_id', 'collection_id', 'data_source_id', 'name', 'slug',
        'description', 'definition', 'status', 'created_by',
    ];

    /** Model-level defaults so a freshly created row serializes correctly. */
    protected $attributes = [
        'status' => 'draft',
        'version' => 1,
    ];

    protected function casts(): array
    {
        return [
            'definition' => 'array',
            // Persistence document {mode, schedule, last_run_at, …} — read and
            // written only through App\Services\Materialization.
            'materialization' => 'array',
            // Verified content. Neither is fillable: both move only through
            // VerificationService (an admin's act, or an automatic expiry).
            'verified_at' => 'datetime',
            'verification_revoked_at' => 'datetime',
        ];
    }

    protected static function booted(): void
    {
        static::saving(function (Dataset $dataset): void {
            // Set explicitly (not just as a DB default) so the in-memory
            // model serializes the right version straight after create.
            if (! $dataset->exists && empty($dataset->version)) {
                $dataset->version = 1;
            }

            if (! $dataset->isDirty('definition')) {
                return;
            }

            $hash = Json::hash($dataset->definition ?? []);
            if ($hash === $dataset->definition_hash) {
                return; // canonically identical — no version bump, no flush
            }

            $dataset->definition_hash = $hash;
            if ($dataset->exists) {
                $dataset->version = ((int) ($dataset->version ?? 1)) + 1;
            }
        });

        // Flush cached query results when the definition content moved.
        static::saved(function (Dataset $dataset): void {
            if (! $dataset->wasChanged('definition_hash')) {
                return;
            }

            app(QueryCache::class)->forgetDataset($dataset->id);

            // A materialized table is a snapshot of the OLD projection: its
            // columns are the old field list. Serving queries compiled against
            // the new definition from it would be wrong (missing columns at
            // best, silently different values at worst), so an edit drops the
            // table and resets the run state — the dataset goes back to
            // querying its source until the next materialization run.
            $state = DatasetMaterialization::of($dataset);
            if ($state->lastRunAt !== null || $state->status !== DatasetMaterialization::STATUS_IDLE) {
                app(DatasetMaterializer::class)->purge($dataset);
                $dataset->materialization = $state->withoutRun()->toStorageArray();
                $dataset->saveQuietly();
            }

            // Pre-aggregations are stale for a stronger reason: a metric may
            // keep its NAME while changing what it aggregates, so the stored
            // numbers would answer the new question with the old answer. The
            // configuration survives (the rollups are still what the user
            // asked for) — only the stored tables and the run facts go, and
            // the next scheduled run rebuilds them.
            app(RollupBuilder::class)->forgetDataset($dataset);
        });

        static::deleted(function (Dataset $dataset): void {
            app(QueryCache::class)->forgetDataset($dataset->id);

            // Prune the materialized table on delete AND on soft delete: a
            // copy of customer data must not survive in the managed store
            // after the user believes they removed the dataset. The run facts
            // go with it (`forget`, not `purge`) — a restored dataset whose
            // document still claimed a fresh table would route straight at a
            // table this very hook had just dropped.
            app(DatasetMaterializer::class)->forget($dataset);

            // Same reasoning for the pre-aggregations: their tables hold
            // customer numbers and must not outlive the model in the managed
            // store. The rows themselves cascade with the dataset (and come
            // back, empty, with a restore).
            app(RollupBuilder::class)->forgetDataset($dataset);
        });
    }

    public function dataSource(): BelongsTo
    {
        return $this->belongsTo(DataSource::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    /** The folder this dataset is filed under (null = uncollected). */
    public function collection(): BelongsTo
    {
        return $this->belongsTo(Collection::class);
    }

    /** Wire payload — mirrors frontend/src/features/datasets/types.ts Dataset. */
    public function toApiArray(?bool $accelerationAllowedForPage = null): array
    {
        return [
            'ulid' => $this->ulid,
            'permissions' => app(AccessPolicy::class)->permissionsFor(Auth::user(), $this),
            'name' => $this->name,
            'slug' => $this->slug,
            'description' => $this->description,
            'dataSource' => $this->dataSource === null ? null : [
                'ulid' => $this->dataSource->ulid,
                'name' => $this->dataSource->name,
                'engine' => $this->dataSource->engine,
            ],
            'collection' => $this->collection?->toRefArray(),
            'definition' => $this->definition,
            'version' => (int) $this->version,
            'status' => $this->status,
            // Persistence state + freshness. Always present (an unconfigured
            // dataset reports mode "off") so the UI never has to branch on a
            // missing key to decide whether to draw the badge.
            'materialization' => app(AccelerationAccess::class)->materialization($this, $accelerationAllowedForPage),
            // Governance: the star/pin state travels WITH the object, never as
            // a second round trip per card (see HasGovernance).
            'verification' => $this->verificationArray(),
            'updatedAt' => $this->updated_at?->toIso8601String(),
        ] + $this->governanceArray();
    }
}
