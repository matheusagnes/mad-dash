<?php

namespace App\Services\DatabaseManager\Transport;

use Firebase\JWT\JWT;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;
use RuntimeException;
use Throwable;

/**
 * Google service-account credentials → a BigQuery OAuth2 access token.
 *
 * WHY THIS EXISTS INSTEAD OF `google/cloud-bigquery`
 * --------------------------------------------------
 * The whole authentication story for a service account is one signed JWT and
 * one form POST, which is what this class is. Pulling the official SDK would
 * add google/cloud-core + google/auth + google/gax + grpc/protobuf shims
 * (~30 packages, tens of MB in vendor/) to obtain the same bearer token and a
 * REST client mad-dash cannot use anyway — every outbound call in this product
 * goes through the `Http` facade so tests can fake the wire and the audit trail
 * stays in one place. So: no new dependency. firebase/php-jwt was ALREADY a
 * dependency (embed tokens, OIDC), and it is the only thing needed here.
 *
 * ── The flow (RFC 7523 "JWT bearer" grant) ────────────────────────────────
 *   1. Build claims {iss: client_email, scope, aud: token_uri, iat, exp}.
 *   2. Sign them RS256 with the service account's private key.
 *   3. POST grant_type=urn:ietf:params:oauth:grant-type:jwt-bearer&assertion=…
 *      to the token endpoint; the answer is {access_token, expires_in}.
 *
 * ── Caching ───────────────────────────────────────────────────────────────
 * Tokens live one hour and every widget render would otherwise pay a second
 * round trip, so the token is cached under a key derived from the client email
 * + scope (NEVER from the private key) for `expires_in` minus a safety margin.
 * {@see forget()} drops it, which is what the transport does on a 401 before
 * retrying exactly once — the standard "token revoked / key rotated mid-flight"
 * recovery.
 *
 * The private key itself never leaves this object: it is read from the
 * decrypted credentials json, used to sign, and never logged, cached or
 * returned.
 */
final class GoogleServiceAccount
{
    /** Read-only-capable scope; BigQuery's own IAM decides what it can see. */
    public const SCOPE = 'https://www.googleapis.com/auth/bigquery';

    private const DEFAULT_TOKEN_URI = 'https://oauth2.googleapis.com/token';

    /** Seconds shaved off `expires_in` so a cached token is never used at the edge. */
    private const EXPIRY_MARGIN = 60;

    /** @param array<string, mixed> $json the parsed service-account key file */
    private function __construct(private readonly array $json) {}

    /**
     * Parse and validate a service-account key file.
     *
     * Fails loudly with an ACTIONABLE message: a user pasting the wrong file
     * (an OAuth client secret, a truncated copy) is the single most common
     * setup mistake and "Invalid JSON" would not help them.
     */
    public static function fromJson(?string $raw): self
    {
        $raw = trim((string) $raw);
        if ($raw === '') {
            throw new RuntimeException(
                'BigQuery: no service-account credentials stored for this connection. '
                .'Paste or upload the JSON key of a service account.'
            );
        }

        $json = json_decode($raw, true);
        if (! is_array($json)) {
            throw new RuntimeException(
                'BigQuery: the stored credentials are not valid JSON. '
                .'Upload the service-account key file exactly as Google generated it.'
            );
        }

        if (($json['type'] ?? null) !== 'service_account') {
            throw new RuntimeException(
                'BigQuery: the credentials JSON is not a service-account key '
                .'(expected "type": "service_account"). An OAuth client secret will not work.'
            );
        }

        foreach (['client_email', 'private_key'] as $required) {
            if (! is_string($json[$required] ?? null) || trim($json[$required]) === '') {
                throw new RuntimeException("BigQuery: the credentials JSON is missing `{$required}`.");
            }
        }

        return new self($json);
    }

    /** Project the key belongs to — the default when the form leaves it blank. */
    public function projectId(): ?string
    {
        $project = $this->json['project_id'] ?? null;

        return is_string($project) && trim($project) !== '' ? trim($project) : null;
    }

    /** Identity of the caller; shown in "test connection" and in IAM grants. */
    public function clientEmail(): string
    {
        return (string) $this->json['client_email'];
    }

    /**
     * A valid bearer token, minted on demand and cached until shortly before
     * it expires.
     */
    public function accessToken(): string
    {
        $cached = Cache::get($this->cacheKey());
        if (is_string($cached) && $cached !== '') {
            return $cached;
        }

        [$token, $ttl] = $this->mint();
        Cache::put($this->cacheKey(), $token, max(1, $ttl));

        return $token;
    }

    /**
     * Drop the cached token. Called by the transport on a 401 so the next call
     * re-mints — that is how a rotated key or a revoked token recovers without
     * the user touching anything.
     */
    public function forget(): void
    {
        Cache::forget($this->cacheKey());
    }

    /**
     * @return array{0: string, 1: int} [access token, seconds it may be cached]
     */
    private function mint(): array
    {
        $tokenUri = is_string($this->json['token_uri'] ?? null) && $this->json['token_uri'] !== ''
            ? (string) $this->json['token_uri']
            : self::DEFAULT_TOKEN_URI;

        $now = time();

        try {
            $assertion = JWT::encode(
                [
                    'iss' => $this->clientEmail(),
                    'scope' => self::SCOPE,
                    'aud' => $tokenUri,
                    'iat' => $now,
                    // Google caps the assertion lifetime at one hour.
                    'exp' => $now + 3600,
                ],
                (string) $this->json['private_key'],
                'RS256',
                is_string($this->json['private_key_id'] ?? null) ? $this->json['private_key_id'] : null,
            );
        } catch (Throwable $e) {
            // Almost always a mangled `private_key` (newlines flattened when
            // the JSON was copied through a shell or a form).
            throw new RuntimeException(
                'BigQuery: could not sign the token request with the stored private key — '
                .'the key in the credentials JSON looks corrupt. ('.$e->getMessage().')',
                0,
                $e,
            );
        }

        try {
            $response = Http::asForm()
                ->connectTimeout(self::connectSeconds())
                ->timeout(self::connectSeconds() + 10)
                ->post($tokenUri, [
                    'grant_type' => 'urn:ietf:params:oauth:grant-type:jwt-bearer',
                    'assertion' => $assertion,
                ]);
        } catch (ConnectionException $e) {
            // Kept verbatim — QueryErrorTranslator classifies connect-phase
            // failures from the transport's own wording.
            throw new RuntimeException($e->getMessage(), 0, $e);
        }

        if ($response->failed()) {
            throw new RuntimeException('BigQuery: '.self::explainTokenFailure($response->status(), $response->json()));
        }

        $payload = $response->json();
        $token = is_array($payload) ? ($payload['access_token'] ?? null) : null;
        if (! is_string($token) || $token === '') {
            throw new RuntimeException('BigQuery: the token endpoint returned no access_token.');
        }

        $expiresIn = (int) (is_array($payload) ? ($payload['expires_in'] ?? 3600) : 3600);

        return [$token, max(1, $expiresIn - self::EXPIRY_MARGIN)];
    }

    /**
     * Google answers a bad assertion with `{"error": "...", "error_description": "..."}`.
     * The two cases users actually hit get a sentence that says what to fix.
     */
    private static function explainTokenFailure(int $status, mixed $body): string
    {
        $error = is_array($body) ? (string) ($body['error'] ?? '') : '';
        $description = is_array($body) ? (string) ($body['error_description'] ?? '') : '';

        if (str_contains($description, 'Invalid JWT Signature') || str_contains($description, 'Invalid JWT')) {
            return 'authentication failed — the service-account key was rejected by Google '
                .'(it may have been deleted or disabled in IAM). ['.$error.'] '.$description;
        }

        if ($status === 400 && str_contains($description, 'expired')) {
            return 'authentication failed — the signed assertion expired before Google saw it; '
                .'check the server clock. '.$description;
        }

        return 'authentication failed with HTTP '.$status.' ['.$error.'] '.$description;
    }

    private function cacheKey(): string
    {
        // The key material is NEVER part of the cache key — only the identity
        // it authenticates and the scope it was minted for.
        return 'mad-dash:bigquery:token:'.hash('sha256', $this->clientEmail().'|'.self::SCOPE);
    }

    private static function connectSeconds(): int
    {
        return max(1, (int) ceil(((int) config('mad-dash.timeouts.connect_ms', 5000)) / 1000));
    }
}
