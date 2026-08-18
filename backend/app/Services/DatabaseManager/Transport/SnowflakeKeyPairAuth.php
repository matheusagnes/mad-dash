<?php

namespace App\Services\DatabaseManager\Transport;

use Firebase\JWT\JWT;
use Illuminate\Support\Facades\Cache;
use OpenSSLAsymmetricKey;
use RuntimeException;
use Throwable;

/**
 * Snowflake key-pair authentication: an RSA private key => a bearer JWT.
 *
 * WHY KEY PAIR AND NOT A PASSWORD
 * -------------------------------
 * Snowflake's SQL API accepts either an OAuth token or a key-pair JWT. A
 * password is NOT an option (basic auth was never supported by /api/v2), and
 * OAuth needs an integration plus a browser round trip that a headless server
 * cannot do. Key pair is the one mechanism a self-hoster can set up in two
 * statements — `ALTER USER … SET RSA_PUBLIC_KEY='…'` — and it is also the one
 * Snowflake pushes now that password auth is being retired for programmatic
 * access.
 *
 * ── The token ─────────────────────────────────────────────────────────────
 * The JWT is signed RS256 with the private key and carries:
 *
 *   iss  {ACCOUNT}.{USER}.SHA256:{base64(sha256(DER public key))}
 *   sub  {ACCOUNT}.{USER}
 *   iat  now      exp  now + lifetime (Snowflake caps it at one hour)
 *
 * The `iss` fingerprint is what proves the token was signed by the key
 * Snowflake has on file for that user — it is computed HERE from the private
 * key, so a mismatch between the stored key and `RSA_PUBLIC_KEY` shows up as
 * "JWT token is invalid" rather than as a silent wrong-key situation.
 *
 * The request then carries:
 *   Authorization: Bearer {jwt}
 *   X-Snowflake-Authorization-Token-Type: KEYPAIR_JWT
 *
 * ── Caching ───────────────────────────────────────────────────────────────
 * Signing is an RSA operation per request otherwise, so the token is cached
 * under a key derived from account + user + fingerprint (NEVER from the key
 * material) and re-minted shortly before it expires. {@see forget()} drops it,
 * which is what the transport does on a 401 before retrying exactly once.
 *
 * ── The passphrase ────────────────────────────────────────────────────────
 * Encrypted PKCS#8 keys are supported: the passphrase rides the data source's
 * `password` field (Laravel `encrypted` cast, like every other secret) and is
 * only ever handed to openssl. An unencrypted key simply leaves it blank.
 */
final class SnowflakeKeyPairAuth
{
    /** Token lifetime. Snowflake refuses anything over one hour. */
    private const LIFETIME = 3540;

    /** Seconds shaved off the lifetime so a cached token is never used at the edge. */
    private const EXPIRY_MARGIN = 60;

    private ?OpenSSLAsymmetricKey $key = null;

    private ?string $fingerprint = null;

    public function __construct(
        private readonly string $account,
        private readonly string $user,
        private readonly ?string $privateKeyPem,
        private readonly ?string $passphrase = null,
    ) {}

    /** A valid bearer JWT, minted on demand and cached until shortly before expiry. */
    public function token(): string
    {
        $cached = Cache::get($this->cacheKey());
        if (is_string($cached) && $cached !== '') {
            return $cached;
        }

        $token = $this->mint();
        Cache::put($this->cacheKey(), $token, self::LIFETIME - self::EXPIRY_MARGIN);

        return $token;
    }

    /**
     * Drop the cached token. Called by the transport on a 401 so the next call
     * re-mints — the recovery path for a key rotated mid-flight or a token
     * that outlived a server-side clock skew.
     */
    public function forget(): void
    {
        Cache::forget($this->cacheKey());
    }

    /** `SHA256:…` public-key fingerprint — also shown by "test connection". */
    public function publicKeyFingerprint(): string
    {
        if ($this->fingerprint !== null) {
            return $this->fingerprint;
        }

        $details = openssl_pkey_get_details($this->privateKey());
        $publicPem = is_array($details) ? (string) ($details['key'] ?? '') : '';

        if ($publicPem === '') {
            throw new RuntimeException('Snowflake: could not derive the public key from the stored private key.');
        }

        // The fingerprint is over the DER SubjectPublicKeyInfo, which is what
        // the PEM body base64-encodes.
        $der = base64_decode((string) preg_replace('/-----[^-]+-----|\s+/', '', $publicPem), true);
        if ($der === false) {
            throw new RuntimeException('Snowflake: could not decode the derived public key.');
        }

        return $this->fingerprint = 'SHA256:'.base64_encode(hash('sha256', $der, true));
    }

    /** `{ACCOUNT}.{USER}` — the JWT subject and the identity Snowflake logs. */
    public function qualifiedUser(): string
    {
        $user = SnowflakeIdentifier::stored($this->user, 'user');

        return SnowflakeEndpoint::jwtAccount($this->account).'.'.$user;
    }

    private function mint(): string
    {
        $now = time();
        $subject = $this->qualifiedUser();

        try {
            return JWT::encode(
                [
                    'iss' => $subject.'.'.$this->publicKeyFingerprint(),
                    'sub' => $subject,
                    'iat' => $now,
                    'exp' => $now + self::LIFETIME,
                ],
                $this->privateKey(),
                'RS256',
            );
        } catch (Throwable $e) {
            throw new RuntimeException(
                'Snowflake: could not sign the authentication token with the stored private key. ('
                .$e->getMessage().')',
                0,
                $e,
            );
        }
    }

    /**
     * Load the private key, with an ACTIONABLE message for the two mistakes
     * users actually make: pasting the PUBLIC key, and forgetting the
     * passphrase of an encrypted key.
     */
    private function privateKey(): OpenSSLAsymmetricKey
    {
        if ($this->key !== null) {
            return $this->key;
        }

        $pem = trim((string) $this->privateKeyPem);
        if ($pem === '') {
            throw new RuntimeException(
                'Snowflake: no private key stored for this connection. '
                .'Paste or upload the RSA private key registered on the Snowflake user.'
            );
        }

        if (str_contains($pem, 'BEGIN PUBLIC KEY')) {
            throw new RuntimeException(
                'Snowflake: that is the PUBLIC key. Store the PRIVATE key here — '
                .'the public half belongs in `ALTER USER … SET RSA_PUBLIC_KEY`.'
            );
        }

        $encrypted = str_contains($pem, 'BEGIN ENCRYPTED PRIVATE KEY');
        $passphrase = (string) $this->passphrase;

        if ($encrypted && $passphrase === '') {
            throw new RuntimeException(
                'Snowflake: the private key is encrypted but no passphrase is stored for this connection.'
            );
        }

        $key = openssl_pkey_get_private($pem, $passphrase !== '' ? $passphrase : null);

        if ($key === false) {
            throw new RuntimeException(
                'Snowflake: the stored private key could not be read'
                .($encrypted ? ' — the passphrase may be wrong.' : ' — it does not look like a PEM RSA key.')
            );
        }

        return $this->key = $key;
    }

    private function cacheKey(): string
    {
        // The key material is NEVER part of the cache key — only the identity
        // it authenticates and the fingerprint of the key that signed it, so a
        // rotated key naturally lands on a different entry.
        return 'mad-dash:snowflake:jwt:'.hash(
            'sha256',
            $this->qualifiedUser().'|'.$this->publicKeyFingerprint(),
        );
    }
}
