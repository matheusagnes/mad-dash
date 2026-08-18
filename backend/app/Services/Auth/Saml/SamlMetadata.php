<?php

namespace App\Services\Auth\Saml;

use App\Models\SsoConnection;
use DOMElement;

/**
 * The two metadata documents a federation is made of.
 *
 * `forServiceProvider()` renders OURS — the file an admin uploads into Okta,
 * Entra ID or Google Workspace instead of typing four URLs by hand.
 * `parseIdentityProvider()` reads THEIRS and returns the fields the settings
 * form prefills, so the same admin never has to copy a base64 certificate
 * across a browser tab.
 *
 * Parsing runs through XmlSecurity like every other inbound document: an IdP
 * metadata file is uploaded by a human, but it arrives over the network from
 * somewhere else, and "an admin pasted it" is not a security property.
 */
class SamlMetadata
{
    public const REDIRECT_BINDING = 'urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect';

    public const POST_BINDING = 'urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST';

    /**
     * SP metadata for one connection.
     *
     * `AuthnRequestsSigned` and the KeyDescriptor only appear when a keypair
     * actually exists — advertising a signing key we do not have is how an
     * IdP ends up rejecting every request.
     */
    public static function forServiceProvider(SsoConnection $connection): string
    {
        $entityId = self::escape($connection->entityId());
        $acs = self::escape($connection->acsUrl());
        $nameIdFormat = self::escape((string) $connection->nameid_format);
        $signed = $connection->sign_authn_requests ? 'true' : 'false';
        $wantSigned = $connection->want_assertions_signed ? 'true' : 'false';

        $keyDescriptor = '';
        $certificate = SsoConnection::toBase64Der((string) $connection->sp_certificate);

        if ($certificate !== '') {
            // `use="signing"` and `use="encryption"` both point at the same
            // certificate: one keypair, two roles, which is what every IdP
            // console expects from a service provider of this size.
            foreach (['signing', 'encryption'] as $use) {
                $keyDescriptor .= <<<XML

        <md:KeyDescriptor use="{$use}">
          <ds:KeyInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#">
            <ds:X509Data><ds:X509Certificate>{$certificate}</ds:X509Certificate></ds:X509Data>
          </ds:KeyInfo>
        </md:KeyDescriptor>
XML;
            }
        }

        return <<<XML
<?xml version="1.0" encoding="UTF-8"?>
<md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" entityID="{$entityId}">
  <md:SPSSODescriptor AuthnRequestsSigned="{$signed}" WantAssertionsSigned="{$wantSigned}" protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol">{$keyDescriptor}
    <md:NameIDFormat>{$nameIdFormat}</md:NameIDFormat>
    <md:AssertionConsumerService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" Location="{$acs}" index="0" isDefault="true"/>
  </md:SPSSODescriptor>
</md:EntityDescriptor>

XML;
    }

    /**
     * Reads an IdP metadata document into the shape the settings form uses.
     *
     * @return array{entityId: string|null, ssoUrl: string|null, sloUrl: string|null, certificates: list<string>, nameIdFormat: string|null}
     *
     * @throws XmlSecurityException
     */
    public static function parseIdentityProvider(string $xml): array
    {
        $document = XmlSecurity::load($xml);
        $xpath = XmlSecurity::xpath($document);

        $root = $document->documentElement;

        // Federations publish an EntitiesDescriptor wrapping several entities;
        // take the first one that actually describes an IdP.
        $descriptor = $root?->localName === 'EntityDescriptor'
            ? $root
            : $xpath->query('//md:EntityDescriptor')?->item(0);

        if (! $descriptor instanceof DOMElement) {
            throw new XmlSecurityException('no md:EntityDescriptor in the document');
        }

        $idp = XmlSecurity::xpath($document)->query('.//md:IDPSSODescriptor', $descriptor)?->item(0);

        if (! $idp instanceof DOMElement) {
            throw new XmlSecurityException('the document describes no identity provider');
        }

        $ssoUrl = null;
        $sloUrl = null;

        foreach (XmlSecurity::children($idp, XmlSecurity::MD, 'SingleSignOnService') as $service) {
            $binding = XmlSecurity::attribute($service, 'Binding');

            // Redirect first, POST as the fallback — that is the order we can
            // actually send a request in.
            if ($binding === self::REDIRECT_BINDING) {
                $ssoUrl = XmlSecurity::attribute($service, 'Location');
                break;
            }

            if ($binding === self::POST_BINDING && $ssoUrl === null) {
                $ssoUrl = XmlSecurity::attribute($service, 'Location');
            }
        }

        foreach (XmlSecurity::children($idp, XmlSecurity::MD, 'SingleLogoutService') as $service) {
            if (XmlSecurity::attribute($service, 'Binding') === self::REDIRECT_BINDING) {
                $sloUrl = XmlSecurity::attribute($service, 'Location');
                break;
            }
        }

        $certificates = [];

        foreach (XmlSecurity::children($idp, XmlSecurity::MD, 'KeyDescriptor') as $key) {
            $use = XmlSecurity::attribute($key, 'use');

            // An encryption-only key cannot verify anything; skipping it keeps
            // the trusted set honest.
            if ($use !== null && $use !== 'signing') {
                continue;
            }

            foreach ($xpath->query('.//ds:X509Certificate', $key) ?: [] as $node) {
                $pem = SsoConnection::toPem($node->textContent);

                if ($pem !== null) {
                    $certificates[] = SsoConnection::toBase64Der($pem);
                }
            }
        }

        $nameIdFormat = null;
        $formats = XmlSecurity::children($idp, XmlSecurity::MD, 'NameIDFormat');

        foreach ($formats as $format) {
            $value = trim($format->textContent);

            if (str_contains($value, 'emailAddress')) {
                $nameIdFormat = $value;
                break;
            }

            $nameIdFormat ??= $value;
        }

        return [
            'entityId' => XmlSecurity::attribute($descriptor, 'entityID'),
            'ssoUrl' => $ssoUrl,
            'sloUrl' => $sloUrl,
            'certificates' => array_values(array_unique($certificates)),
            'nameIdFormat' => $nameIdFormat,
        ];
    }

    private static function escape(string $value): string
    {
        return htmlspecialchars($value, ENT_XML1 | ENT_QUOTES, 'UTF-8');
    }
}
