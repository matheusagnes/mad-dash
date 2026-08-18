<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Support\Str;

/**
 * A public (anonymous) link to one dashboard. The `token` is the whole
 * credential — 64 random hex chars, minted once and never rotated in place:
 * revoking and re-creating yields a different token, which is what makes
 * "revoke" actually revoke.
 *
 * Deliberately NOT BelongsToOrganization: PublicLinkAuth must find the row
 * before a tenant context exists (it is the thing that establishes it), so
 * every studio-side query scopes by `organization_id`/`dashboard_id`
 * explicitly through the relations of an already-scoped Dashboard.
 */
class PublicLink extends Model
{
    protected $fillable = [
        'organization_id', 'dashboard_id', 'token', 'enabled', 'ai_enabled', 'created_by', 'revoked_at',
    ];

    /** The token never travels through toArray()/toJson() by accident. */
    protected $hidden = ['token'];

    protected $attributes = [
        'enabled' => true,
    ];

    protected function casts(): array
    {
        return [
            'enabled' => 'boolean',
            'ai_enabled' => 'boolean',
            'revoked_at' => 'datetime',
        ];
    }

    /** 64 hex chars from a CSPRNG — the same entropy budget as the embed secret. */
    public static function mintToken(): string
    {
        return bin2hex(random_bytes(32));
    }

    /** Enabled and never revoked — the only state the public channel serves. */
    public function scopeActive(Builder $query): Builder
    {
        return $query->where('enabled', true)->whereNull('revoked_at');
    }

    public function isActive(): bool
    {
        return $this->enabled && $this->revoked_at === null;
    }

    public function organization(): BelongsTo
    {
        return $this->belongsTo(Organization::class);
    }

    public function dashboard(): BelongsTo
    {
        return $this->belongsTo(Dashboard::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    /**
     * Studio payload. The token IS exposed here — the whole point of the
     * endpoint is to hand the editor the URL to copy — but only on the
     * authenticated, editor-gated studio channel.
     */
    public function toApiArray(): array
    {
        return [
            'token' => $this->token,
            'url' => self::urlFor($this->token),
            'enabled' => $this->enabled,
            // Off by default: sharing a dashboard publicly is not the same
            // decision as letting strangers spend the org's AI credits on it.
            'ai' => (bool) $this->ai_enabled,
            'createdAt' => $this->created_at?->toIso8601String(),
            'revokedAt' => $this->revoked_at?->toIso8601String(),
        ];
    }

    /**
     * Public page URL: the studio origin + `/p/{token}` (see docs/self-hosting.md).
     *
     * The origin comes from a SETTING, never from the request: this URL is
     * copied into chats and emails, and a Host header is attacker-controlled
     * input — deriving a shareable link from it is the classic host-header
     * poisoning bug. It also could not work here anyway, because the studio
     * origin and the API origin are not the same host in every deployment.
     *
     * The setting is `MD_STUDIO_URL`, falling back to `APP_URL` — the same
     * pair every other shareable link uses (invitations, subscription emails).
     * In development `./dev.sh` exports it as the Vite port it serves the SPA
     * on, because APP_URL's default (:8000) is not where the studio lives.
     */
    public static function urlFor(string $token): string
    {
        $base = trim((string) config('mad-dash.notifications.studio_url'));

        if ($base === '') {
            $base = (string) config('app.url');
        }

        return rtrim($base, '/').'/p/'.$token;
    }

    /** Normalizes a route segment before it reaches the unique index lookup. */
    public static function normalizeToken(mixed $token): string
    {
        $token = is_string($token) ? strtolower(trim($token)) : '';

        return Str::length($token) === 64 && preg_match('/^[0-9a-f]{64}$/', $token) === 1 ? $token : '';
    }
}
