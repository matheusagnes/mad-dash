<?php

namespace App\Services\Auth\Saml;

use App\Models\Organization;

/**
 * The service provider's own keypair — needed only when the IdP encrypts
 * assertions or insists on signed AuthnRequests.
 *
 * Self-signed on purpose: in SAML the certificate is not a trust anchor, it
 * is a container for a public key that the IdP pins by value when the admin
 * uploads our metadata. A CA in that chain would add cost and an expiry
 * nobody watches, and buy exactly nothing.
 *
 * The private key is generated on the server and never leaves it — the API
 * returns the certificate, and `SsoConnection` hides the key from every array
 * and JSON cast.
 */
class SpKeypair
{
    /** Ten years: rotating it means re-uploading metadata at every IdP, so it is a deliberate act, not a calendar event. */
    private const DAYS = 3650;

    /**
     * @return array{certificate: string, privateKey: string}
     *
     * @throws XmlSecurityException
     */
    public static function generate(Organization $organization): array
    {
        $host = (string) (parse_url((string) config('app.url'), PHP_URL_HOST) ?: 'mad-dash.local');

        $dn = [
            'commonName' => substr($host, 0, 64),
            'organizationName' => substr($organization->name !== '' ? $organization->name : 'mad-dash', 0, 64),
        ];

        $key = openssl_pkey_new([
            'private_key_bits' => 2048,
            'private_key_type' => OPENSSL_KEYTYPE_RSA,
            'digest_alg' => 'sha256',
        ]);

        if ($key === false) {
            throw new XmlSecurityException('could not generate a service-provider key');
        }

        $csr = openssl_csr_new($dn, $key, ['digest_alg' => 'sha256']);

        if ($csr === false) {
            throw new XmlSecurityException('could not build the certificate request');
        }

        $certificate = openssl_csr_sign($csr, null, $key, self::DAYS, ['digest_alg' => 'sha256']);

        if ($certificate === false) {
            throw new XmlSecurityException('could not sign the service-provider certificate');
        }

        $certificatePem = '';
        $privateKeyPem = '';

        openssl_x509_export($certificate, $certificatePem);
        openssl_pkey_export($key, $privateKeyPem);

        return ['certificate' => trim($certificatePem), 'privateKey' => trim($privateKeyPem)];
    }
}
