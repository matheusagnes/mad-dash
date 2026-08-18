<?php

namespace App\Services\Ai;

use App\Models\Organization;
use App\Models\OrganizationLlmKey;
use App\Models\User;
use Illuminate\Support\Facades\Crypt;

/**
 * The organization-funded twin of {@see ByokKeyService}.
 *
 * ByokKeyService answers "what does the person typing pay with?". This one
 * answers "what does the organization pay with?" — the key behind the embedded
 * assistant (whose caller is the host's customer and has no key of their own)
 * and behind the scheduled insight digest (which has no interactive user at
 * all).
 *
 * The two never fall back to each other. A studio chat with no personal key
 * must not silently start spending the organization's credits, and an embedded
 * assistant must not spend the credits of whichever admin happened to mint the
 * token. With no organization key configured, the embedded assistant reports
 * itself unavailable and the digest ships its deterministic half — both are
 * honest degradations, and neither moves someone else's money.
 *
 * Storage rules are identical to the BYOK service: ciphertext under the
 * APP_KEY, only the last four characters ever leave this class, and a decrypt
 * failure (the usual cause is a rotated APP_KEY) reads as "no key".
 */
class OrgLlmKeyService
{
    /** Providers an organization may configure. Mirrors ByokKeyService. */
    public const PROVIDERS = ByokKeyService::PROVIDERS;

    public static function supports(string $provider): bool
    {
        return in_array($provider, self::PROVIDERS, true);
    }

    /**
     * Upserts the (organization, provider) row. Both value arguments are
     * independently optional, exactly as in the BYOK service: passing only
     * `$key` keeps the stored model, passing only `$defaultModel` keeps the
     * stored key, and an empty-string model clears it.
     */
    public function set(
        Organization $organization,
        string $provider,
        ?string $key = null,
        ?string $defaultModel = null,
        ?User $editor = null,
    ): OrganizationLlmKey {
        $attributes = [];

        if ($key !== null && $key !== '') {
            $attributes['encrypted_key'] = Crypt::encryptString($key);
            $attributes['key_suffix'] = substr($key, -4);
        }

        if ($defaultModel !== null) {
            $attributes['default_model'] = $defaultModel !== '' ? $defaultModel : null;
        }

        if ($editor !== null) {
            $attributes['updated_by'] = $editor->id;
        }

        return OrganizationLlmKey::query()->updateOrCreate(
            ['organization_id' => $organization->id, 'provider' => $provider],
            $attributes,
        );
    }

    /**
     * The decrypted key, or null when absent/unreadable. Takes an organization
     * ID rather than a model because both callers (a queue job, an embed
     * request) hold the id long before they hold the row.
     */
    public function get(int $organizationId, string $provider): ?string
    {
        $row = $this->row($organizationId, $provider);

        if ($row === null || $row->encrypted_key === null) {
            return null;
        }

        try {
            return Crypt::decryptString($row->encrypted_key);
        } catch (\Throwable) {
            // APP_KEY rotated without re-encrypting — treat as absent.
            return null;
        }
    }

    /**
     * The provider the organization actually funds: the first configured one,
     * in the declared order. Null when the organization has no key at all.
     */
    public function resolveProvider(int $organizationId): ?string
    {
        foreach (self::PROVIDERS as $provider) {
            if ($this->has($organizationId, $provider)) {
                return $provider;
            }
        }

        return null;
    }

    /** Is a KEY stored? A model-only row does not count. */
    public function has(int $organizationId, string $provider): bool
    {
        return OrganizationLlmKey::query()
            ->where('organization_id', $organizationId)
            ->where('provider', $provider)
            ->whereNotNull('encrypted_key')
            ->exists();
    }

    /** The organization's chosen model for a provider, or the install default. */
    public function model(int $organizationId, string $provider): string
    {
        $stored = $this->row($organizationId, $provider)?->default_model;

        $model = is_string($stored) && trim($stored) !== ''
            ? trim($stored)
            : (string) config('mad-dash.ai.default_model');

        // MiniMax direct speaks its own model ids, so an OpenRouter slug
        // inherited from the install default is replaced by the curated list.
        if ($provider === 'minimax' && ($model === '' || str_contains($model, '/'))) {
            $curated = (array) config('mad-dash.ai.minimax_models', []);
            $model = (string) ($curated[0]['id'] ?? 'MiniMax-M2');
        }

        return $model;
    }

    public function forget(Organization $organization, string $provider): void
    {
        OrganizationLlmKey::query()
            ->where('organization_id', $organization->id)
            ->where('provider', $provider)
            ->delete();
    }

    /**
     * One masked entry per supported provider, configured or not, so the
     * settings UI renders the whole list from a single call.
     *
     * @return array<int, array{provider: string, hasKey: bool, keySuffix: string, defaultModel: ?string, updatedAt: ?string}>
     */
    public function summaries(Organization $organization): array
    {
        $rows = OrganizationLlmKey::query()
            ->where('organization_id', $organization->id)
            ->get()
            ->keyBy('provider');

        return array_map(
            fn (string $provider): array => $this->summarize($provider, $rows->get($provider)),
            self::PROVIDERS,
        );
    }

    /** @return array{provider: string, hasKey: bool, keySuffix: string, defaultModel: ?string, updatedAt: ?string} */
    private function summarize(string $provider, ?OrganizationLlmKey $row): array
    {
        return [
            'provider' => $provider,
            'hasKey' => $row?->encrypted_key !== null,
            'keySuffix' => (string) ($row?->key_suffix ?? ''),
            'defaultModel' => $row?->default_model,
            'updatedAt' => $row?->updated_at?->toIso8601String(),
        ];
    }

    private function row(int $organizationId, string $provider): ?OrganizationLlmKey
    {
        return OrganizationLlmKey::query()
            ->where('organization_id', $organizationId)
            ->where('provider', $provider)
            ->first();
    }
}
