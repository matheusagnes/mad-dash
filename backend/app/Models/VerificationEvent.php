<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Services\Governance\VerificationService;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * One entry of the verification audit trail. Append-only: nothing updates a
 * row, and the current state lives on the subject itself (so a list page never
 * joins this table).
 *
 * Written exclusively by {@see VerificationService} — including the automatic
 * `expired` rows, whose actor is null because no human did it.
 */
class VerificationEvent extends Model
{
    use BelongsToOrganization;

    public const ACTION_VERIFIED = 'verified';

    public const ACTION_UNVERIFIED = 'unverified';

    public const ACTION_EXPIRED = 'expired';

    /** Why an automatic expiry fired. Doubles as the frontend's i18n key. */
    public const REASON_PUBLISHED = 'dashboard_published';

    public const REASON_MODEL_CHANGED = 'model_changed';

    public $timestamps = false;

    protected $fillable = [
        'organization_id', 'subject_type', 'subject_id',
        'action', 'reason', 'note', 'actor_id', 'occurred_at',
    ];

    protected function casts(): array
    {
        return [
            'subject_id' => 'integer',
            'occurred_at' => 'datetime',
        ];
    }

    public function actor(): BelongsTo
    {
        return $this->belongsTo(User::class, 'actor_id');
    }

    public function toApiArray(): array
    {
        return [
            'action' => $this->action,
            'reason' => $this->reason,
            'note' => $this->note,
            'actor' => $this->actor?->name,
            'occurredAt' => $this->occurred_at?->toIso8601String(),
        ];
    }
}
