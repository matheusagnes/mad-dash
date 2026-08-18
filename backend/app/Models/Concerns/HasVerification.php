<?php

namespace App\Models\Concerns;

use App\Models\User;
use App\Services\Governance\VerificationService;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * "This one is the official one" — for dashboards and semantic models.
 *
 * THREE states, and the third is the whole point:
 *  - none    — `verified_at` is null; no badge.
 *  - verified — verified and nothing has changed since.
 *  - stale   — verified once, then the content moved (a new published version,
 *    an edited model definition). The badge does NOT silently disappear: it
 *    reports "verificado em 12/03, alterado desde então", because a badge that
 *    vanishes teaches nobody anything while a stale badge lies.
 *
 * State transitions live in {@see VerificationService}; this trait only reads.
 */
trait HasVerification
{
    public function verifier(): BelongsTo
    {
        return $this->belongsTo(User::class, 'verified_by');
    }

    /** True only while the badge is still trustworthy. */
    public function isVerified(): bool
    {
        return $this->verified_at !== null && $this->verification_revoked_at === null;
    }

    /** Narrows a list to currently-verified rows (the "verificado" filter). */
    public function scopeOnlyVerified(Builder $query): Builder
    {
        return $query
            ->whereNotNull($query->qualifyColumn('verified_at'))
            ->whereNull($query->qualifyColumn('verification_revoked_at'));
    }

    /**
     * Ranking primitive for search: currently-verified rows first, everything
     * else after, without changing the caller's secondary ordering. Expressed
     * as a CASE so it behaves identically on sqlite, mysql and postgres.
     */
    public function scopeOrderByVerified(Builder $query): Builder
    {
        $verified = $query->qualifyColumn('verified_at');
        $revoked = $query->qualifyColumn('verification_revoked_at');

        return $query->orderByRaw(
            "case when {$verified} is not null and {$revoked} is null then 0 else 1 end",
        );
    }

    /**
     * The badge payload, or null when the object was never verified. The
     * verifier's name is included only when the relation is already loaded —
     * a list page loads it once for the whole page, and nothing here may
     * trigger a query per card.
     */
    public function verificationArray(): ?array
    {
        if ($this->verified_at === null) {
            return null;
        }

        $stale = $this->verification_revoked_at !== null;

        return [
            'state' => $stale ? 'stale' : 'verified',
            'verifiedAt' => $this->verified_at?->toIso8601String(),
            'verifiedBy' => $this->relationLoaded('verifier') ? $this->verifier?->name : null,
            'note' => $this->verification_note,
            'staleSince' => $this->verification_revoked_at?->toIso8601String(),
            // 'dashboard_published' | 'model_changed' — an i18n key, not copy.
            'reason' => $this->verification_revoked_reason,
        ];
    }
}
