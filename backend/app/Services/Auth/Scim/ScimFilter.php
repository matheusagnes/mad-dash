<?php

namespace App\Services\Auth\Scim;

use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Relations\Relation;
use Illuminate\Support\Str;

/**
 * The subset of SCIM's filter grammar that identity providers actually send.
 *
 * RFC 7644 §3.4.2.2 defines a full expression language — grouping, `and`/`or`,
 * `not`, complex-attribute filters, value paths. Implementing all of it means
 * shipping a parser and an evaluator with an attack surface, to serve queries
 * no provisioning client emits. What Okta, Entra ID and Google Workspace send
 * on a user sync is, essentially without exception:
 *
 *     filter=userName eq "ana@acme.com"
 *     filter=externalId eq "00u1abc"
 *     filter=displayName eq "BI-Admins"
 *
 * So this parses ONE comparison, over an ALLOWLISTED attribute, with the
 * operators the spec defines for strings. Anything else is answered with
 * `400 invalidFilter` — which is a documented, spec-legal response and tells
 * the IdP admin exactly what happened, instead of a filter we silently
 * mis-evaluate into the wrong result set. That failure mode matters here more
 * than coverage: a filter evaluated wrongly during a deprovisioning sync
 * deactivates the wrong people.
 */
class ScimFilter
{
    /** Operators we implement, all of them string comparisons. */
    private const OPERATORS = ['eq', 'ne', 'co', 'sw', 'ew'];

    public function __construct(
        public readonly string $attribute,
        public readonly string $operator,
        public readonly ?string $value,
    ) {}

    /**
     * @param  array<string, string>  $allowed  SCIM attribute → column expression
     *
     * @throws ScimException
     */
    public static function parse(string $raw, array $allowed): self
    {
        $filter = trim($raw);

        if ($filter === '') {
            throw ScimException::invalidFilter('Empty filter.');
        }

        // `attr pr` — presence. No value, no quotes.
        if (preg_match('/^([A-Za-z][\w.:$-]*)\s+pr$/i', $filter, $m) === 1) {
            return new self(self::assertAllowed($m[1], $allowed), 'pr', null);
        }

        $operators = implode('|', self::OPERATORS);

        // `attr op "value"` — the shape the spec defines for strings.
        if (preg_match('/^([A-Za-z][\w.:$-]*)\s+('.$operators.')\s+"((?:[^"\\\\]|\\\\.)*)"$/i', $filter, $m) === 1) {
            return new self(self::assertAllowed($m[1], $allowed), Str::lower($m[2]), stripcslashes($m[3]));
        }

        // `active eq true` — booleans and numbers are unquoted in SCIM, and
        // `active eq false` is literally how Entra ID asks for the leavers.
        if (preg_match('/^([A-Za-z][\w.:$-]*)\s+('.$operators.')\s+(true|false|-?\d+(?:\.\d+)?)$/i', $filter, $m) === 1) {
            return new self(self::assertAllowed($m[1], $allowed), Str::lower($m[2]), Str::lower($m[3]));
        }

        throw ScimException::invalidFilter(
            'Only a single comparison is supported, e.g. userName eq "user@example.com". '
            .'Grouping, and/or/not and value paths are not implemented.'
        );
    }

    /**
     * Applies the comparison to a query builder over `$column`.
     *
     * `$column` is never caller input — it comes from the allowlist map, which
     * is a constant in each service — and every VALUE is bound. The three LIKE
     * operators escape `%`/`_` and declare `ESCAPE '\'` explicitly (SQLite has
     * no default escape character), so `co "%"` matches a literal percent sign
     * instead of matching everyone. That distinction is not cosmetic: this
     * result set is what a directory uses to decide who still works here.
     */
    public function apply(Builder|Relation $query, string $column): void
    {
        $value = (string) $this->value;
        $like = fn (string $pattern) => $query->whereRaw(
            'LOWER('.$column.') LIKE ? ESCAPE \'\\\'',
            [Str::lower($pattern)],
        );

        match ($this->operator) {
            'eq' => $query->whereRaw('LOWER('.$column.') = ?', [Str::lower($value)]),
            'ne' => $query->whereRaw('LOWER('.$column.') <> ?', [Str::lower($value)]),
            'co' => $like('%'.self::escapeLike($value).'%'),
            'sw' => $like(self::escapeLike($value).'%'),
            'ew' => $like('%'.self::escapeLike($value)),
            'pr' => $query->whereNotNull($column)->where($column, '<>', ''),
            default => throw ScimException::invalidFilter('Unsupported operator.'),
        };
    }

    /**
     * @param  array<string, string>  $allowed
     *
     * @throws ScimException
     */
    private static function assertAllowed(string $attribute, array $allowed): string
    {
        // IdPs send `userName`, `username` and `urn:…:User:userName` for the
        // same thing; normalize before deciding.
        $needle = Str::lower(Str::afterLast($attribute, ':'));

        foreach ($allowed as $name => $_) {
            if (Str::lower($name) === $needle) {
                return $name;
            }
        }

        throw ScimException::invalidFilter('Filtering on "'.$attribute.'" is not supported.');
    }

    private static function escapeLike(string $value): string
    {
        return str_replace(['\\', '%', '_'], ['\\\\', '\%', '\_'], $value);
    }
}
