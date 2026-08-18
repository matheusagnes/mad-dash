<?php

namespace Tests\Support;

/**
 * A throwaway RSA keypair for the warehouse authentication tests.
 *
 * Both cloud connectors sign a JWT with an RSA private key — Google's
 * service-account assertion and Snowflake's key-pair token — so the tests need
 * a REAL key: a fake string would only prove that signing fails. 2048 bits is
 * the smallest size both providers accept and takes ~100 ms to generate, so
 * the pair is generated once per process and reused.
 */
final class TestRsaKey
{
    /** @var array{private: string, public: string}|null */
    private static ?array $pair = null;

    /** @return array{private: string, public: string} PEM private + public key */
    public static function pair(): array
    {
        if (self::$pair !== null) {
            return self::$pair;
        }

        $key = openssl_pkey_new([
            'private_key_bits' => 2048,
            'private_key_type' => OPENSSL_KEYTYPE_RSA,
        ]);

        openssl_pkey_export($key, $private);
        $details = openssl_pkey_get_details($key);

        return self::$pair = [
            'private' => (string) $private,
            'public' => (string) ($details['key'] ?? ''),
        ];
    }

    public static function privateKey(): string
    {
        return self::pair()['private'];
    }

    /** The `SHA256:…` fingerprint Snowflake expects in the JWT issuer claim. */
    public static function fingerprint(): string
    {
        $der = base64_decode((string) preg_replace('/-----[^-]+-----|\s+/', '', self::pair()['public']), true);

        return 'SHA256:'.base64_encode(hash('sha256', (string) $der, true));
    }

    /** A service-account key file shaped exactly like the one Google generates. */
    public static function serviceAccountJson(array $overrides = []): string
    {
        return (string) json_encode($overrides + [
            'type' => 'service_account',
            'project_id' => 'acme-analytics',
            'private_key_id' => 'aa11bb22cc33',
            'private_key' => self::privateKey(),
            'client_email' => 'mad-dash@acme-analytics.iam.gserviceaccount.com',
            'client_id' => '123456789012345678901',
            'auth_uri' => 'https://accounts.google.com/o/oauth2/auth',
            'token_uri' => 'https://oauth2.googleapis.com/token',
        ]);
    }
}
