<?php

namespace App\Models\Mcp;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Organization;
use App\Models\User;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\HasMany;

/**
 * One credential an external agent presents to the MCP Gateway.
 *
 * Mirrors EmbedToken's contract — the secret is returned EXACTLY ONCE, by
 * `issueFor()`, in the transient `plain_secret` property; only its sha256 is
 * persisted, and `toApiArray()` can therefore never leak it. What it adds over
 * EmbedToken is the per-token tool allowlist and the audit trail.
 *
 * A token is bound to ONE organization and runs as ONE user: every call is
 * both tenant-scoped and role-checked as that human, so a token can never do
 * something its owner could not.
 */
class McpAccessToken extends Model
{
    use BelongsToOrganization;

    protected $table = 'mcp_access_tokens';

    /**
     * Deliberately EXCLUDES token_hash / revoked_at / expires_at /
     * last_used_at: those are security-sensitive and are written only by the
     * methods below, never from mass-assigned request input — so a loosened
     * update handler can never rewrite the hash or un-revoke a token.
     */
    protected $fillable = ['name', 'allowed_tools'];

    protected $hidden = ['token_hash'];

    /** Transient — set only on the instance returned by issueFor(). Never stored. */
    public ?string $plainSecret = null;

    /** Human-visible marker so a leaked secret is greppable and identifiable. */
    public const PREFIX = 'mdmcp_';

    protected function casts(): array
    {
        return [
            'allowed_tools' => 'array',
            'last_used_at' => 'datetime',
            'revoked_at' => 'datetime',
            'expires_at' => 'datetime',
        ];
    }

    public function organization(): BelongsTo
    {
        return $this->belongsTo(Organization::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    public function logs(): HasMany
    {
        return $this->hasMany(McpAccessLog::class, 'token_id');
    }

    /**
     * Hash a plaintext secret the one canonical way. Storage and lookup both
     * go through here so they can never drift.
     *
     * Plain sha256 rather than bcrypt on purpose: the secret is 32 bytes of
     * CSPRNG output, not a human password, so there is no dictionary to
     * stretch against — and a lookup has to be an indexed equality match, not
     * a scan-and-verify over every row.
     */
    public static function hashSecret(string $plain): string
    {
        return hash('sha256', $plain);
    }

    /**
     * Mint a token. The plaintext is attached to the returned model for a
     * single reveal and never written anywhere.
     *
     * @param  list<string>|null  $allowedTools  null = the safe default set
     */
    public static function issueFor(
        int $organizationId,
        ?int $createdBy,
        string $name,
        ?array $allowedTools = null,
        ?int $ttlDays = null,
    ): self {
        $secret = self::PREFIX.bin2hex(random_bytes(32));

        // forceFill so the non-fillable security columns are set HERE and only
        // here, out of reach of mass assignment.
        $token = (new self)->forceFill([
            'organization_id' => $organizationId,
            'created_by' => $createdBy,
            'name' => $name,
            'token_hash' => self::hashSecret($secret),
            'token_prefix' => substr($secret, 0, 14),
            'allowed_tools' => $allowedTools === null ? null : array_values(array_unique($allowedTools)),
            'expires_at' => $ttlDays !== null ? now()->addDays($ttlDays) : null,
        ]);
        $token->save();

        $token->plainSecret = $secret;

        return $token;
    }

    /**
     * Resolve a presented secret to a LIVE token — the single point of token
     * validation. Runs without the organization scope on purpose: the token is
     * what establishes the tenant, so it cannot be looked up inside one.
     */
    public static function verify(string $plain): ?self
    {
        return self::query()
            ->withoutGlobalScopes()
            ->where('token_hash', self::hashSecret($plain))
            ->whereNull('revoked_at')
            ->where(fn ($q) => $q->whereNull('expires_at')->orWhere('expires_at', '>', now()))
            ->first();
    }

    public function isActive(): bool
    {
        return $this->revoked_at === null
            && ($this->expires_at === null || $this->expires_at->isFuture());
    }

    /**
     * Whether this token may call `$tool`. A null allowlist means the safe
     * default set — everything the catalog does not mark destructive.
     */
    public function allows(string $tool, array $defaultTools): bool
    {
        return in_array($tool, $this->allowed_tools ?? $defaultTools, true);
    }

    /** @return array<string, mixed> */
    public function toApiArray(): array
    {
        return [
            'id' => $this->id,
            'name' => $this->name,
            // The prefix, never the secret: enough to tell two tokens apart.
            'tokenPrefix' => $this->token_prefix,
            'allowedTools' => $this->allowed_tools,
            'lastUsedAt' => $this->last_used_at?->toIso8601String(),
            'expiresAt' => $this->expires_at?->toIso8601String(),
            'revokedAt' => $this->revoked_at?->toIso8601String(),
            'createdAt' => $this->created_at?->toIso8601String(),
            'createdBy' => $this->creator?->name,
        ];
    }
}
