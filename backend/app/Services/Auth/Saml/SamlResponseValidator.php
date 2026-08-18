<?php

namespace App\Services\Auth\Saml;

use App\Models\SsoConnection;
use DOMDocument;
use DOMElement;
use DOMNode;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Cache;
use RobRichards\XMLSecLibs\XMLSecEnc;
use RobRichards\XMLSecLibs\XMLSecurityDSig;
use RobRichards\XMLSecLibs\XMLSecurityKey;
use Throwable;

/**
 * Validates a SAML 2.0 `<Response>` and hands back the assertion it proves.
 *
 * XML-DSig itself is NOT hand-rolled: canonicalization, digesting and the RSA
 * verification come from robrichards/xmlseclibs, the same primitive
 * simplesamlphp and onelogin build on. What lives here is everything that
 * library deliberately leaves to the caller — and every one of those choices
 * is a documented way SAML deployments get broken:
 *
 *  1. **WHICH element is signed.** The signature is located as a DIRECT CHILD
 *     of the element being verified, never with `//ds:Signature`. A signature
 *     found anywhere else is not this element's signature.
 *  2. **WHICH key.** Verification runs against the CONFIGURED certificates
 *     only. The `<KeyInfo>` inside the message is never trusted — a verifier
 *     that uses the embedded certificate accepts anything anyone self-signs.
 *  3. **Signature wrapping.** Three independent guards: the document must
 *     contain exactly ONE assertion; the reference URI must name the verified
 *     element's own `ID` and exactly one element may carry that ID; and the
 *     node the digest actually covered must be the *same DOM node* we then
 *     read (`isSameNode`, not "looks equal"). Reading a different element from
 *     the one that was signed is the entire class of attack.
 *  4. **Algorithms.** SignatureMethod, DigestMethod, CanonicalizationMethod
 *     and every Transform are allowlisted before any crypto runs. SHA-1 is
 *     refused, and so is any transform other than enveloped-signature + c14n
 *     — which is what keeps an XSLT transform out of the verification path.
 *  5. **Ordering.** The Response signature is verified BEFORE anything mutates
 *     the document (xmlseclibs detaches the signature node to apply the
 *     enveloped transform), and decryption happens after it, so a signature
 *     over the ciphertext still means something.
 *  6. **Decryption re-parses.** `XMLSecEnc::decryptNode($key, true)` would
 *     load the plaintext through a bare `DOMDocument`. Anyone holding our
 *     public key can produce ciphertext, so that plaintext is hostile input:
 *     we decrypt to a STRING and re-parse it through XmlSecurity.
 *  7. **Freshness and single use.** NotBefore/NotOnOrAfter on both Conditions
 *     and SubjectConfirmationData, with a clamped skew, plus an atomic
 *     `Cache::add` on the assertion ID so a captured assertion is worth
 *     exactly one login.
 *
 * Failures throw XmlSecurityException with a message meant for the log and
 * the admin's "test connection" panel. The browser only ever sees `sso.failed`.
 */
class SamlResponseValidator
{
    private const STATUS_SUCCESS = 'urn:oasis:names:tc:SAML:2.0:status:Success';

    private const BEARER = 'urn:oasis:names:tc:SAML:2.0:cm:bearer';

    private const REPLAY_PREFIX = 'md-dash:saml:seen:';

    /** Signature algorithms we accept. SHA-1 is not one of them. */
    private const SIGNATURE_ALGORITHMS = [
        XMLSecurityKey::RSA_SHA256,
        XMLSecurityKey::RSA_SHA384,
        XMLSecurityKey::RSA_SHA512,
    ];

    /** Digest algorithms we accept on a Reference. */
    private const DIGEST_ALGORITHMS = [
        XMLSecurityDSig::SHA256,
        XMLSecurityDSig::SHA384,
        XMLSecurityDSig::SHA512,
    ];

    /** Canonicalization we accept, for SignedInfo and for Transforms. */
    private const C14N_ALGORITHMS = [
        XMLSecurityDSig::C14N,
        XMLSecurityDSig::C14N_COMMENTS,
        XMLSecurityDSig::EXC_C14N,
        XMLSecurityDSig::EXC_C14N_COMMENTS,
    ];

    private const ENVELOPED = 'http://www.w3.org/2000/09/xmldsig#enveloped-signature';

    public function __construct(private readonly SsoConnection $connection) {}

    /**
     * @param  string  $rawXml  the decoded (not base64) SAML Response
     * @param  string|null  $expectedInResponseTo  the AuthnRequest ID for an SP-initiated login,
     *                                             null for IdP-initiated
     *
     * @throws XmlSecurityException
     */
    public function validate(string $rawXml, ?string $expectedInResponseTo): SamlAssertion
    {
        $document = XmlSecurity::load($rawXml);
        $response = $document->documentElement;

        if (! $response instanceof DOMElement
            || $response->localName !== 'Response'
            || $response->namespaceURI !== XmlSecurity::SAMLP) {
            throw new XmlSecurityException('root element is not a samlp:Response');
        }

        if (XmlSecurity::attribute($response, 'Version') !== '2.0') {
            throw new XmlSecurityException('Response is not SAML 2.0');
        }

        $this->assertDestination($response);
        $this->assertInResponseTo($response, $expectedInResponseTo);
        $this->assertIssuer($response);
        $this->assertSuccess($response);

        // (5) Response signature FIRST — before decryption moves anything.
        $responseSigned = $this->verifySignatureOn($response, 'Response');

        [$assertion, $wasEncrypted] = $this->resolveAssertion($response, $responseSigned);

        $assertionSigned = $this->verifySignatureOn($assertion, 'Assertion');

        $this->assertSignaturePolicy($responseSigned, $assertionSigned);

        return $this->readAssertion(
            $assertion,
            $expectedInResponseTo,
            $wasEncrypted,
            array_values(array_filter([
                $responseSigned ? 'Response' : null,
                $assertionSigned ? 'Assertion' : null,
            ])),
        );
    }

    // ---- response-level checks --------------------------------------------

    private function assertDestination(DOMElement $response): void
    {
        $destination = XmlSecurity::attribute($response, 'Destination');

        // Optional in the schema, mandatory once present: it is what stops an
        // assertion minted for another service provider being replayed here.
        if ($destination !== null && ! $this->urlMatches($destination, $this->connection->acsUrl())) {
            throw new XmlSecurityException('Destination does not match the ACS URL');
        }
    }

    private function assertInResponseTo(DOMElement $response, ?string $expected): void
    {
        $inResponseTo = XmlSecurity::attribute($response, 'InResponseTo');

        if ($expected !== null) {
            if ($inResponseTo === null || ! hash_equals($expected, $inResponseTo)) {
                throw new XmlSecurityException('InResponseTo does not match the AuthnRequest');
            }

            return;
        }

        // No pending request. That is IdP-initiated login — allowed only when
        // the admin opted in, and only for a response that does not claim to
        // answer a request we never made.
        if (! $this->connection->allow_idp_initiated) {
            throw new XmlSecurityException('unsolicited Response and IdP-initiated login is disabled');
        }

        if ($inResponseTo !== null) {
            throw new XmlSecurityException('Response carries InResponseTo but no request is pending');
        }
    }

    private function assertIssuer(DOMElement $response): void
    {
        $issuer = XmlSecurity::childText($response, XmlSecurity::SAML, 'Issuer');

        if ($issuer !== null && $issuer !== trim((string) $this->connection->idp_entity_id)) {
            throw new XmlSecurityException('Response Issuer is not the configured identity provider');
        }
    }

    private function assertSuccess(DOMElement $response): void
    {
        $status = XmlSecurity::child($response, XmlSecurity::SAMLP, 'Status');
        $code = $status === null ? null : XmlSecurity::child($status, XmlSecurity::SAMLP, 'StatusCode');
        $value = $code === null ? null : XmlSecurity::attribute($code, 'Value');

        if ($value !== self::STATUS_SUCCESS) {
            throw new XmlSecurityException('Response status is not Success: '.($value ?? 'missing'));
        }
    }

    // ---- assertion extraction ---------------------------------------------

    /**
     * @return array{0: DOMElement, 1: bool} the assertion element and whether it arrived encrypted
     */
    private function resolveAssertion(DOMElement $response, bool $responseSigned): array
    {
        $document = $response->ownerDocument;
        $plain = $this->countAssertions($document);
        $encrypted = XmlSecurity::children($response, XmlSecurity::SAML, 'EncryptedAssertion');

        // (3) Exactly one assertion in the whole document. A wrapping attack
        // needs at least two — the signed original it keeps for the verifier
        // and the forged one it wants read.
        if ($plain + count($encrypted) !== 1) {
            throw new XmlSecurityException('expected exactly one assertion, found '.($plain + count($encrypted)));
        }

        if ($encrypted !== []) {
            if (! $responseSigned && ! $this->connection->want_assertions_signed) {
                throw new XmlSecurityException('encrypted assertion with no signature to bind it');
            }

            return [$this->decrypt($encrypted[0]), true];
        }

        $assertion = XmlSecurity::child($response, XmlSecurity::SAML, 'Assertion');

        if ($assertion === null) {
            throw new XmlSecurityException('Assertion is not a direct child of Response');
        }

        return [$assertion, false];
    }

    /** Every saml:Assertion anywhere in the document, however deeply buried. */
    private function countAssertions(DOMDocument $document): int
    {
        return XmlSecurity::xpath($document)->query('//saml:Assertion')?->length ?? 0;
    }

    /**
     * Decrypts an `<EncryptedAssertion>` with the SP private key.
     *
     * (6) The plaintext is re-parsed through the hardened loader and kept in
     * its OWN document. It is never imported back into the response document:
     * an imported node canonicalizes differently than the bytes that were
     * signed, which would break a perfectly valid assertion signature.
     */
    private function decrypt(DOMElement $encryptedAssertion): DOMElement
    {
        $privateKeyPem = trim((string) $this->connection->sp_private_key);

        if ($privateKeyPem === '') {
            throw new XmlSecurityException('encrypted assertion but no service-provider private key is configured');
        }

        $encryptedData = XmlSecurity::child($encryptedAssertion, XmlSecurity::XENC, 'EncryptedData');

        if ($encryptedData === null) {
            throw new XmlSecurityException('EncryptedAssertion has no EncryptedData');
        }

        try {
            $enc = new XMLSecEnc;
            $enc->setNode($encryptedData);
            $enc->type = $encryptedData->getAttribute('Type');

            $symmetricKey = $enc->locateKey($encryptedData);

            if (! $symmetricKey instanceof XMLSecurityKey) {
                throw new XmlSecurityException('unsupported data encryption algorithm');
            }

            $keyInfo = $enc->locateKeyInfo($symmetricKey);

            if (! $keyInfo instanceof XMLSecurityKey || ! $keyInfo->isEncrypted) {
                // A session key sent in the clear would mean the assertion is
                // not really encrypted to us at all.
                throw new XmlSecurityException('EncryptedAssertion carries no EncryptedKey');
            }

            // The session key is itself RSA-encrypted to our public key. It is
            // decrypted through the KeyInfo's OWN XMLSecEnc context
            // (`encryptedCtx`), which points at the <EncryptedKey> node —
            // decrypting it through the outer context would read the
            // assertion's ciphertext with an RSA key and fail.
            $transport = new XMLSecurityKey($keyInfo->getAlgorith(), ['type' => 'private']);
            $transport->loadKey($privateKeyPem, false);
            $keyInfo->key = $transport->key;

            $keyContext = $keyInfo->encryptedCtx;

            if (! $keyContext instanceof XMLSecEnc) {
                throw new XmlSecurityException('EncryptedAssertion key context is unusable');
            }

            $symmetricKey->loadKey((string) $keyContext->decryptKey($keyInfo));

            // replace = false: give us the STRING, not a bare DOMDocument parse.
            $plaintext = $enc->decryptNode($symmetricKey, false);
        } catch (XmlSecurityException $e) {
            throw $e;
        } catch (Throwable) {
            throw new XmlSecurityException('assertion could not be decrypted');
        }

        if (! is_string($plaintext) || $plaintext === '') {
            throw new XmlSecurityException('assertion decrypted to nothing');
        }

        $document = XmlSecurity::load($plaintext);
        $assertion = $document->documentElement;

        if (! $assertion instanceof DOMElement
            || $assertion->localName !== 'Assertion'
            || $assertion->namespaceURI !== XmlSecurity::SAML) {
            throw new XmlSecurityException('decrypted payload is not a saml:Assertion');
        }

        if ($this->countAssertions($document) !== 1) {
            throw new XmlSecurityException('decrypted payload carries more than one assertion');
        }

        return $assertion;
    }

    // ---- signatures --------------------------------------------------------

    /**
     * Verifies the signature that is a DIRECT CHILD of `$element`, if any.
     *
     * @return bool false when the element carries no signature at all; true
     *              when it carries one and that one verified. Anything in
     *              between throws — a present-but-broken signature is never
     *              "unsigned".
     */
    private function verifySignatureOn(DOMElement $element, string $label): bool
    {
        // (1) Direct children only. `//ds:Signature` would happily pick up the
        // signature of a *different* element and call this one verified.
        $signatures = XmlSecurity::children($element, XmlSecurity::DS, 'Signature');

        if ($signatures === []) {
            return false;
        }

        if (count($signatures) > 1) {
            throw new XmlSecurityException($label.' carries more than one signature');
        }

        $signature = $signatures[0];
        $algorithm = $this->assertAllowedAlgorithms($signature, $label);

        $id = XmlSecurity::attribute($element, 'ID');

        if ($id === null) {
            throw new XmlSecurityException($label.' is signed but has no ID to reference');
        }

        $dsig = new XMLSecurityDSig;
        // `ID` (SAML) rather than `Id`/`xml:id`, so the reference resolver
        // looks at exactly the attribute the SAML schema defines.
        $dsig->idKeys = ['ID'];
        $dsig->sigNode = $signature;

        try {
            $dsig->canonicalizeSignedInfo();
            $references = $dsig->getRefIDs();
        } catch (Throwable) {
            throw new XmlSecurityException($label.' signature is malformed');
        }

        // (3a) One reference, naming this element.
        if (count($references) !== 1 || $references[0] !== $id) {
            throw new XmlSecurityException($label.' signature does not reference the element it is attached to');
        }

        // (3b) …and exactly one element in the document answers to that ID, so
        // the reference resolver cannot be steered onto a planted twin.
        $sameId = XmlSecurity::xpath($element->ownerDocument)
            ->query('//*[@ID="'.addslashes($id).'"]');

        if (($sameId?->length ?? 0) !== 1) {
            throw new XmlSecurityException($label.' ID is not unique in the document');
        }

        try {
            $dsig->validateReference();
        } catch (Throwable) {
            throw new XmlSecurityException($label.' digest does not match the signed content');
        }

        // (3c) The node the digest actually covered has to be THIS node.
        $validated = $dsig->getValidatedNodes();

        if (! is_array($validated) || count($validated) !== 1) {
            throw new XmlSecurityException($label.' signature covers an unexpected number of nodes');
        }

        $covered = reset($validated);

        if (! $covered instanceof DOMNode || ! $covered->isSameNode($element)) {
            throw new XmlSecurityException($label.' signature covers a different element (signature wrapping)');
        }

        // (2) Configured certificates only — never the message's own KeyInfo.
        $certificates = $this->connection->certificates();

        if ($certificates === []) {
            throw new XmlSecurityException('no identity-provider certificate is configured');
        }

        foreach ($certificates as $pem) {
            try {
                $key = new XMLSecurityKey($algorithm, ['type' => 'public']);
                $key->loadKey($pem, false, true);

                if ($dsig->verify($key) === 1) {
                    return true;
                }
            } catch (Throwable) {
                // A certificate that will not load is a configuration problem,
                // not a verdict: keep trying the others (this is what makes a
                // rotation window work).
                continue;
            }
        }

        throw new XmlSecurityException($label.' signature does not verify against any configured certificate');
    }

    /**
     * (4) Algorithm allowlist, applied BEFORE any crypto runs.
     *
     * @return string the SignatureMethod algorithm, for the key we build next
     */
    private function assertAllowedAlgorithms(DOMElement $signature, string $label): string
    {
        $xpath = XmlSecurity::xpath($signature->ownerDocument);

        $method = $xpath->query('./ds:SignedInfo/ds:SignatureMethod/@Algorithm', $signature)?->item(0)?->nodeValue;

        if (! is_string($method) || ! in_array($method, self::SIGNATURE_ALGORITHMS, true)) {
            throw new XmlSecurityException($label.' uses a refused signature algorithm: '.($method ?? 'missing'));
        }

        $c14n = $xpath->query('./ds:SignedInfo/ds:CanonicalizationMethod/@Algorithm', $signature)?->item(0)?->nodeValue;

        if (! is_string($c14n) || ! in_array($c14n, self::C14N_ALGORITHMS, true)) {
            throw new XmlSecurityException($label.' uses a refused canonicalization method');
        }

        $digests = $xpath->query('./ds:SignedInfo/ds:Reference/ds:DigestMethod/@Algorithm', $signature);

        if (($digests?->length ?? 0) === 0) {
            throw new XmlSecurityException($label.' signature has no digest method');
        }

        foreach ($digests as $digest) {
            if (! in_array($digest->nodeValue, self::DIGEST_ALGORITHMS, true)) {
                throw new XmlSecurityException($label.' uses a refused digest algorithm');
            }
        }

        // Only the enveloped-signature transform and canonicalization. This is
        // where an XSLT or an XPath-filter transform would otherwise sneak a
        // second evaluation engine into signature verification.
        $transforms = $xpath->query('./ds:SignedInfo/ds:Reference/ds:Transforms/ds:Transform/@Algorithm', $signature);

        foreach ($transforms ?? [] as $transform) {
            if ($transform->nodeValue !== self::ENVELOPED
                && ! in_array($transform->nodeValue, self::C14N_ALGORITHMS, true)) {
                throw new XmlSecurityException($label.' uses a refused transform: '.$transform->nodeValue);
            }
        }

        return $method;
    }

    private function assertSignaturePolicy(bool $responseSigned, bool $assertionSigned): void
    {
        // An unsigned SAML response is an unauthenticated assertion of
        // identity — it is a piece of XML anybody can POST.
        if (! $responseSigned && ! $assertionSigned) {
            throw new XmlSecurityException('neither the Response nor the Assertion is signed');
        }

        if ($this->connection->want_response_signed && ! $responseSigned) {
            throw new XmlSecurityException('the connection requires a signed Response');
        }

        // A response signature covers the assertion, so it satisfies the
        // requirement; nothing else does.
        if ($this->connection->want_assertions_signed && ! $assertionSigned && ! $responseSigned) {
            throw new XmlSecurityException('the connection requires a signed Assertion');
        }
    }

    // ---- assertion body ----------------------------------------------------

    /**
     * @param  list<string>  $signedElements
     */
    private function readAssertion(
        DOMElement $assertion,
        ?string $expectedInResponseTo,
        bool $wasEncrypted,
        array $signedElements,
    ): SamlAssertion {
        if (XmlSecurity::attribute($assertion, 'Version') !== '2.0') {
            throw new XmlSecurityException('Assertion is not SAML 2.0');
        }

        $id = XmlSecurity::attribute($assertion, 'ID');

        if ($id === null) {
            throw new XmlSecurityException('Assertion has no ID');
        }

        $issuer = XmlSecurity::childText($assertion, XmlSecurity::SAML, 'Issuer');

        if ($issuer === null || $issuer !== trim((string) $this->connection->idp_entity_id)) {
            throw new XmlSecurityException('Assertion Issuer is not the configured identity provider');
        }

        $this->assertConditions($assertion);
        [$nameId, $format, $notOnOrAfter] = $this->assertSubject($assertion, $expectedInResponseTo);
        $this->assertNotReplayed($id, $notOnOrAfter);

        return new SamlAssertion(
            id: $id,
            issuer: $issuer,
            nameId: $nameId,
            nameIdFormat: $format,
            sessionIndex: $this->sessionIndex($assertion),
            attributes: $this->attributes($assertion),
            signedElements: $signedElements,
            wasEncrypted: $wasEncrypted,
        );
    }

    private function assertConditions(DOMElement $assertion): void
    {
        $conditions = XmlSecurity::child($assertion, XmlSecurity::SAML, 'Conditions');

        if ($conditions === null) {
            throw new XmlSecurityException('Assertion has no Conditions');
        }

        $this->assertWindow(
            XmlSecurity::attribute($conditions, 'NotBefore'),
            XmlSecurity::attribute($conditions, 'NotOnOrAfter'),
            'Conditions',
        );

        // Audience: this assertion has to have been minted FOR US. Without it
        // an assertion the same IdP issued to any other service provider
        // would be a valid login here.
        $restrictions = XmlSecurity::children($conditions, XmlSecurity::SAML, 'AudienceRestriction');

        if ($restrictions === []) {
            throw new XmlSecurityException('Assertion has no AudienceRestriction');
        }

        $expected = $this->connection->entityId();

        foreach ($restrictions as $restriction) {
            $audiences = array_map(
                fn (DOMElement $node): string => trim($node->textContent),
                XmlSecurity::children($restriction, XmlSecurity::SAML, 'Audience'),
            );

            // Every restriction must independently admit us — that is what
            // "restriction" means; they intersect, they do not union.
            if (! in_array($expected, $audiences, true)) {
                throw new XmlSecurityException('Assertion audience does not include this service provider');
            }
        }
    }

    /**
     * @return array{0: string|null, 1: string|null, 2: Carbon|null}
     */
    private function assertSubject(DOMElement $assertion, ?string $expectedInResponseTo): array
    {
        $subject = XmlSecurity::child($assertion, XmlSecurity::SAML, 'Subject');

        if ($subject === null) {
            throw new XmlSecurityException('Assertion has no Subject');
        }

        $nameIdNode = XmlSecurity::child($subject, XmlSecurity::SAML, 'NameID');

        if ($nameIdNode === null) {
            throw new XmlSecurityException('Subject has no NameID (encrypted NameIDs are not supported)');
        }

        $nameId = trim($nameIdNode->textContent);
        $format = XmlSecurity::attribute($nameIdNode, 'Format');

        $configured = trim((string) $this->connection->nameid_format);

        if ($configured !== '' && $format !== null && $format !== $configured) {
            throw new XmlSecurityException('NameID format is not the configured one');
        }

        // At least one bearer SubjectConfirmation must fully check out.
        $latest = null;
        $confirmed = false;

        foreach (XmlSecurity::children($subject, XmlSecurity::SAML, 'SubjectConfirmation') as $confirmation) {
            if (XmlSecurity::attribute($confirmation, 'Method') !== self::BEARER) {
                continue;
            }

            $data = XmlSecurity::child($confirmation, XmlSecurity::SAML, 'SubjectConfirmationData');

            if ($data === null) {
                continue;
            }

            $recipient = XmlSecurity::attribute($data, 'Recipient');

            if ($recipient !== null && ! $this->urlMatches($recipient, $this->connection->acsUrl())) {
                continue;
            }

            $inResponseTo = XmlSecurity::attribute($data, 'InResponseTo');

            if ($expectedInResponseTo !== null
                && ($inResponseTo === null || ! hash_equals($expectedInResponseTo, $inResponseTo))) {
                continue;
            }

            if ($expectedInResponseTo === null && $inResponseTo !== null) {
                continue;
            }

            $notOnOrAfter = XmlSecurity::attribute($data, 'NotOnOrAfter');

            if ($notOnOrAfter === null) {
                // The spec makes it required for the bearer method, and it is
                // the only thing bounding how long a stolen POST stays usable.
                continue;
            }

            try {
                $this->assertWindow(XmlSecurity::attribute($data, 'NotBefore'), $notOnOrAfter, 'SubjectConfirmationData');
            } catch (XmlSecurityException) {
                continue;
            }

            $confirmed = true;
            $latest = Carbon::parse($notOnOrAfter);
            break;
        }

        if (! $confirmed) {
            throw new XmlSecurityException('no usable bearer SubjectConfirmation (recipient, InResponseTo or validity window)');
        }

        return [$nameId === '' ? null : $nameId, $format, $latest];
    }

    /**
     * NotBefore / NotOnOrAfter with a clamped skew.
     *
     * The skew widens the window at BOTH ends by the same bounded amount —
     * never more than SsoConnection::MAX_CLOCK_SKEW, so a mistyped
     * configuration cannot turn a 5-minute assertion into a day-long one.
     */
    private function assertWindow(?string $notBefore, ?string $notOnOrAfter, string $label): void
    {
        $skew = $this->connection->clockSkew();
        $now = Carbon::now();

        if ($notBefore !== null) {
            $start = $this->instant($notBefore, $label.'/NotBefore');

            if ($now->lt($start->copy()->subSeconds($skew))) {
                throw new XmlSecurityException($label.' is not valid yet');
            }
        }

        if ($notOnOrAfter !== null) {
            $end = $this->instant($notOnOrAfter, $label.'/NotOnOrAfter');

            if ($now->gte($end->copy()->addSeconds($skew))) {
                throw new XmlSecurityException($label.' has expired');
            }
        }
    }

    private function instant(string $value, string $label): Carbon
    {
        try {
            return Carbon::parse($value);
        } catch (Throwable) {
            throw new XmlSecurityException($label.' is not a parseable instant');
        }
    }

    /**
     * (7) One assertion, one login. `Cache::add` is atomic on every store we
     * support, so two concurrent POSTs of the same captured assertion cannot
     * both win the race.
     *
     * The entry lives until the assertion would have expired anyway (plus the
     * skew), bounded by `saml.replay_ttl` — remembering it for longer buys
     * nothing, since an expired assertion is already refused by the window
     * check above.
     */
    private function assertNotReplayed(string $assertionId, ?Carbon $notOnOrAfter): void
    {
        $bound = (int) config('mad-dash.sso.saml.replay_ttl', 86400);
        $ttl = $notOnOrAfter === null
            ? $bound
            : max(60, min($bound, (int) ceil(now()->diffInSeconds($notOnOrAfter, false)) + $this->connection->clockSkew()));

        $key = self::REPLAY_PREFIX.$this->connection->id.':'.hash('sha256', $assertionId);

        if (! Cache::add($key, true, $ttl)) {
            throw new XmlSecurityException('assertion ID has already been used (replay)');
        }
    }

    private function sessionIndex(DOMElement $assertion): ?string
    {
        foreach (XmlSecurity::children($assertion, XmlSecurity::SAML, 'AuthnStatement') as $statement) {
            $index = XmlSecurity::attribute($statement, 'SessionIndex');

            if ($index !== null) {
                return $index;
            }
        }

        return null;
    }

    /**
     * @return array<string, list<string>>
     */
    private function attributes(DOMElement $assertion): array
    {
        $out = [];

        foreach (XmlSecurity::children($assertion, XmlSecurity::SAML, 'AttributeStatement') as $statement) {
            foreach (XmlSecurity::children($statement, XmlSecurity::SAML, 'Attribute') as $attribute) {
                $name = XmlSecurity::attribute($attribute, 'Name')
                    ?? XmlSecurity::attribute($attribute, 'FriendlyName');

                if ($name === null) {
                    continue;
                }

                $values = [];

                foreach (XmlSecurity::children($attribute, XmlSecurity::SAML, 'AttributeValue') as $value) {
                    $values[] = trim($value->textContent);
                }

                $out[$name] = array_merge($out[$name] ?? [], $values);
            }
        }

        return $out;
    }

    /** Trailing-slash-insensitive URL comparison; everything else must match exactly. */
    private function urlMatches(string $a, string $b): bool
    {
        return rtrim($a, '/') === rtrim($b, '/');
    }
}
