<?php

namespace Tests\Support;

use App\Models\SsoConnection;
use DOMDocument;
use DOMElement;
use RobRichards\XMLSecLibs\XMLSecEnc;
use RobRichards\XMLSecLibs\XMLSecurityDSig;
use RobRichards\XMLSecLibs\XMLSecurityKey;

/**
 * Builds REAL SAML responses — really signed, with a really self-signed
 * certificate — so the attack tests exercise the verifier instead of a mock
 * of it.
 *
 * Every rejection test in SamlSecurityTest starts from a response this class
 * produces and breaks exactly ONE thing. That is the point: if the happy path
 * did not pass through the same code, "the expired assertion was rejected"
 * would prove nothing — it could be rejected for any reason at all.
 *
 * Two keypairs are generated once per process: the IdP's (whose certificate
 * the connection trusts) and an ATTACKER's, which is a perfectly valid
 * signature by a key nobody configured.
 */
final class SamlFixture
{
    public const EMAIL_CLAIM = 'http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress';

    public const NAME_CLAIM = 'http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name';

    public const GROUPS_CLAIM = 'http://schemas.microsoft.com/ws/2008/06/identity/claims/groups';

    public const NAMEID_EMAIL = 'urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress';

    /** @var array<string, array{private: string, certificate: string}> */
    private static array $keys = [];

    // ---- keys --------------------------------------------------------------

    /** @return array{private: string, certificate: string} */
    public static function key(string $name = 'idp'): array
    {
        if (isset(self::$keys[$name])) {
            return self::$keys[$name];
        }

        $key = openssl_pkey_new([
            'private_key_bits' => 2048,
            'private_key_type' => OPENSSL_KEYTYPE_RSA,
            'digest_alg' => 'sha256',
        ]);

        $csr = openssl_csr_new(['commonName' => $name.'.example.test'], $key, ['digest_alg' => 'sha256']);
        $certificate = openssl_csr_sign($csr, null, $key, 3650, ['digest_alg' => 'sha256']);

        openssl_pkey_export($key, $private);
        openssl_x509_export($certificate, $pem);

        return self::$keys[$name] = ['private' => (string) $private, 'certificate' => (string) $pem];
    }

    /** Base64 DER, the shape `sso_connections.idp_certificates` stores. */
    public static function certificateBody(string $name = 'idp'): string
    {
        return SsoConnection::toBase64Der(self::key($name)['certificate']);
    }

    // ---- response building -------------------------------------------------

    /**
     * A complete, valid, signed SAML Response for `$connection`.
     *
     * @param  array<string, mixed>  $options
     *                                         - email, name, groups (list<string>)
     *                                         - inResponseTo: string|null
     *                                         - destination, recipient, audience, issuer: string|null
     *                                         - notBefore, notOnOrAfter, confirmationNotOnOrAfter: string (ISO instants)
     *                                         - assertionId, responseId: string
     *                                         - status: string
     *                                         - nameId, nameIdFormat: string|null
     *                                         - sign: 'assertion' | 'response' | 'both' | 'none'
     *                                         - signWith: key name (default 'idp')
     *                                         - signatureAlgorithm / digestAlgorithm: XMLSecurity URIs
     *                                         - referenceId: string|null — sign but point the Reference elsewhere
     */
    public static function response(SsoConnection $connection, array $options = []): string
    {
        return self::document($connection, $options)->saveXML();
    }

    /** Base64, the way it arrives in a `SAMLResponse` form field. */
    public static function encoded(SsoConnection $connection, array $options = []): string
    {
        return base64_encode(self::response($connection, $options));
    }

    public static function document(SsoConnection $connection, array $options = []): DOMDocument
    {
        $now = time();
        $email = $options['email'] ?? 'ana@acme.example';
        $issuer = $options['issuer'] ?? (string) $connection->idp_entity_id;
        $audience = array_key_exists('audience', $options) ? $options['audience'] : $connection->entityId();
        $destination = array_key_exists('destination', $options) ? $options['destination'] : $connection->acsUrl();
        $recipient = array_key_exists('recipient', $options) ? $options['recipient'] : $connection->acsUrl();
        $inResponseTo = $options['inResponseTo'] ?? null;
        $assertionId = $options['assertionId'] ?? '_'.bin2hex(random_bytes(12));
        $responseId = $options['responseId'] ?? '_'.bin2hex(random_bytes(12));
        $status = $options['status'] ?? 'urn:oasis:names:tc:SAML:2.0:status:Success';
        $nameId = array_key_exists('nameId', $options) ? $options['nameId'] : $email;
        $nameIdFormat = $options['nameIdFormat'] ?? self::NAMEID_EMAIL;

        $instant = static fn (int $offset): string => gmdate('Y-m-d\TH:i:s\Z', $now + $offset);

        $notBefore = $options['notBefore'] ?? $instant(-60);
        $notOnOrAfter = $options['notOnOrAfter'] ?? $instant(600);
        $confirmationNotOnOrAfter = $options['confirmationNotOnOrAfter'] ?? $notOnOrAfter;

        $attributes = '';

        foreach ([self::EMAIL_CLAIM => [$email], self::NAME_CLAIM => [$options['name'] ?? 'Ana Souza']] as $claim => $values) {
            $attributes .= self::attributeXml($claim, $values);
        }

        if (($options['groups'] ?? []) !== []) {
            $attributes .= self::attributeXml(self::GROUPS_CLAIM, (array) $options['groups']);
        }

        $destinationAttr = $destination === null ? '' : ' Destination="'.self::esc((string) $destination).'"';
        $inResponseToAttr = $inResponseTo === null ? '' : ' InResponseTo="'.self::esc($inResponseTo).'"';
        $recipientAttr = $recipient === null ? '' : ' Recipient="'.self::esc((string) $recipient).'"';
        $confirmationInResponseTo = $inResponseTo === null ? '' : ' InResponseTo="'.self::esc($inResponseTo).'"';
        $nameIdXml = $nameId === null
            ? ''
            : '<saml:NameID Format="'.self::esc((string) $nameIdFormat).'">'.self::esc((string) $nameId).'</saml:NameID>';

        $xml = '<?xml version="1.0" encoding="UTF-8"?>'
            .'<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion"'
            .' ID="'.self::esc($responseId).'" Version="2.0" IssueInstant="'.$instant(0).'"'.$destinationAttr.$inResponseToAttr.'>'
            .'<saml:Issuer>'.self::esc($issuer).'</saml:Issuer>'
            .'<samlp:Status><samlp:StatusCode Value="'.self::esc($status).'"/></samlp:Status>'
            // The assertion declares its own namespace, exactly as every real
            // IdP emits it — an encrypted assertion's plaintext has to be a
            // self-contained element, not one leaning on the Response's
            // declarations.
            .'<saml:Assertion xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="'.self::esc($assertionId).'" Version="2.0" IssueInstant="'.$instant(0).'">'
            .'<saml:Issuer>'.self::esc($issuer).'</saml:Issuer>'
            .'<saml:Subject>'
            .$nameIdXml
            .'<saml:SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer">'
            .'<saml:SubjectConfirmationData NotOnOrAfter="'.self::esc($confirmationNotOnOrAfter).'"'.$recipientAttr.$confirmationInResponseTo.'/>'
            .'</saml:SubjectConfirmation>'
            .'</saml:Subject>'
            .'<saml:Conditions NotBefore="'.self::esc($notBefore).'" NotOnOrAfter="'.self::esc($notOnOrAfter).'">'
            .($audience === null ? '' : '<saml:AudienceRestriction><saml:Audience>'.self::esc((string) $audience).'</saml:Audience></saml:AudienceRestriction>')
            .'</saml:Conditions>'
            .'<saml:AuthnStatement AuthnInstant="'.$instant(0).'" SessionIndex="_sess'.bin2hex(random_bytes(4)).'">'
            .'<saml:AuthnContext><saml:AuthnContextClassRef>urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport</saml:AuthnContextClassRef></saml:AuthnContext>'
            .'</saml:AuthnStatement>'
            .($attributes === '' ? '' : '<saml:AttributeStatement>'.$attributes.'</saml:AttributeStatement>')
            .'</saml:Assertion>'
            .'</samlp:Response>';

        $document = new DOMDocument;
        $document->loadXML($xml);

        $sign = $options['sign'] ?? 'assertion';
        $keyName = $options['signWith'] ?? 'idp';

        if ($sign === 'assertion' || $sign === 'both') {
            self::sign($document, self::assertion($document), $keyName, $options);
        }

        if ($sign === 'response' || $sign === 'both') {
            self::sign($document, $document->documentElement, $keyName, $options);
        }

        return $document;
    }

    /**
     * Signs `$element` in place, XML-DSig enveloped, with the SAML `ID`
     * attribute as the reference target — the same shape every identity
     * provider emits.
     *
     * @param  array<string, mixed>  $options
     */
    public static function sign(DOMDocument $document, DOMElement $element, string $keyName, array $options = []): void
    {
        $key = self::key($keyName);

        $dsig = new XMLSecurityDSig;
        $dsig->setCanonicalMethod(XMLSecurityDSig::EXC_C14N);

        $signatureAlgorithm = $options['signatureAlgorithm'] ?? XMLSecurityKey::RSA_SHA256;
        $digestAlgorithm = $options['digestAlgorithm'] ?? XMLSecurityDSig::SHA256;

        // `referenceId` lets a test sign one element while pointing the
        // Reference at another — the shape a wrapping attack needs.
        $target = $options['referenceId'] ?? null;
        $node = $target === null
            ? $element
            : self::byId($document, (string) $target);

        $dsig->addReference(
            $node,
            $digestAlgorithm,
            ['http://www.w3.org/2000/09/xmldsig#enveloped-signature', XMLSecurityDSig::EXC_C14N],
            ['id_name' => 'ID', 'overwrite' => false, 'force_uri' => true],
        );

        $signingKey = new XMLSecurityKey($signatureAlgorithm, ['type' => 'private']);
        $signingKey->loadKey($key['private'], false);
        $dsig->sign($signingKey);
        $dsig->add509Cert($key['certificate']);

        // The SAML schema puts the signature immediately after Issuer.
        $issuer = $element->getElementsByTagNameNS('urn:oasis:names:tc:SAML:2.0:assertion', 'Issuer')->item(0);
        $before = $issuer instanceof DOMElement && $issuer->parentNode?->isSameNode($element) === true
            ? $issuer->nextSibling
            : $element->firstChild;

        $dsig->insertSignature($element, $before);
    }

    /** The `<saml:Assertion>` of a response document. */
    public static function assertion(DOMDocument $document): DOMElement
    {
        $node = $document->getElementsByTagNameNS('urn:oasis:names:tc:SAML:2.0:assertion', 'Assertion')->item(0);

        if (! $node instanceof DOMElement) {
            throw new \RuntimeException('fixture has no assertion');
        }

        return $node;
    }

    private static function byId(DOMDocument $document, string $id): DOMElement
    {
        $xpath = new \DOMXPath($document);
        $node = $xpath->query('//*[@ID="'.$id.'"]')?->item(0);

        if (! $node instanceof DOMElement) {
            throw new \RuntimeException('fixture has no element with ID '.$id);
        }

        return $node;
    }

    // ---- attacks -----------------------------------------------------------

    /**
     * A SIGNATURE-WRAPPING response.
     *
     * The genuinely signed assertion is moved into `<samlp:Extensions>` and a
     * FORGED copy — same shape, different NameID and email, unsigned — takes
     * its place as the Response's child. A verifier that locates the signature
     * with `//ds:Signature` validates the real one (its Reference still
     * resolves to the hidden original) and then reads the forged assertion.
     */
    public static function wrapped(SsoConnection $connection, array $options = []): string
    {
        $document = self::document($connection, $options);
        $response = $document->documentElement;
        $signed = self::assertion($document);

        // The forged copy the attacker wants read.
        $forged = $signed->cloneNode(true);

        foreach ($forged->getElementsByTagNameNS('http://www.w3.org/2000/09/xmldsig#', 'Signature') as $signature) {
            $signature->parentNode?->removeChild($signature);
            break;
        }

        $forged->setAttribute('ID', '_forged'.bin2hex(random_bytes(6)));

        foreach ($forged->getElementsByTagNameNS('urn:oasis:names:tc:SAML:2.0:assertion', 'NameID') as $nameId) {
            $nameId->textContent = $options['attackerEmail'] ?? 'attacker@evil.example';
        }

        foreach ($forged->getElementsByTagNameNS('urn:oasis:names:tc:SAML:2.0:assertion', 'AttributeValue') as $value) {
            if (str_contains($value->textContent, '@')) {
                $value->textContent = $options['attackerEmail'] ?? 'attacker@evil.example';
            }
        }

        // Hide the real one where a naive `//` query still finds its signature.
        $extensions = $document->createElementNS('urn:oasis:names:tc:SAML:2.0:protocol', 'samlp:Extensions');
        $response->replaceChild($forged, $signed);
        $extensions->appendChild($signed);
        $response->appendChild($extensions);

        return base64_encode($document->saveXML());
    }

    /**
     * An XXE attempt: a DOCTYPE declaring an external entity that reads a
     * local file, referenced from the NameID.
     */
    public static function xxe(SsoConnection $connection, string $path = '/etc/passwd'): string
    {
        $document = self::document($connection);
        $xml = $document->saveXML();

        $doctype = '<!DOCTYPE samlp:Response [<!ENTITY xxe SYSTEM "file://'.$path.'">]>';
        $xml = str_replace('<samlp:Response', $doctype.'<samlp:Response', $xml);
        $xml = preg_replace('#(<saml:NameID[^>]*>)[^<]*(</saml:NameID>)#', '$1&xxe;$2', $xml) ?? $xml;

        return base64_encode($xml);
    }

    /** An XSLT transform smuggled into the signature's Transforms list. */
    public static function xsltTransform(SsoConnection $connection): string
    {
        $document = self::document($connection);
        $xpath = new \DOMXPath($document);
        $xpath->registerNamespace('ds', 'http://www.w3.org/2000/09/xmldsig#');

        $transforms = $xpath->query('//ds:Transforms')?->item(0);

        if ($transforms instanceof DOMElement) {
            $transform = $document->createElementNS('http://www.w3.org/2000/09/xmldsig#', 'ds:Transform');
            $transform->setAttribute('Algorithm', 'http://www.w3.org/TR/1999/REC-xslt-19991116');
            $transforms->insertBefore($transform, $transforms->firstChild);
        }

        return base64_encode($document->saveXML());
    }

    /** Encrypts the assertion to the connection's SP certificate. */
    public static function encrypted(SsoConnection $connection, array $options = []): string
    {
        return self::encrypt($connection, $options, null);
    }

    /**
     * The same encrypted envelope, but the PLAINTEXT inside carries a DOCTYPE.
     *
     * This is a real attack, not a contrivance: anyone can encrypt to our
     * PUBLIC key, so the decrypted bytes are attacker-controlled, and a
     * decryptor that hands them to a bare `DOMDocument::loadXML` has an XXE
     * behind the encryption.
     */
    public static function encryptedWithDoctype(SsoConnection $connection, array $options = []): string
    {
        return self::encrypt(
            $connection,
            $options,
            fn (string $plaintext): string => '<!DOCTYPE saml:Assertion [<!ENTITY xxe SYSTEM "file:///etc/passwd">]>'.$plaintext,
        );
    }

    private static function encrypt(SsoConnection $connection, array $options, ?callable $mutatePlaintext): string
    {
        $document = self::document($connection, $options);
        $assertion = self::assertion($document);
        $plaintext = (string) $document->saveXML($assertion);

        $sessionKey = new XMLSecurityKey(XMLSecurityKey::AES256_CBC);
        $sessionKey->generateSessionKey();

        $transportKey = new XMLSecurityKey(XMLSecurityKey::RSA_OAEP_MGF1P, ['type' => 'public']);
        $transportKey->loadKey((string) $connection->sp_certificate, false, true);

        $enc = new XMLSecEnc;
        $enc->setNode($assertion);
        $enc->type = XMLSecEnc::Element;
        $enc->encryptKey($transportKey, $sessionKey);

        /** @var DOMElement $encryptedData */
        $encryptedData = $enc->encryptNode($sessionKey);

        if ($mutatePlaintext !== null) {
            // Re-encrypt a different plaintext under the SAME session key, so
            // the envelope stays structurally identical to a real one.
            $xpath = new \DOMXPath($document);
            $xpath->registerNamespace('xenc', 'http://www.w3.org/2001/04/xmlenc#');
            $cipher = $xpath->query('./xenc:CipherData/xenc:CipherValue', $encryptedData)?->item(0);

            if ($cipher instanceof DOMElement) {
                $cipher->textContent = base64_encode(
                    (string) $sessionKey->encryptData($mutatePlaintext($plaintext)),
                );
            }
        }

        $wrapper = $document->createElementNS('urn:oasis:names:tc:SAML:2.0:assertion', 'saml:EncryptedAssertion');
        $encryptedData->parentNode?->replaceChild($wrapper, $encryptedData);
        $wrapper->appendChild($encryptedData);

        return base64_encode($document->saveXML());
    }

    // ---- helpers -----------------------------------------------------------

    /** @param list<string> $values */
    private static function attributeXml(string $name, array $values): string
    {
        $out = '<saml:Attribute Name="'.self::esc($name).'" NameFormat="urn:oasis:names:tc:SAML:2.0:attrname-format:uri">';

        foreach ($values as $value) {
            $out .= '<saml:AttributeValue xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:type="xs:string">'
                .self::esc((string) $value).'</saml:AttributeValue>';
        }

        return $out.'</saml:Attribute>';
    }

    private static function esc(string $value): string
    {
        return htmlspecialchars($value, ENT_XML1 | ENT_QUOTES, 'UTF-8');
    }
}
