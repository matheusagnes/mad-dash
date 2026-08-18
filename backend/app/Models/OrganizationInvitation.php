<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasUlid;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Support\Str;

/**
 * A pending invitation to join one organization with one role.
 *
 * TENANCY — the admin endpoints run inside `org`, so the
 * BelongsToOrganization global scope keeps the list and the revoke/resend
 * lookups inside the caller's organization. The PUBLIC accept endpoints run
 * with NO tenant context (the visitor may not even have an account yet), so
 * the scope is a no-op there and the token itself is the authorization: it is
 * 32 bytes of CSPRNG output, unguessable and single-use.
 *
 * Roles are deliberately limited to admin/editor/viewer — `owner` is created
 * by registration and transferred, never invited.
 */
class OrganizationInvitation extends Model
{
    use BelongsToOrganization;
    use HasUlid;

    /** Roles an invitation may grant (never `owner`). */
    public const ROLES = ['admin', 'editor', 'viewer'];

    /** How long a link stays usable. */
    public const TTL_DAYS = 7;

    protected $fillable = [
        'organization_id', 'email', 'role', 'token', 'invited_by', 'expires_at', 'accepted_at',
    ];

    /** The token is a bearer credential — never serialize it by accident. */
    protected $hidden = ['token'];

    protected function casts(): array
    {
        return [
            'expires_at' => 'datetime',
            'accepted_at' => 'datetime',
        ];
    }

    /** 64 hex chars (32 CSPRNG bytes). */
    public static function newToken(): string
    {
        return bin2hex(random_bytes(32));
    }

    public function inviter(): BelongsTo
    {
        return $this->belongsTo(User::class, 'invited_by');
    }

    /** Still pending: not accepted and not past its expiry. */
    public function scopePending(Builder $query): Builder
    {
        return $query->whereNull('accepted_at')->where('expires_at', '>', now());
    }

    public function isExpired(): bool
    {
        return $this->expires_at !== null && $this->expires_at->isPast();
    }

    public function isAccepted(): bool
    {
        return $this->accepted_at !== null;
    }

    /** Case-insensitive match against the address the invite was issued to. */
    public function matchesEmail(string $email): bool
    {
        return Str::lower(trim($email)) === Str::lower((string) $this->email);
    }

    public function toApiArray(): array
    {
        return [
            'ulid' => $this->ulid,
            'email' => $this->email,
            'role' => $this->role,
            'expiresAt' => $this->expires_at?->toIso8601String(),
            'acceptedAt' => $this->accepted_at?->toIso8601String(),
            'invitedBy' => $this->relationLoaded('inviter') ? $this->inviter?->name : null,
            'createdAt' => $this->created_at?->toIso8601String(),
        ];
    }
}
