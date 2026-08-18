<?php

namespace App\Services\Auth\Scim;

use Illuminate\Support\Str;

/**
 * Normalizes a SCIM `PatchOp` body into operations a service can act on.
 *
 * PATCH is the operation that actually matters in production: it is how every
 * major IdP deactivates a leaver (`replace active false`) and how it moves
 * people between groups (`add`/`remove` on `members`). It is also the part of
 * RFC 7644 with the most implementation variance, so this normalizer absorbs
 * the three shapes real clients send:
 *
 *   1. `{"op":"replace","path":"active","value":false}`      — Okta, Google
 *   2. `{"op":"replace","value":{"active":false}}`           — Entra ID (no path)
 *   3. `{"op":"remove","path":"members[value eq \"abc\"]"}`  — member removal
 *
 * Shape 3 is the one that needs real parsing: the value the operation targets
 * is inside the PATH, not the body. Everything is lower-cased on the way in
 * (`op` is case-insensitive per the spec) and anything unrecognized raises
 * `invalidSyntax` rather than being silently skipped — a patch we ignore is a
 * leaver who keeps their access.
 */
class ScimPatch
{
    public const SCHEMA = 'urn:ietf:params:scim:api:messages:2.0:PatchOp';

    /**
     * @param  string  $op  add | replace | remove
     * @param  string|null  $path  normalized attribute path, null for a bare value map
     * @param  mixed  $value  the operation's value (already unwrapped for shape 2)
     * @param  string|null  $valueFilter  the `value eq "…"` a `members[…]` path carried
     */
    public function __construct(
        public readonly string $op,
        public readonly ?string $path,
        public readonly mixed $value,
        public readonly ?string $valueFilter = null,
    ) {}

    /**
     * @param  array<string, mixed>  $body
     * @return list<self>
     *
     * @throws ScimException
     */
    public static function parse(array $body): array
    {
        $schemas = array_map(strval(...), (array) ($body['schemas'] ?? []));

        if (! in_array(self::SCHEMA, $schemas, true)) {
            throw ScimException::invalidSyntax('A PATCH body must declare the PatchOp schema.');
        }

        // The spec capitalizes it; some clients do not.
        $operations = $body['Operations'] ?? $body['operations'] ?? null;

        if (! is_array($operations) || $operations === []) {
            throw ScimException::invalidSyntax('A PATCH body must carry at least one operation.');
        }

        $out = [];

        foreach ($operations as $operation) {
            if (! is_array($operation)) {
                throw ScimException::invalidSyntax('Each operation must be an object.');
            }

            $op = Str::lower(trim((string) ($operation['op'] ?? '')));

            if (! in_array($op, ['add', 'replace', 'remove'], true)) {
                throw ScimException::invalidSyntax('Unsupported operation "'.$op.'".');
            }

            $rawPath = trim((string) ($operation['path'] ?? ''));
            $value = $operation['value'] ?? null;

            if ($rawPath === '') {
                // Shape 2 — the value map IS the patch.
                if (! is_array($value)) {
                    throw ScimException::invalidSyntax('A pathless operation must carry an object value.');
                }

                foreach ($value as $attribute => $attributeValue) {
                    $out[] = new self($op, self::normalizePath((string) $attribute), $attributeValue);
                }

                continue;
            }

            [$path, $filter] = self::splitValuePath($rawPath);

            $out[] = new self($op, $path, $value, $filter);
        }

        return $out;
    }

    /**
     * Splits `members[value eq "abc"]` into `members` + `abc`.
     *
     * @return array{0: string, 1: string|null}
     *
     * @throws ScimException
     */
    private static function splitValuePath(string $path): array
    {
        if (! str_contains($path, '[')) {
            return [self::normalizePath($path), null];
        }

        if (preg_match('/^([A-Za-z][\w.:$-]*)\[\s*value\s+eq\s+"([^"]*)"\s*\]$/i', $path, $m) !== 1) {
            throw ScimException::invalidSyntax('Only value paths of the form attr[value eq "…"] are supported.');
        }

        return [self::normalizePath($m[1]), $m[2]];
    }

    /** Drops the schema URN prefix IdPs sometimes qualify a path with. */
    private static function normalizePath(string $path): string
    {
        $path = trim($path);

        // `urn:ietf:params:scim:schemas:core:2.0:User:active` → `active`.
        if (str_contains($path, ':')) {
            $path = Str::afterLast($path, ':');
        }

        return $path;
    }

    /** Case-insensitive path match, tolerating the `name.givenName` sub-attribute form. */
    public function pathIs(string $expected): bool
    {
        return Str::lower((string) $this->path) === Str::lower($expected);
    }

    /** SCIM booleans arrive as real booleans, as "true"/"false" and as "True". */
    public function booleanValue(): bool
    {
        $value = $this->value;

        if (is_bool($value)) {
            return $value;
        }

        if (is_string($value)) {
            return in_array(Str::lower(trim($value)), ['true', '1'], true);
        }

        return (bool) $value;
    }
}
