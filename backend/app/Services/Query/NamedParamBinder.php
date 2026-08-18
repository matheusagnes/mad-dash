<?php

namespace App\Services\Query;

/**
 * NamedParamBinder — rewrites `:name` placeholders to positional `?` markers
 * and produces the matching ordered bindings list.
 *
 * Parameter VALUES never touch the SQL string. (The reference implementation's
 * interpolate() concatenated $pdo->quote() output into the SQL — deliberately
 * NOT ported.) The only text this class ever splices in is the single
 * character `?`; values travel separately and are bound by PDO, which makes
 * the binder injection-proof by construction.
 *
 * The walker skips the same literal/comment shapes as SqlGuard::strip() and
 * resolves the same dialect ambiguities in the same direction (no backslash
 * escapes, `--` needs trailing whitespace, non-nesting block comments, `#`
 * is not a comment, $tag$…$tag$ only for engine 'pgsql'), so that:
 *
 *   - `:name` inside a string literal, quoted identifier or comment is left
 *     untouched;
 *   - `::type` (pgsql cast) is never a placeholder: a placeholder colon must
 *     not be preceded by `:` or a word character;
 *   - repeated `:name` occurrences each get their own `?` and their own copy
 *     of the value (drivers with EMULATE_PREPARES off cannot reuse one).
 *
 * A walker misclassification here cannot cause injection — at worst the
 * placeholder/binding counts mismatch and the driver errors out. That is
 * acceptable: SqlGuard::validate() has already vetted the statement, and this
 * class runs strictly after it in the pipeline.
 *
 * Unknown keys in $values are ignored (the save-time validator compares
 * placeholders() against the declared param set); a placeholder with no
 * supplied value binds null, which supports the documented optional-filter
 * idiom `WHERE (:x IS NULL OR col = :x)`.
 *
 * ClickHouse is the exception that proves the rule: it has no positional
 * placeholders at all, so bind() still produces `?` for it (keeping every
 * caller engine-agnostic) and {@see toClickHouse()} performs the final rewrite
 * to native `{name:Type}` parameters inside the HTTP transport. That arm too
 * splices only markers, never values.
 */
final class NamedParamBinder
{
    /**
     * @param  array<string, mixed>  $values  name => value (no leading ':')
     * @return array{0: string, 1: list<mixed>} [sql with `?` markers, ordered bindings]
     */
    public function bind(string $sql, array $values, ?string $engine = null): array
    {
        $bindings = [];

        $rewritten = $this->walk($sql, $engine, function (string $name) use ($values, &$bindings): string {
            $bindings[] = $values[$name] ?? null;

            return '?';
        });

        return [$rewritten, $bindings];
    }

    /**
     * ClickHouse arm — the ONE engine that has no positional placeholders.
     *
     * ClickHouse speaks HTTP and binds values through NATIVE query parameters:
     * the statement carries `{name:Type}` markers and the values ride alongside
     * as `param_<name>=<value>` fields (see ClickHouseHttpTransport). This
     * method performs that rewrite, and it is the LAST place a mad-dash query
     * is touched before it goes on the wire.
     *
     * Both marker shapes are handled in one pass, because both reach the
     * transport:
     *   - `?`      the whole pipeline above the transport is engine-agnostic
     *              and normalizes user `:name` placeholders to `?` (bind()) and
     *              the Illuminate grammar emits `?` too. Each one consumes the
     *              next positional value and becomes `{md_p<i>:Type}`.
     *   - `:name`  statements written directly against the transport (the
     *              introspection SQL) keep their names; the value is looked up
     *              in $params by that name and the marker becomes `{name:Type}`.
     * A repeated `:name` yields the same parameter, sent once — ClickHouse
     * resolves each occurrence itself, unlike a positional driver.
     *
     * Values NEVER touch the SQL text: the only thing spliced in is a marker
     * built from the parameter NAME and its inferred TYPE, both of which are
     * generated here — never taken from user input.
     *
     * @param  array<array-key, mixed>  $params  positional list and/or name => value
     * @return array{0: string, 1: array<string, string>} [sql with {name:Type} markers, name => encoded value]
     */
    public function toClickHouse(string $sql, array $params = []): array
    {
        $out = [];
        $next = 0;

        $rewritten = $this->walk(
            $sql,
            'clickhouse',
            function (string $name) use ($params, &$out): string {
                $value = $params[$name] ?? null;
                $out[$name] = self::clickHouseValue($value);

                return '{'.$name.':'.self::clickHouseType($value).'}';
            },
            function () use ($params, &$out, &$next): string {
                // `md_p` prefix: a namespace of our own so a generated marker
                // can never shadow a user-declared parameter name.
                $name = 'md_p'.$next;
                $value = $params[$next] ?? null;
                $next++;
                $out[$name] = self::clickHouseValue($value);

                return '{'.$name.':'.self::clickHouseType($value).'}';
            },
        );

        return [$rewritten, $out];
    }

    /**
     * PHP value => ClickHouse parameter type.
     *
     * Int64/Float64 rather than the narrow widths: the value is only ever
     * compared against a column, and ClickHouse widens the comparison anyway.
     * bool maps to UInt8 because ClickHouse's Bool IS a UInt8 alias, and UInt8
     * is accepted by servers older than the Bool type name.
     *
     * NULL is the interesting one: it becomes `Nullable(String)`, whose text
     * format spells NULL as `\N`. That is what makes the documented optional
     * filter idiom — `WHERE (:x IS NULL OR col = :x)` — behave on ClickHouse
     * exactly as it does on the PDO engines.
     */
    public static function clickHouseType(mixed $value): string
    {
        return match (true) {
            $value === null => 'Nullable(String)',
            is_bool($value) => 'UInt8',
            is_int($value) => 'Int64',
            is_float($value) => 'Float64',
            default => 'String',
        };
    }

    /**
     * PHP value => the text ClickHouse parses back with that type.
     *
     * Floats go through var_export(), which is locale-independent and
     * round-trip precise — `(string) $float` would honour precision/locale ini
     * settings and could emit a comma decimal separator.
     */
    public static function clickHouseValue(mixed $value): string
    {
        return match (true) {
            $value === null => '\\N', // TSV spelling of NULL, for Nullable(T)
            is_bool($value) => $value ? '1' : '0',
            is_float($value) => var_export($value, true),
            default => (string) $value,
        };
    }

    /**
     * The walker, exposed for the OTHER non-PDO transports.
     *
     * BigQuery is a second engine with no positional placeholders: its markers
     * are `@name` and the values ride in the request's `queryParameters` array.
     * The rewrite is engine-specific enough to belong in the transport
     * (parameter TYPES are a BigQuery vocabulary, not a mad-dash one), but the
     * literal/comment walking is exactly the same problem {@see toClickHouse()}
     * solves — and duplicating a scanner whose whole point is agreeing with
     * SqlGuard::strip() byte for byte would be a bug factory.
     *
     * So: the callbacks decide what a marker BECOMES, this class keeps owning
     * where a marker IS. The contract is unchanged — only markers are ever
     * spliced, never values.
     *
     * @param  callable(string): string  $onParam  receives a bare `:name`, returns its replacement
     * @param  (callable(): string)|null  $onMarker  called per positional `?`; null leaves it alone
     */
    public function rewriteMarkers(string $sql, ?string $engine, callable $onParam, ?callable $onMarker = null): string
    {
        return $this->walk($sql, $engine, $onParam, $onMarker);
    }

    /**
     * Distinct placeholder names, in order of first occurrence. Used by
     * save-time validation (spec.params must cover exactly this set).
     *
     * @return list<string>
     */
    public function placeholders(string $sql, ?string $engine = null): array
    {
        $seen = [];

        $this->walk($sql, $engine, function (string $name) use (&$seen): string {
            $seen[$name] = true;

            return ':'.$name; // leave the SQL untouched; we only collect
        });

        return array_keys($seen);
    }

    /**
     * Walk the SQL copying literals/comments verbatim; call $onParam for every
     * `:name` found in code position and splice in its return value.
     *
     * @param  callable(string): string  $onParam  receives the bare name, returns the replacement text
     * @param  callable(): string|null  $onMarker  called for every positional `?` in code
     *                                             position (clickhouse rewrite only);
     *                                             null leaves `?` untouched
     */
    private function walk(string $sql, ?string $engine, callable $onParam, ?callable $onMarker = null): string
    {
        $out = '';
        $len = strlen($sql);
        $dollarQuotes = $engine === 'pgsql';
        $brackets = $engine === 'sqlsrv';
        $i = 0;

        while ($i < $len) {
            $c = $sql[$i];

            // 'string' / "string or identifier" / `identifier` — copied
            // verbatim, doubled-quote escaping only. An unterminated literal
            // swallows the rest of the string; the guard rejects those before
            // we ever run, so no special handling here.
            if ($c === "'" || $c === '"' || $c === '`') {
                $j = $i + 1;
                while ($j < $len) {
                    if ($sql[$j] === $c) {
                        if ($j + 1 < $len && $sql[$j + 1] === $c) {
                            $j += 2;

                            continue;
                        }
                        break;
                    }
                    $j++;
                }
                $j = min($j + 1, $len); // include the closing quote (or stop at EOF)
                $out .= substr($sql, $i, $j - $i);
                $i = $j;

                continue;
            }

            // -- line comment (whitespace/EOF must follow, matching SqlGuard).
            if ($c === '-' && ($sql[$i + 1] ?? null) === '-'
                && in_array($sql[$i + 2] ?? null, [null, ' ', "\t", "\r", "\n"], true)) {
                $j = strpos($sql, "\n", $i);
                $j = $j === false ? $len : $j;
                $out .= substr($sql, $i, $j - $i);
                $i = $j;

                continue;
            }

            // /* block comment */ — copied verbatim, non-nesting.
            if ($c === '/' && ($sql[$i + 1] ?? null) === '*') {
                $end = strpos($sql, '*/', $i + 2);
                $j = $end === false ? $len : $end + 2;
                $out .= substr($sql, $i, $j - $i);
                $i = $j;

                continue;
            }

            // [identifier] (sqlsrv only) — copied verbatim, `]` doubles. A
            // colon inside a bracketed name is part of the name, never a
            // placeholder (mirrors SqlGuard::strip).
            if ($brackets && $c === '[') {
                $j = $i + 1;
                while ($j < $len) {
                    if ($sql[$j] === ']') {
                        if (($sql[$j + 1] ?? null) === ']') {
                            $j += 2;

                            continue;
                        }
                        break;
                    }
                    $j++;
                }
                $j = min($j + 1, $len); // include the closing bracket (or stop at EOF)
                $out .= substr($sql, $i, $j - $i);
                $i = $j;

                continue;
            }

            // $tag$ … $tag$ (pgsql only) — copied verbatim.
            if ($dollarQuotes && $c === '$'
                && ($i === 0 || ! preg_match('/[\w$]/', $sql[$i - 1]))
                && preg_match('/^\$([A-Za-z_][A-Za-z0-9_]*)?\$/', substr($sql, $i), $m)) {
                $tag = $m[0];
                $close = strpos($sql, $tag, $i + strlen($tag));
                $j = $close === false ? $len : $close + strlen($tag);
                $out .= substr($sql, $i, $j - $i);
                $i = $j;

                continue;
            }

            // :name placeholder — the colon must not follow ':' (pgsql cast
            // `expr::type`) or a word character (mid-identifier colon).
            if ($c === ':'
                && ($i === 0 || ! preg_match('/[:\w]/', $sql[$i - 1]))
                && preg_match('/^:([A-Za-z_][A-Za-z0-9_]*)/', substr($sql, $i), $m)) {
                $out .= $onParam($m[1]);
                $i += strlen($m[0]);

                continue;
            }

            // ? positional marker — only rewritten when a handler is given.
            // Literals and comments were already copied above, so a `?` seen
            // here is always a driver placeholder.
            if ($c === '?' && $onMarker !== null) {
                $out .= $onMarker();
                $i++;

                continue;
            }

            $out .= $c;
            $i++;
        }

        return $out;
    }
}
