<?php

namespace App\Services\Auth;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;
use Firebase\JWT\JWK;
use Firebase\JWT\JWT;
use Firebase\JWT\Key;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Str;
use Throwable;

/**
 * OIDC authorization-code flow, hand-rolled on firebase/php-jwt + the Http
 * facade.
 *
 * WHY NO PACKAGE — mad-dash ships one identity provider per install and needs
 * exactly one grant. Pulling a full OAuth client (or Socialite plus a
 * provider) to get ~150 lines of well-specified protocol would add a
 * dependency to every self-hosted upgrade for no behaviour we do not write
 * out here anyway. firebase/php-jwt was already a dependency (embed tokens).
 *
 * WHAT IS NOT TRUSTED
 *  - the `alg` header: only the configured allowlist (RS256) is accepted, so
 *    an `alg: none` or an HS256 token signed with the *public* key — the two
 *    classic JWT breaks — never reach the verifier;
 *  - `state`: minted here, stored server-side, and PULLED (single-use) on the
 *    callback. A replayed or attacker-supplied state has no cache entry;
 *  - `nonce`: bound to the state entry and compared against the id_token
 *    claim, which is what stops an id_token minted for another session from
 *    being injected;
 *  - `iss` / `aud` / `exp`: checked explicitly against the configured issuer
 *    and client id (an id_token issued for a *different* client of the same
 *    IdP is a valid signature and a rejected login);
 *  - `email`: must be present, and when the IdP also sends `email_verified`
 *    it must be true. An unverified address would let anyone who can register
 *    at the IdP claim an existing mad-dash account.
 *
 * Every failure surfaces as the SAME error code — the caller is a browser
 * being redirected, and telling it which check failed only helps an attacker.
 */
class OidcService
{
    private const CACHE_PREFIX = 'md-dash:oidc:';

    /** Configured when the three secrets are all present. */
    public function enabled(): bool
    {
        return $this->issuer() !== '' && $this->clientId() !== '' && $this->clientSecret() !== '';
    }

    public function label(): string
    {
        $label = trim((string) config('mad-dash.sso.button_label', 'SSO'));

        return $label === '' ? 'SSO' : $label;
    }

    /**
     * Mints `state` + `nonce`, parks them server-side for the length of the
     * handshake and returns the IdP authorization URL to redirect to.
     */
    public function authorizationUrl(): string
    {
        $state = bin2hex(random_bytes(16));
        $nonce = bin2hex(random_bytes(16));

        Cache::put(
            self::CACHE_PREFIX.'state:'.$state,
            $nonce,
            (int) config('mad-dash.sso.handshake_ttl', 600),
        );

        $endpoint = $this->endpoint('authorization_endpoint');

        return $endpoint.(str_contains($endpoint, '?') ? '&' : '?').http_build_query([
            'response_type' => 'code',
            'client_id' => $this->clientId(),
            'redirect_uri' => $this->redirectUri(),
            'scope' => (string) config('mad-dash.sso.scopes', 'openid email profile'),
            'state' => $state,
            'nonce' => $nonce,
        ]);
    }

    /**
     * Validates the callback and returns the verified id_token claims.
     *
     * @return array<string, mixed>
     */
    public function completeHandshake(?string $state, ?string $code): array
    {
        if (! is_string($state) || $state === '' || ! is_string($code) || $code === '') {
            throw $this->failed();
        }

        // PULL, not get: a state is good for exactly one callback.
        $nonce = Cache::pull(self::CACHE_PREFIX.'state:'.$state);

        if (! is_string($nonce) || $nonce === '') {
            throw $this->failed();
        }

        $idToken = $this->exchangeCode($code);

        return $this->verifyIdToken($idToken, $nonce);
    }

    /** The exact URL that must be registered at the IdP. */
    public function redirectUri(): string
    {
        return rtrim((string) config('app.url'), '/').'/api/v1/auth/oidc/callback';
    }

    /** Where the browser lands once a Sanctum token has been issued. */
    public function studioUrl(): string
    {
        return rtrim((string) config('mad-dash.notifications.studio_url', config('app.url')), '/');
    }

    // ---- claims ------------------------------------------------------------

    /**
     * @param  array<string, mixed>  $claims
     */
    public function emailFrom(array $claims): string
    {
        $email = is_string($claims['email'] ?? null) ? trim($claims['email']) : '';

        if ($email === '' || ! filter_var($email, FILTER_VALIDATE_EMAIL)) {
            throw $this->failed();
        }

        // Only meaningful when the IdP sends it; absent means "not asserted",
        // which the deployment implicitly vouches for by trusting this IdP.
        if (array_key_exists('email_verified', $claims) && $claims['email_verified'] !== true) {
            throw $this->failed();
        }

        return Str::lower($email);
    }

    /**
     * Display name, best effort — an IdP that sends neither `name` nor the
     * given/family pair still produces a usable account.
     *
     * @param  array<string, mixed>  $claims
     */
    public function nameFrom(array $claims, string $email): string
    {
        foreach (['name', 'preferred_username'] as $claim) {
            if (is_string($claims[$claim] ?? null) && trim($claims[$claim]) !== '') {
                return Str::limit(trim($claims[$claim]), 255, '');
            }
        }

        $parts = array_filter([
            is_string($claims['given_name'] ?? null) ? trim($claims['given_name']) : null,
            is_string($claims['family_name'] ?? null) ? trim($claims['family_name']) : null,
        ]);

        if ($parts !== []) {
            return Str::limit(implode(' ', $parts), 255, '');
        }

        return Str::limit(Str::before($email, '@'), 255, '');
    }

    /**
     * Maps the IdP `locale` claim onto a locale the studio ships. Anything
     * that is not Portuguese falls back to English, like registration does.
     *
     * @param  array<string, mixed>  $claims
     */
    public function localeFrom(array $claims): string
    {
        $locale = is_string($claims['locale'] ?? null) ? Str::lower(trim($claims['locale'])) : '';

        return str_starts_with($locale, 'pt') ? 'pt-BR' : 'en';
    }

    // ---- protocol ----------------------------------------------------------

    /** Exchanges the authorization code for the id_token (client_secret_post). */
    private function exchangeCode(string $code): string
    {
        try {
            $response = Http::asForm()
                ->timeout((int) config('mad-dash.sso.http_timeout', 10))
                ->acceptJson()
                ->post($this->endpoint('token_endpoint'), [
                    'grant_type' => 'authorization_code',
                    'code' => $code,
                    'redirect_uri' => $this->redirectUri(),
                    'client_id' => $this->clientId(),
                    'client_secret' => $this->clientSecret(),
                ]);
        } catch (Throwable) {
            throw $this->failed();
        }

        if (! $response->successful()) {
            throw $this->failed();
        }

        $idToken = $response->json('id_token');

        if (! is_string($idToken) || $idToken === '') {
            throw $this->failed();
        }

        return $idToken;
    }

    /**
     * @return array<string, mixed>
     */
    private function verifyIdToken(string $idToken, string $expectedNonce): array
    {
        $this->assertAllowedAlgorithm($idToken);

        // Clock skew between mad-dash and the IdP is normal; a minute of
        // leeway is the usual allowance and still far below any token TTL.
        JWT::$leeway = 60;

        try {
            // Verifies the signature against the IdP's published keys and
            // enforces exp/nbf/iat on its own.
            $claims = (array) JWT::decode($idToken, $this->signingKeys());
        } catch (Throwable) {
            throw $this->failed();
        }

        if (($claims['iss'] ?? null) !== $this->issuer()) {
            throw $this->failed();
        }

        $audiences = array_map(strval(...), (array) ($claims['aud'] ?? []));

        if (! in_array($this->clientId(), $audiences, true)) {
            throw $this->failed();
        }

        // Multiple audiences: the spec requires `azp` to name us.
        if (count($audiences) > 1 && ($claims['azp'] ?? null) !== $this->clientId()) {
            throw $this->failed();
        }

        $nonce = is_string($claims['nonce'] ?? null) ? $claims['nonce'] : '';

        if (! hash_equals($expectedNonce, $nonce)) {
            throw $this->failed();
        }

        return $claims;
    }

    /**
     * Header-only check, BEFORE any signature work: the allowlist decides
     * which algorithm the verifier is allowed to be talked into using.
     */
    private function assertAllowedAlgorithm(string $idToken): void
    {
        $segments = explode('.', $idToken);

        if (count($segments) !== 3) {
            throw $this->failed();
        }

        try {
            $header = json_decode(JWT::urlsafeB64Decode($segments[0]), true, 8, JSON_THROW_ON_ERROR);
        } catch (Throwable) {
            throw $this->failed();
        }

        $allowed = (array) config('mad-dash.sso.allowed_algorithms', ['RS256']);

        if (! is_array($header) || ! in_array($header['alg'] ?? null, $allowed, true)) {
            throw $this->failed();
        }
    }

    /**
     * The IdP's signing keys. Cached like discovery — a rotation is picked up
     * within the TTL without a redeploy.
     *
     * @return array<string, Key>
     */
    private function signingKeys(): array
    {
        $jwks = Cache::remember(
            self::CACHE_PREFIX.'jwks:'.md5($this->issuer()),
            (int) config('mad-dash.sso.discovery_ttl', 3600),
            fn (): array => $this->fetchJson($this->endpoint('jwks_uri')),
        );

        try {
            // The default alg is only used for keys that omit `alg`; it is the
            // allowlisted one, never something read off the token.
            return JWK::parseKeySet($jwks, $this->defaultAlgorithm());
        } catch (Throwable) {
            throw $this->failed();
        }
    }

    /**
     * The discovery document, cached for `discovery_ttl` (1h by default).
     *
     * @return array<string, mixed>
     */
    private function discovery(): array
    {
        return Cache::remember(
            self::CACHE_PREFIX.'discovery:'.md5($this->issuer()),
            (int) config('mad-dash.sso.discovery_ttl', 3600),
            fn (): array => $this->fetchJson($this->issuer().'/.well-known/openid-configuration'),
        );
    }

    private function endpoint(string $key): string
    {
        $endpoint = $this->discovery()[$key] ?? null;

        if (! is_string($endpoint)) {
            throw $this->failed();
        }

        // http:// would put the authorization code and the client secret on
        // the wire in clear text; a discovery document that advertises one
        // against an https issuer is misconfigured (or spoofed).
        if (! str_starts_with($endpoint, 'https://') && ! $this->allowsInsecureEndpoints($endpoint)) {
            throw $this->failed();
        }

        return $endpoint;
    }

    /** Plain http endpoints are tolerated only against a plain http issuer (local IdP in dev). */
    private function allowsInsecureEndpoints(string $endpoint): bool
    {
        return str_starts_with($endpoint, 'http://') && str_starts_with($this->issuer(), 'http://');
    }

    /**
     * @return array<string, mixed>
     */
    private function fetchJson(string $url): array
    {
        try {
            $response = Http::timeout((int) config('mad-dash.sso.http_timeout', 10))
                ->acceptJson()
                ->get($url);
        } catch (Throwable) {
            throw $this->failed();
        }

        $payload = $response->successful() ? $response->json() : null;

        if (! is_array($payload)) {
            throw $this->failed();
        }

        return $payload;
    }

    private function defaultAlgorithm(): string
    {
        $allowed = array_values((array) config('mad-dash.sso.allowed_algorithms', ['RS256']));

        return (string) ($allowed[0] ?? 'RS256');
    }

    private function issuer(): string
    {
        return rtrim(trim((string) config('mad-dash.sso.issuer')), '/');
    }

    private function clientId(): string
    {
        return trim((string) config('mad-dash.sso.client_id'));
    }

    private function clientSecret(): string
    {
        return trim((string) config('mad-dash.sso.client_secret'));
    }

    /** One opaque failure for every rejected handshake — see the class docblock. */
    private function failed(): ApiException
    {
        return new ApiException(
            ErrorCodes::SSO_FAILED,
            'Single sign-on could not be completed.',
            401,
        );
    }
}
