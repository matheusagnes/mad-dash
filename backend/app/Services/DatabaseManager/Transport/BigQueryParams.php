<?php

namespace App\Services\DatabaseManager\Transport;

use App\Services\Query\NamedParamBinder;

/**
 * `?` / `:name` markers => BigQuery NAMED query parameters.
 *
 * BigQuery binds values through the `queryParameters` array of the job
 * request; the statement carries `@name` references and the values travel
 * beside it as typed objects:
 *
 *   {"name": "md_p0",
 *    "parameterType":  {"type": "STRING"},
 *    "parameterValue": {"value": "paid"}}
 *
 * Values NEVER touch the SQL text. The only thing spliced in is a marker built
 * from a parameter NAME and its inferred TYPE, both generated here — never
 * taken from user input. This is the BigQuery twin of
 * {@see NamedParamBinder::toClickHouse()}, and it is the LAST place a
 * mad-dash query is touched before it goes on the wire.
 *
 * Both marker shapes are handled in one pass, because both reach the transport:
 *
 *   `?`      everything above the transport is engine-agnostic: user `:name`
 *            placeholders were already normalized to `?` by
 *            NamedParamBinder::bind(), and the Illuminate grammar emits `?`
 *            too. Each one consumes the next positional value and becomes
 *            `@md_p<i>`.
 *   `:name`  statements written directly against the transport (the
 *            introspection SQL) keep their names; the value is looked up by
 *            that name and the marker becomes `@name`.
 *
 * A repeated `:name` yields ONE parameter, sent once — BigQuery resolves each
 * occurrence itself, unlike a positional driver. The `md_p` prefix is a
 * namespace of our own so a generated marker can never shadow a user-declared
 * parameter name.
 *
 * WHY NAMED AND NOT POSITIONAL: BigQuery does support `?` with
 * `parameterMode: POSITIONAL`, but named parameters survive the job history
 * legibly (the console shows `@md_p0 = 'paid'`), let a repeated placeholder
 * bind once, and are the only mode that can express the optional-filter idiom
 * `WHERE (@x IS NULL OR col = @x)` without duplicating the value.
 */
final class BigQueryParams
{
    /**
     * @param  array<array-key, mixed>  $params  positional list and/or name => value
     * @return array{0: string, 1: list<array<string, mixed>>} [sql with @name markers, queryParameters]
     */
    public static function rewrite(string $sql, array $params = [], ?NamedParamBinder $binder = null): array
    {
        $binder ??= new NamedParamBinder;

        /** @var array<string, array<string, mixed>> $out */
        $out = [];
        $next = 0;

        $rewritten = $binder->rewriteMarkers(
            $sql,
            'bigquery',
            function (string $name) use ($params, &$out): string {
                $out[$name] = self::parameter($name, $params[$name] ?? null);

                return '@'.$name;
            },
            function () use ($params, &$out, &$next): string {
                $name = 'md_p'.$next;
                $out[$name] = self::parameter($name, $params[$next] ?? null);
                $next++;

                return '@'.$name;
            },
        );

        return [$rewritten, array_values($out)];
    }

    /**
     * PHP value => one `queryParameters` entry.
     *
     * INT64/FLOAT64 rather than the narrow widths: the value is only ever
     * compared against a column and BigQuery widens the comparison anyway.
     *
     * NULL is the interesting one. BigQuery requires a TYPE even for a null
     * value, and the type it gets decides what `@x IS NULL OR col = @x`
     * compiles to — a STRING null compares fine against a string column and
     * errors against an INT64 one. STRING is chosen because that is the type
     * mad-dash's optional-filter idiom is documented against and because
     * BigQuery coerces a string literal to most column types; a filter over a
     * numeric column with an explicit null is the rare case, and it fails
     * loudly ("No matching signature for operator =") instead of silently
     * matching nothing.
     */
    private static function parameter(string $name, mixed $value): array
    {
        [$type, $encoded] = match (true) {
            $value === null => ['STRING', null],
            is_bool($value) => ['BOOL', $value ? 'true' : 'false'],
            is_int($value) => ['INT64', (string) $value],
            // var_export is locale-independent and round-trip precise;
            // (string) $float would honour precision/locale ini settings and
            // could emit a comma decimal separator.
            is_float($value) => ['FLOAT64', var_export($value, true)],
            default => ['STRING', (string) $value],
        };

        return [
            'name' => $name,
            'parameterType' => ['type' => $type],
            'parameterValue' => ['value' => $encoded],
        ];
    }
}
