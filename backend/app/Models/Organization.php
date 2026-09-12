<?php

namespace App\Models;

use App\Models\Concerns\HasUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsToMany;
use Illuminate\Database\Eloquent\SoftDeletes;

class Organization extends Model
{
    use HasUlid;
    use SoftDeletes;

    /**
     * Languages a workspace can publish in — the same three the studio bundles
     * (frontend/src/app/i18n). Kept here rather than in config because it is a
     * contract with the shipped translations, not a deployment knob.
     */
    public const LOCALES = ['pt-BR', 'en', 'es'];

    protected $fillable = ['name', 'slug', 'plan_code', 'timezone', 'settings', 'trial_ends_at'];

    protected function casts(): array
    {
        return [
            'settings' => 'array',
            // Organization-wide caching default: {mode, ttl_s, schedule?}, or
            // null when the instance default applies. Never fillable — it is
            // written only through the cache policy endpoint.
            'cache_policy' => 'array',
            'trial_ends_at' => 'datetime',
        ];
    }

    public function users(): BelongsToMany
    {
        return $this->belongsToMany(User::class)
            // `provision_source` / `external_id` / `deactivated_at` are the
            // SSO provisioning columns: where a membership came from, the
            // directory's id for it, and when it was deprovisioned.
            ->withPivot(['role', 'invited_at', 'joined_at', 'provision_source', 'external_id', 'deactivated_at', 'operational_monitoring'])
            ->withTimestamps();
    }

    /** Members who still have access — the list every screen but SCIM wants. */
    public function activeUsers(): BelongsToMany
    {
        return $this->users()->wherePivotNull('deactivated_at');
    }

    /**
     * The language this workspace PUBLISHES in, or null when nobody chose one.
     *
     * A studio user reads the studio in whatever language they picked, but a
     * published artifact — a public link, an embedded iframe — has an author,
     * not a reader, and the author's workspace decides. Stored in `settings`
     * so it costs no column; an unknown value reads as null rather than being
     * handed to i18next.
     */
    public function locale(): ?string
    {
        $settings = is_array($this->settings) ? $this->settings : [];
        $locale = $settings['locale'] ?? null;

        return is_string($locale) && in_array($locale, self::LOCALES, true) ? $locale : null;
    }

    public function toSafeArray(): array
    {
        return [
            'ulid' => $this->ulid,
            'name' => $this->name,
            'slug' => $this->slug,
            'planCode' => $this->plan_code,
            // Workspace publishing language — see locale().
            'locale' => $this->locale(),
            // IANA identifier or null — date buckets are computed in this zone
            // (null = no conversion). See App\Support\Timezone.
            'timezone' => $this->timezone,
            'createdAt' => $this->created_at?->toIso8601String(),
        ];
    }
}
