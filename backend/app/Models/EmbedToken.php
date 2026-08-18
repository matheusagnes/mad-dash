<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * Ledger row for one issued embed JWT — the server-side half of the token:
 * revocation state (revoked_at, checked with a 60s cache on every embed
 * request), audit (subject, issued_by, last_used_at) and the pinned version.
 * `jti` is the public identifier (ulid minted at issue time).
 *
 * Deliberately NOT BelongsToOrganization: the embed auth middleware must look
 * rows up BEFORE any tenant context exists, so scoping is always explicit
 * (`where('organization_id', ...)`) on the studio listing endpoints.
 */
class EmbedToken extends Model
{
    /** Append-ish audit row: created_at exists, updated_at does not. */
    public const UPDATED_AT = null;

    protected $fillable = [
        'jti', 'organization_id', 'dashboard_id', 'dashboard_version_id',
        'subject', 'params_json', 'allow_json', 'ai_enabled', 'issued_by',
        'expires_at', 'revoked_at', 'last_used_at',
    ];

    protected function casts(): array
    {
        return [
            'params_json' => 'array',
            'allow_json' => 'array',
            'ai_enabled' => 'boolean',
            'expires_at' => 'datetime',
            'revoked_at' => 'datetime',
            'last_used_at' => 'datetime',
        ];
    }

    public function organization(): BelongsTo
    {
        return $this->belongsTo(Organization::class);
    }

    public function dashboard(): BelongsTo
    {
        return $this->belongsTo(Dashboard::class);
    }

    public function version(): BelongsTo
    {
        return $this->belongsTo(DashboardVersion::class, 'dashboard_version_id');
    }

    public function issuer(): BelongsTo
    {
        return $this->belongsTo(User::class, 'issued_by');
    }

    public function isActive(): bool
    {
        return $this->revoked_at === null && ! $this->expires_at->isPast();
    }

    public function toApiArray(): array
    {
        return [
            'jti' => $this->jti,
            'dashboard' => $this->dashboard === null ? null : [
                'ulid' => $this->dashboard->ulid,
                'name' => $this->dashboard->name,
            ],
            'version' => $this->version?->version, // null = follows published
            'subject' => $this->subject,
            'params' => $this->params_json ?? [],
            'allow' => $this->allow_json ?? [],
            'ai' => (bool) $this->ai_enabled,
            'expiresAt' => $this->expires_at?->toIso8601String(),
            'lastUsedAt' => $this->last_used_at?->toIso8601String(),
            'createdAt' => $this->created_at?->toIso8601String(),
        ];
    }
}
