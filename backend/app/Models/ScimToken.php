<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * The bearer credential an identity provider presents to `/scim/v2/*`.
 *
 * Same contract as McpAccessToken — the secret exists in the clear exactly
 * once, in the transient `plainSecret` property returned by `issueFor()`, and
 * only its sha256 is persisted, so `toApiArray()` structurally cannot leak
 * it. Plain sha256 rather than bcrypt for the same reason: 32 bytes of CSPRNG
 * output has no dictionary to stretch against, and the lookup has to be one
 * indexed equality match on every SCIM request.
 *
 * ROTATION is minting a second token and revoking the first — never rewriting
 * a hash in place — so a directory can be moved onto the new credential
 * without a window where neither works.
 */
class ScimToken extends Model
{
    use BelongsToOrganization;

    protected $table = 'scim_tokens';

    /** Greppable marker so a leaked secret is identifiable on sight. */
    public const PREFIX = 'mdscim_';

    /** Only the label is editable; every security column is written by the methods below. */
    protected $fillable = ['name'];

    protected $hidden = ['token_hash'];

    /** Transient — set only on the instance returned by issueFor(). Never stored. */
    public ?string $plainSecret = null;

    protected function casts(): array
    {
        return [
            'last_used_at' => 'datetime',
            'revoked_at' => 'datetime',
            'expires_at' => 'datetime',
        ];
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    /** The one canonical hashing path — storage and lookup both go through it. */
    public static function hashSecret(string $plain): string
    {
        return hash('sha256', $plain);
    }

    public static function issueFor(
        int $organizationId,
        ?int $createdBy,
        string $name,
        ?int $ttlDays = null,
    ): self {
        $secret = self::PREFIX.bin2hex(random_bytes(32));

        $token = (new self)->forceFill([
            'organization_id' => $organizationId,
            'created_by' => $createdBy,
            'name' => $name,
            'token_hash' => self::hashSecret($secret),
            'token_prefix' => substr($secret, 0, 18),
            'expires_at' => $ttlDays !== null ? now()->addDays($ttlDays) : null,
        ]);
        $token->save();

        $token->plainSecret = $secret;

        return $token;
    }

    /**
     * Resolve a presented secret to a LIVE token. Runs outside the tenant
     * scope on purpose: the token is what establishes the tenant, so it
     * cannot be looked up inside one.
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

    public function revoke(): void
    {
        $this->forceFill(['revoked_at' => now()])->save();
    }

    /** @return array<string, mixed> */
    public function toApiArray(): array
    {
        return [
            'id' => $this->id,
            'name' => $this->name,
            'tokenPrefix' => $this->token_prefix,
            'lastUsedAt' => $this->last_used_at?->toIso8601String(),
            'expiresAt' => $this->expires_at?->toIso8601String(),
            'revokedAt' => $this->revoked_at?->toIso8601String(),
            'createdAt' => $this->created_at?->toIso8601String(),
            'createdBy' => $this->creator?->name,
        ];
    }
}
