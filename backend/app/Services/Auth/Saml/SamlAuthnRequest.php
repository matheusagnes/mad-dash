<?php

namespace App\Services\Auth\Saml;

use App\Models\SsoConnection;
use Illuminate\Support\Str;

/**
 * The SP-initiated `<AuthnRequest>`, on either binding.
 *
 * REDIRECT carries the request DEFLATE-compressed and base64'd in the query
 * string; POST carries it base64'd in a self-submitting form. Both are the
 * plain bindings from the spec, and neither involves XML-DSig — the redirect
 * signature is a detached RSA signature over the *query string*, which is
 * why signing it here is legitimate rather than hand-rolled crypto.
 *
 * The request ID is what the response's `InResponseTo` has to match. It is
 * minted here, parked server-side by SamlService and PULLED on the callback,
 * exactly like the OIDC `state` — one request, one usable response.
 */
class SamlAuthnRequest
{
    /** Ordered exactly as the spec requires for the signed query string. */
    private const SIGNED_ORDER = ['SAMLRequest', 'RelayState', 'SigAlg'];

    public const SIG_ALG_SHA256 = 'http://www.w3.org/2001/04/xmldsig-more#rsa-sha256';

    public function __construct(
        public readonly string $id,
        public readonly string $xml,
    ) {}

    public static function build(SsoConnection $connection): self
    {
        // NCName: an XML ID may not start with a digit, hence the underscore.
        $id = '_'.bin2hex(random_bytes(16));
        $issueInstant = gmdate('Y-m-d\TH:i:s\Z');

        $destination = htmlspecialchars((string) $connection->idp_sso_url, ENT_XML1 | ENT_QUOTES, 'UTF-8');
        $acs = htmlspecialchars($connection->acsUrl(), ENT_XML1 | ENT_QUOTES, 'UTF-8');
        $issuer = htmlspecialchars($connection->entityId(), ENT_XML1 | ENT_QUOTES, 'UTF-8');
        $nameIdFormat = htmlspecialchars((string) $connection->nameid_format, ENT_XML1 | ENT_QUOTES, 'UTF-8');

        $binding = SamlMetadata::POST_BINDING;

        $xml = <<<XML
<samlp:AuthnRequest xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="{$id}" Version="2.0" IssueInstant="{$issueInstant}" Destination="{$destination}" ProtocolBinding="{$binding}" AssertionConsumerServiceURL="{$acs}"><saml:Issuer>{$issuer}</saml:Issuer><samlp:NameIDPolicy Format="{$nameIdFormat}" AllowCreate="true"/></samlp:AuthnRequest>
XML;

        return new self($id, $xml);
    }

    /**
     * HTTP-Redirect: DEFLATE (raw, no zlib header) → base64 → urlencode.
     *
     * @param  string|null  $privateKeyPem  when present, the query string is signed
     */
    public function redirectUrl(SsoConnection $connection, string $relayState, ?string $privateKeyPem): string
    {
        $deflated = gzdeflate($this->xml, 9);

        if ($deflated === false) {
            throw new XmlSecurityException('AuthnRequest could not be compressed');
        }

        $parameters = [
            'SAMLRequest' => base64_encode($deflated),
            'RelayState' => $relayState,
        ];

        if ($privateKeyPem !== null && $privateKeyPem !== '') {
            $parameters['SigAlg'] = self::SIG_ALG_SHA256;
            $parameters['Signature'] = self::signQuery($parameters, $privateKeyPem);
        }

        $endpoint = (string) $connection->idp_sso_url;

        return $endpoint.(str_contains($endpoint, '?') ? '&' : '?').http_build_query($parameters);
    }

    /**
     * HTTP-POST: a minimal auto-submitting form. It is the one HTML this API
     * ever renders, and it contains no user-controlled text — only the two
     * base64 fields and the IdP endpoint we configured ourselves.
     */
    public function postForm(SsoConnection $connection, string $relayState): string
    {
        $action = htmlspecialchars((string) $connection->idp_sso_url, ENT_QUOTES, 'UTF-8');
        $request = htmlspecialchars(base64_encode($this->xml), ENT_QUOTES, 'UTF-8');
        $state = htmlspecialchars($relayState, ENT_QUOTES, 'UTF-8');

        return <<<HTML
<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Redirecting…</title></head>
<body onload="document.forms[0].submit()">
<form method="post" action="{$action}">
<input type="hidden" name="SAMLRequest" value="{$request}">
<input type="hidden" name="RelayState" value="{$state}">
<noscript><button type="submit">Continue</button></noscript>
</form>
</body></html>

HTML;
    }

    /**
     * Signs the redirect query string in the exact order the binding defines.
     * The signature covers the URL-ENCODED values, concatenated with `&` —
     * re-encoding them differently is the classic reason an IdP rejects a
     * signed request that "looks" right.
     *
     * @param  array<string, string>  $parameters
     */
    private static function signQuery(array $parameters, string $privateKeyPem): string
    {
        $parts = [];

        foreach (self::SIGNED_ORDER as $key) {
            if (isset($parameters[$key])) {
                $parts[] = $key.'='.rawurlencode($parameters[$key]);
            }
        }

        $key = openssl_pkey_get_private($privateKeyPem);

        if ($key === false) {
            throw new XmlSecurityException('the service-provider private key could not be read');
        }

        $signature = '';

        if (! openssl_sign(implode('&', $parts), $signature, $key, OPENSSL_ALGO_SHA256)) {
            throw new XmlSecurityException('the AuthnRequest could not be signed');
        }

        return base64_encode($signature);
    }

    /** Opaque handle the IdP echoes back, so the callback knows which login this was. */
    public static function newRelayState(): string
    {
        return Str::lower(bin2hex(random_bytes(16)));
    }
}
