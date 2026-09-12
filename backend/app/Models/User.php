<?php

namespace App\Models;

use App\Models\Concerns\HasUlid;
use Database\Factories\UserFactory;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Relations\BelongsToMany;
use Illuminate\Foundation\Auth\User as Authenticatable;
use Illuminate\Notifications\Notifiable;
use Laravel\Ai\Concerns\HasConversations;
use Laravel\Sanctum\HasApiTokens;

class User extends Authenticatable
{
    use HasApiTokens;

    /** Studio AI assistant chat threads (laravel/ai `agent_conversations`). */
    use HasConversations;

    /** @use HasFactory<UserFactory> */
    use HasFactory;

    use HasUlid;
    use Notifiable;

    public const ROLES = ['owner', 'admin', 'editor', 'viewer'];

    protected $fillable = ['name', 'email', 'password', 'locale', 'current_organization_id'];

    protected $hidden = ['password', 'remember_token'];

    protected function casts(): array
    {
        return [
            'email_verified_at' => 'datetime',
            'demo_expires_at' => 'datetime',
            'password' => 'hashed',
            // Set when the last live membership is deprovisioned. It is the
            // global "this person no longer works here" flag: login (password
            // and SSO alike) refuses an account that carries it.
            'deactivated_at' => 'datetime',
        ];
    }

    public function organizations(): BelongsToMany
    {
        return $this->belongsToMany(Organization::class)
            ->withPivot(['role', 'invited_at', 'joined_at', 'provision_source', 'external_id', 'deactivated_at'])
            ->withTimestamps();
    }

    /**
     * The role this user holds in an organization, or null.
     *
     * A DEPROVISIONED membership answers null, exactly like no membership at
     * all. Everything downstream — the `org` middleware, `org.role`, the MCP
     * gateway, every policy — asks this one question, so revoking access is a
     * single timestamp rather than a checklist of call sites to remember.
     */
    public function roleIn(Organization $organization): ?string
    {
        if ($this->deactivated_at !== null) {
            return null;
        }

        return $this->organizations()
            ->where('organizations.id', $organization->id)
            ->wherePivotNull('deactivated_at')
            ->first()
            ?->pivot
            ?->role;
    }

    /** Whether the account may authenticate at all (password or SSO). */
    public function isActive(): bool
    {
        return $this->deactivated_at === null;
    }

    public function toSafeArray(): array
    {
        return [
            'ulid' => $this->ulid,
            'name' => $this->name,
            'email' => $this->email,
            'locale' => $this->locale,
        ];
    }
}
