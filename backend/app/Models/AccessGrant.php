<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * One member's access to one RESTRICTED subject (a data source or a
 * collection). Unrestricted subjects are visible to the whole organization;
 * stored grants take effect only while a subject is restricted.
 *
 * The subject is addressed by (`subject_type`, `subject_id`) rather than by two
 * separate pivot tables: both kinds carry identical columns and AccessPolicy
 * always reads them together. There is no FK on `subject_id` (it points at two
 * tables), so {@see purge()} runs from the subjects' `deleted` hooks.
 *
 * No ulid: grants are never addressed from a URL — they are always managed
 * through their subject's `/access` endpoint.
 */
class AccessGrant extends Model
{
    use BelongsToOrganization;

    public const SUBJECT_DATASOURCE = 'datasource';

    public const SUBJECT_COLLECTION = 'collection';

    /** The closed subject vocabulary — adding one is an API contract change. */
    public const SUBJECTS = [self::SUBJECT_DATASOURCE, self::SUBJECT_COLLECTION];

    protected $fillable = [
        'organization_id', 'permission', 'subject_type', 'subject_id', 'user_id', 'created_by',
    ];

    protected function casts(): array
    {
        return ['subject_id' => 'integer', 'user_id' => 'integer'];
    }

    public function user(): BelongsTo
    {
        return $this->belongsTo(User::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    /**
     * Drops every grant on one subject. Called from the subject's `deleted`
     * hook, which also fires on a SOFT delete — the tenant scope is dropped on
     * purpose so a deletion cleans up whatever context it runs in (queue jobs,
     * console commands).
     */
    public static function purge(string $subjectType, int $subjectId): void
    {
        GroupAccessGrant::withoutGlobalScope('organization')
            ->where('subject_type', $subjectType)->where('subject_id', $subjectId)->delete();

        static::withoutGlobalScope('organization')
            ->where('subject_type', $subjectType)
            ->where('subject_id', $subjectId)
            ->delete();
    }
}
