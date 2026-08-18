<?php

namespace App\Services\Ai;

use App\Exceptions\ApiException;
use App\Services\Observability\LogRedactor;
use App\Support\ErrorCodes;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;

/**
 * Lists the models a provider offers for the user's BYOK key.
 *
 * This is a SERVER-SIDE proxy on purpose: the settings UI needs the catalog to
 * populate its model combo, and the raw key must never reach the browser to
 * get it. The frontend hardcodes no model — every option comes from here.
 *
 * OpenRouter is queried live (GET /models) and cached for an hour keyed by
 * sha1(key): providers filter their catalog per account/tier, so a cache
 * shared across users would leak one account's model list into another's.
 * MiniMax publishes no dependable /models endpoint, so its list is the curated
 * one in `mad-dash.ai.minimax_models` and costs no HTTP call at all.
 */
class ProviderModelCatalog
{
    private const CACHE_TTL = 3600;

    private const TIMEOUT = 10;

    /**
     * @return array<int, array{id: string, label: string, context?: int}>
     *
     * @throws ApiException `ai.catalog_unavailable` when the provider fails
     */
    public function list(string $provider, string $key): array
    {
        if ($provider === 'minimax') {
            return $this->curated('minimax_models');
        }

        return Cache::remember(
            'llm-models:'.$provider.':'.sha1($key),
            self::CACHE_TTL,
            fn (): array => $this->fromOpenRouter($key),
        );
    }

    /** @return array<int, array{id: string, label: string, context?: int}> */
    private function curated(string $configKey): array
    {
        $models = (array) config('mad-dash.ai.'.$configKey, []);

        return array_values(array_filter(array_map(
            fn (array $model): array => array_filter([
                'id' => (string) ($model['id'] ?? ''),
                'label' => (string) ($model['label'] ?? $model['id'] ?? ''),
                'context' => isset($model['context']) ? (int) $model['context'] : null,
            ], fn (mixed $value): bool => $value !== null),
            $models,
        ), fn (array $model): bool => $model['id'] !== ''));
    }

    /** @return array<int, array{id: string, label: string, context?: int}> */
    private function fromOpenRouter(string $key): array
    {
        $base = rtrim((string) (config('ai.providers.openrouter.url') ?: 'https://openrouter.ai/api/v1'), '/');

        try {
            $response = Http::timeout(self::TIMEOUT)
                ->withToken($key)
                // OpenRouter attributes traffic (and free-tier routing) to the
                // calling app through these two headers.
                ->withHeaders([
                    'HTTP-Referer' => (string) config('app.url'),
                    'X-Title' => 'mad-dash',
                ])
                ->get($base.'/models');
        } catch (\Throwable $e) {
            // `reason` reaches the client, and any member managing their own
            // LLM key can reach this endpoint. Guzzle appends the URI it
            // called — which is `ai.providers.openrouter.url`, an operator
            // setting that may well be an internal proxy with a token in its
            // query string. Scrubbed the same way the readiness payload is:
            // the class and the failure survive, the URL's query does not.
            throw $this->unavailable('openrouter', LogRedactor::text($e::class.': '.$e->getMessage()));
        }

        if (! $response->successful()) {
            throw $this->unavailable('openrouter', 'HTTP '.$response->status());
        }

        $models = [];

        foreach ((array) ($response->json('data') ?? []) as $model) {
            if (! is_array($model)) {
                continue;
            }

            $id = (string) ($model['id'] ?? '');

            if ($id === '') {
                continue;
            }

            $context = $model['context_length'] ?? $model['top_provider']['context_length'] ?? null;

            $models[] = array_filter([
                'id' => $id,
                // OpenRouter ships a human label in `name`; fall back to the id.
                'label' => (string) ($model['name'] ?? $id),
                'context' => $context !== null ? (int) $context : null,
            ], fn (mixed $value): bool => $value !== null);
        }

        return $models;
    }

    private function unavailable(string $provider, string $reason): ApiException
    {
        return new ApiException(
            ErrorCodes::AI_CATALOG_UNAVAILABLE,
            'Could not list models for provider '.$provider.'.',
            502,
            ['provider' => $provider, 'reason' => $reason],
        );
    }
}
