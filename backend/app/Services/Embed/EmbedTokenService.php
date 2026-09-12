<?php

namespace App\Services\Embed;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\EmbedToken;
use App\Models\User;
use App\Support\ErrorCodes;
use Firebase\JWT\JWT;
use Firebase\JWT\Key;
use Firebase\JWT\SignatureInvalidException;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Str;
use RuntimeException;
use Throwable;

/**
 * Issues and verifies the embed channel's HS256 JWTs.
 *
 * Isolation is bidirectional by construction: the `sub` claim is prefixed
 * `embed:<dashboard ulid>` and enforced on verify, so a studio PAT (not a
 * JWT at all) dies here, and this JWT dies on /api/v1 (Sanctum has no such
 * token). The secret is its own config (MD_EMBED_SECRET, never APP_KEY) with
 * a dual-key rotation window: tokens are signed with the current secret (a
 * `kid` header identifies which), and verification falls back to
 * MD_EMBED_PREVIOUS_SECRET while old tokens drain.
 *
 * Every issued token gets an `embed_tokens` ledger row keyed by `jti` —
 * revocation flips revoked_at and verification checks the row (result cached
 * 60s; revoke busts the cache so it applies immediately).
 *
 * Version pinning: `ver` carries the published dashboard_versions.id at issue
 * time (publishing later does NOT move existing embeds); issuing with
 * latest=true stores ver:null, meaning "follow the published pointer".
 * An unpublished dashboard cannot mint tokens (409).
 *
 * All verification failures collapse into one undifferentiated 401
 * embed.invalid_token — expired, forged, revoked and unknown look identical
 * from outside.
 */
class EmbedTokenService
{
    private const ISSUER = 'mad-dash';

    private const AUDIENCE = 'embed';

    private const SUB_PREFIX = 'embed:';

    private const CACHE_PREFIX = 'md:embed:jti:';

    private const CACHE_TTL = 60;

    /**
     * @param  array{ttl?: ?int, subject?: ?string, params?: array, allow?: array, latest?: bool, ai?: bool}  $options
     * @return array{token: string, jti: string, expiresIn: int, expiresAt: string}
     */
    public function issue(Dashboard $dashboard, User $issuer, array $options = []): array
    {
        app(PublishedEmbedAccess::class)->resolve($dashboard, $issuer);
        $secret = $this->secret();

        if ($dashboard->published_version_id === null) {
            throw new ApiException(
                ErrorCodes::DASHBOARD_NOT_PUBLISHED,
                'Publish the dashboard before issuing embed tokens.',
                409,
            );
        }

        $ttl = (int) ($options['ttl'] ?? 0);
        if ($ttl < 1) {
            $ttl = (int) config('mad-dash.embed.default_ttl', 600);
        }
        $ttl = min($ttl, (int) config('mad-dash.embed.max_ttl', 86400));

        $versionId = ($options['latest'] ?? false) ? null : (int) $dashboard->published_version_id;
        $jti = strtolower((string) Str::ulid());
        $issuedAt = now();
        $expiresAt = $issuedAt->copy()->addSeconds($ttl);
        $subject = isset($options['subject']) && is_string($options['subject']) ? $options['subject'] : null;
        $params = $this->scalarParams($options['params'] ?? []);
        $allow = $this->identifierList($options['allow'] ?? []);
        // The embedded assistant is opt-in per token and travels as a SIGNED
        // claim, so it cannot be turned on by editing a ledger row or by
        // anything the embedding page sends.
        $ai = ($options['ai'] ?? false) === true;

        $claims = [
            'iss' => self::ISSUER,
            'aud' => self::AUDIENCE,
            'sub' => self::SUB_PREFIX.$dashboard->ulid,
            'jti' => $jti,
            'org' => $dashboard->organization->ulid,
            'dash' => $dashboard->ulid,
            'ver' => $versionId,
            'params' => (object) $params,
            'allow' => $allow,
            'ai' => $ai,
            'eu' => $subject,
            'iat' => $issuedAt->getTimestamp(),
            'exp' => $expiresAt->getTimestamp(),
        ];

        $token = JWT::encode($claims, $secret, 'HS256', null, ['kid' => $this->kid($secret)]);

        EmbedToken::create([
            'jti' => $jti,
            'organization_id' => $dashboard->organization_id,
            'dashboard_id' => $dashboard->id,
            'dashboard_version_id' => $versionId,
            'subject' => $subject,
            'params_json' => $params,
            'allow_json' => $allow,
            'ai_enabled' => $ai,
            'issued_by' => $issuer->id,
            'expires_at' => $expiresAt,
        ]);

        return [
            'token' => $token,
            'jti' => $jti,
            'expiresIn' => $ttl,
            'expiresAt' => $expiresAt->toIso8601String(),
        ];
    }

    /**
     * Decode + validate the token and its ledger state. Returns the claims as
     * an array; any problem is the same undifferentiated 401.
     *
     * @return array<string, mixed>
     */
    public function verify(string $token): array
    {
        $decoded = $this->decode($token);
        $claims = json_decode(json_encode($decoded), true);

        if (! is_array($claims)
            || ($claims['iss'] ?? null) !== self::ISSUER
            || ($claims['aud'] ?? null) !== self::AUDIENCE
            || ! str_starts_with((string) ($claims['sub'] ?? ''), self::SUB_PREFIX)
            || ! is_string($claims['jti'] ?? null)) {
            throw $this->invalid();
        }

        $state = Cache::remember(
            self::CACHE_PREFIX.$claims['jti'],
            self::CACHE_TTL,
            fn (): string => $this->ledgerState($claims['jti']),
        );

        if ($state !== 'active') {
            throw $this->invalid();
        }

        return $claims;
    }

    /** @return bool whether a row was actually revoked */
    public function revoke(string $jti): bool
    {
        $changed = EmbedToken::query()
            ->where('jti', $jti)
            ->whereNull('revoked_at')
            ->update(['revoked_at' => now()]) > 0;

        Cache::forget(self::CACHE_PREFIX.$jti);

        return $changed;
    }

    public function revokeAllForDashboard(Dashboard $dashboard): int
    {
        $jtis = EmbedToken::query()
            ->where('dashboard_id', $dashboard->id)
            ->whereNull('revoked_at')
            ->pluck('jti');

        foreach ($jtis as $jti) {
            $this->revoke($jti);
        }

        return $jtis->count();
    }

    private function decode(string $token): object
    {
        $secret = $this->secret();

        try {
            return JWT::decode($token, new Key($secret, 'HS256'));
        } catch (SignatureInvalidException) {
            // Dual-key rotation window: retry with the previous secret only
            // on a signature mismatch (an expired/garbled token stays dead).
            $previous = (string) config('mad-dash.embed.previous_secret', '');
            if ($previous === '') {
                throw $this->invalid();
            }

            try {
                return JWT::decode($token, new Key($previous, 'HS256'));
            } catch (Throwable) {
                throw $this->invalid();
            }
        } catch (Throwable) {
            throw $this->invalid();
        }
    }

    private function ledgerState(string $jti): string
    {
        $row = EmbedToken::query()->where('jti', $jti)->first();

        if ($row === null) {
            return 'missing';
        }

        return $row->isActive() ? 'active' : 'inactive';
    }

    /** Fail loud on missing config — an empty HMAC secret must never sign. */
    private function secret(): string
    {
        $secret = (string) config('mad-dash.embed.secret', '');

        if ($secret === '') {
            throw new RuntimeException(
                'mad-dash.embed.secret (MD_EMBED_SECRET) is not configured — embed tokens are disabled.',
            );
        }

        return $secret;
    }

    /** Short key id header so rotated tokens are attributable to a secret. */
    private function kid(string $secret): string
    {
        return substr(sha1($secret), 0, 8);
    }

    /** @return array<string, string|int|float|bool> */
    private function scalarParams(mixed $params): array
    {
        if (! is_array($params)) {
            return [];
        }

        $out = [];
        foreach ($params as $key => $value) {
            if (is_string($key) && preg_match('/^[A-Za-z_][A-Za-z0-9_]*$/', $key) === 1 && is_scalar($value)) {
                $out[$key] = $value;
            }
        }

        return $out;
    }

    /** @return list<string> */
    private function identifierList(mixed $values): array
    {
        if (! is_array($values)) {
            return [];
        }

        return array_values(array_unique(array_filter(
            array_map(fn ($v) => is_string($v) ? $v : null, $values),
            fn (?string $v) => $v !== null && preg_match('/^[A-Za-z_][A-Za-z0-9_]*$/', $v) === 1,
        )));
    }

    private function invalid(): ApiException
    {
        return new ApiException(ErrorCodes::EMBED_INVALID_TOKEN, 'Invalid embed token.', 401);
    }
}
