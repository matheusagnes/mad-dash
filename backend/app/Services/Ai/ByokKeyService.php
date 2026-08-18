<?php

namespace App\Services\Ai;

use App\Models\User;
use App\Models\UserLlmKey;
use Illuminate\Support\Facades\Crypt;

/**
 * Stores and retrieves the user's own LLM api keys (BYOK). Ciphertext is
 * produced with the APP_KEY (Crypt) and only the last four characters ever
 * leave this class for display.
 *
 * Two invariants everything else depends on:
 *  - a row may exist with `encrypted_key` NULL (model chosen, key not pasted
 *    yet), so `has()` gates on the column and not on the row;
 *  - a decrypt failure — the usual cause is a rotated APP_KEY — is swallowed
 *    and reported as "no key", so the app degrades to the configure-your-key
 *    prompt instead of throwing on every request.
 */
class ByokKeyService
{
    /** Providers a user may configure. Mirrors `mad-dash.ai.providers`. */
    public const PROVIDERS = ['openrouter', 'minimax'];

    public static function supports(string $provider): bool
    {
        return in_array($provider, self::PROVIDERS, true);
    }

    /**
     * Upserts the (user, provider) row. Both arguments are independently
     * optional: passing only `$key` keeps the stored model, passing only
     * `$defaultModel` keeps the stored key. An empty-string model clears it.
     */
    public function set(User $user, string $provider, ?string $key = null, ?string $defaultModel = null): UserLlmKey
    {
        $attributes = [];

        if ($key !== null && $key !== '') {
            $attributes['encrypted_key'] = Crypt::encryptString($key);
            $attributes['key_suffix'] = substr($key, -4);
        }

        if ($defaultModel !== null) {
            $attributes['default_model'] = $defaultModel !== '' ? $defaultModel : null;
        }

        return UserLlmKey::query()->updateOrCreate(
            ['user_id' => $user->id, 'provider' => $provider],
            $attributes,
        );
    }

    /** The decrypted key, or null when absent/unreadable. */
    public function get(User $user, string $provider): ?string
    {
        $row = $this->row($user, $provider);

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
     * Is a KEY stored for this provider? A model-only row does not count —
     * this is the gate the chat route uses before prompting.
     */
    public function has(User $user, string $provider): bool
    {
        return UserLlmKey::query()
            ->where('user_id', $user->id)
            ->where('provider', $provider)
            ->whereNotNull('encrypted_key')
            ->exists();
    }

    public function defaultModel(User $user, string $provider): ?string
    {
        return $this->row($user, $provider)?->default_model;
    }

    public function forget(User $user, string $provider): void
    {
        UserLlmKey::query()
            ->where('user_id', $user->id)
            ->where('provider', $provider)
            ->delete();
    }

    /**
     * One masked entry per SUPPORTED provider, whether configured or not, so
     * the settings UI can render the full list from a single call.
     *
     * @return array<int, array{provider: string, hasKey: bool, keySuffix: string, defaultModel: ?string, updatedAt: ?string}>
     */
    public function summaries(User $user): array
    {
        $rows = UserLlmKey::query()
            ->where('user_id', $user->id)
            ->get()
            ->keyBy('provider');

        return array_map(
            fn (string $provider): array => $this->summarize($provider, $rows->get($provider)),
            self::PROVIDERS,
        );
    }

    /** @return array{provider: string, hasKey: bool, keySuffix: string, defaultModel: ?string, updatedAt: ?string} */
    public function summary(User $user, string $provider): array
    {
        return $this->summarize($provider, $this->row($user, $provider));
    }

    /** @return array{provider: string, hasKey: bool, keySuffix: string, defaultModel: ?string, updatedAt: ?string} */
    private function summarize(string $provider, ?UserLlmKey $row): array
    {
        return [
            'provider' => $provider,
            // The frontend distinguishes "configured" from "model-only" here.
            'hasKey' => $row?->encrypted_key !== null,
            'keySuffix' => (string) ($row?->key_suffix ?? ''),
            'defaultModel' => $row?->default_model,
            'updatedAt' => $row?->updated_at?->toIso8601String(),
        ];
    }

    private function row(User $user, string $provider): ?UserLlmKey
    {
        return UserLlmKey::query()
            ->where('user_id', $user->id)
            ->where('provider', $provider)
            ->first();
    }
}
