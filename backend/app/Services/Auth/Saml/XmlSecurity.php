<?php

namespace App\Services\Auth\Saml;

use DOMDocument;
use DOMElement;
use DOMNode;
use DOMXPath;
use Throwable;

/**
 * The ONE door XML from an identity provider comes through.
 *
 * Every SAML break that is not a signature break is an XML break, so this
 * class exists to make the dangerous parts of libxml unreachable rather than
 * to be remembered at each call site:
 *
 *  - **No DTD, at all.** A `<!DOCTYPE>` is rejected on the raw bytes BEFORE
 *    the parser sees them, and again on the parsed document. That single rule
 *    removes classic XXE, parameter-entity XXE, billion-laughs expansion and
 *    external DTD subset fetches in one move — none of them are expressible
 *    without a doctype, and no legitimate SAML message carries one.
 *  - **No external entity resolution.** The libxml entity loader is replaced
 *    with one that returns nothing for the duration of the parse, so even a
 *    libxml build that would try is handed a dead end. `LIBXML_NONET` blocks
 *    the network path as well, and `LIBXML_NOENT` — the flag whose name reads
 *    like it disables entities but actually *substitutes* them — is never set.
 *  - **No XSLT.** An `<?xml-stylesheet?>` processing instruction is rejected;
 *    we never invoke a transform engine, and a document that expects one is
 *    not a document we should be reading.
 *  - **Bounded input.** A hard byte cap, before parsing, so a decompression
 *    or a giant POST cannot be turned into memory pressure.
 *
 * Nothing here throws a descriptive error outward: callers translate every
 * failure into the same opaque `sso.failed`, exactly like the OIDC flow.
 */
class XmlSecurity
{
    public const SAML = 'urn:oasis:names:tc:SAML:2.0:assertion';

    public const SAMLP = 'urn:oasis:names:tc:SAML:2.0:protocol';

    public const DS = 'http://www.w3.org/2000/09/xmldsig#';

    public const XENC = 'http://www.w3.org/2001/04/xmlenc#';

    public const MD = 'urn:oasis:names:tc:SAML:2.0:metadata';

    /** Largest XML document we will parse, in bytes (1 MiB — an assertion is a few KiB). */
    public const MAX_BYTES = 1048576;

    /**
     * Parse hostile XML into a DOM, or throw.
     *
     * @throws XmlSecurityException
     */
    public static function load(string $xml): DOMDocument
    {
        if ($xml === '' || strlen($xml) > self::MAX_BYTES) {
            throw new XmlSecurityException('document rejected: empty or over the size cap');
        }

        // Raw-byte gate first. The parser must never be asked to make a
        // decision about a doctype, only to parse a document that has none.
        if (preg_match('/<\s*!\s*DOCTYPE/i', $xml) === 1) {
            throw new XmlSecurityException('document rejected: DOCTYPE is not allowed');
        }

        if (preg_match('/<\?\s*xml-stylesheet/i', $xml) === 1) {
            throw new XmlSecurityException('document rejected: processing instructions are not allowed');
        }

        $previousErrors = libxml_use_internal_errors(true);
        // Any entity the parser tries to pull in resolves to nothing. Note we
        // deliberately do NOT pass LIBXML_NOENT: that flag *substitutes*
        // entities, which is the opposite of what its name suggests.
        libxml_set_external_entity_loader(static fn (): null => null);

        $document = new DOMDocument('1.0', 'UTF-8');
        $document->preserveWhiteSpace = true;
        $document->formatOutput = false;
        // Signatures are computed over exact bytes: normalizing anything here
        // would invalidate a perfectly good signature.
        $document->resolveExternals = false;
        $document->substituteEntities = false;
        $document->validateOnParse = false;

        try {
            $ok = $document->loadXML($xml, LIBXML_NONET | LIBXML_NOCDATA);
        } catch (Throwable) {
            $ok = false;
        } finally {
            libxml_clear_errors();
            libxml_use_internal_errors($previousErrors);
            libxml_set_external_entity_loader(null);
        }

        if ($ok !== true || ! $document->documentElement instanceof DOMElement) {
            throw new XmlSecurityException('document rejected: not well-formed XML');
        }

        // Belt and braces: even if the byte gate were ever bypassed, a parsed
        // doctype or entity declaration ends the request here.
        if ($document->doctype !== null) {
            throw new XmlSecurityException('document rejected: DOCTYPE is not allowed');
        }

        foreach ($document->childNodes as $child) {
            if ($child->nodeType === XML_DOCUMENT_TYPE_NODE || $child->nodeType === XML_ENTITY_DECL_NODE) {
                throw new XmlSecurityException('document rejected: DOCTYPE is not allowed');
            }
        }

        return $document;
    }

    /** An XPath bound to the SAML/XMLDSig namespaces, prefixes fixed here. */
    public static function xpath(DOMDocument $document): DOMXPath
    {
        $xpath = new DOMXPath($document);
        $xpath->registerNamespace('saml', self::SAML);
        $xpath->registerNamespace('samlp', self::SAMLP);
        $xpath->registerNamespace('ds', self::DS);
        $xpath->registerNamespace('xenc', self::XENC);
        $xpath->registerNamespace('md', self::MD);

        return $xpath;
    }

    /**
     * Direct-child elements of `$parent` with the given local name and
     * namespace. Used everywhere a spec says "child of", because `//` is how
     * signature-wrapping attacks get read.
     *
     * @return list<DOMElement>
     */
    public static function children(DOMNode $parent, string $namespace, string $localName): array
    {
        $out = [];

        foreach ($parent->childNodes as $child) {
            if ($child instanceof DOMElement
                && $child->localName === $localName
                && $child->namespaceURI === $namespace) {
                $out[] = $child;
            }
        }

        return $out;
    }

    /** The single direct child with that name, or null when there is not exactly one. */
    public static function child(DOMNode $parent, string $namespace, string $localName): ?DOMElement
    {
        $found = self::children($parent, $namespace, $localName);

        return count($found) === 1 ? $found[0] : null;
    }

    /** Trimmed text of a direct child element, or null. */
    public static function childText(DOMNode $parent, string $namespace, string $localName): ?string
    {
        $node = self::child($parent, $namespace, $localName);

        if ($node === null) {
            return null;
        }

        $text = trim($node->textContent);

        return $text === '' ? null : $text;
    }

    /** Attribute value, or null when absent/empty (`hasAttribute` matters: "" is a real answer). */
    public static function attribute(DOMElement $element, string $name): ?string
    {
        if (! $element->hasAttribute($name)) {
            return null;
        }

        $value = trim($element->getAttribute($name));

        return $value === '' ? null : $value;
    }
}
