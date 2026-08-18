<?php

namespace App\Services\DatabaseManager\Transport;

use App\Services\Semantic\Grammars\SnowflakeGrammar;
use RuntimeException;

/**
 * Snowflake identifier CASE, which is the single most expensive thing to get
 * wrong in this connector.
 *
 * Snowflake resolves names the way the SQL standard says and almost no other
 * engine does:
 *
 *   orders      unquoted  → FOLDED TO UPPER CASE → the stored name is ORDERS
 *   "orders"    quoted    → taken VERBATIM       → the stored name is orders
 *
 * So a database created as `create database analytics` is stored as ANALYTICS,
 * and `select * from "analytics".…` fails with "Database 'analytics' does not
 * exist" — one lowercase letter away from a connection that looks broken.
 * Mixed-case names created through a BI tool that quotes everything are the
 * opposite trap: they only ever resolve when quoted.
 *
 * mad-dash therefore does exactly what Snowflake's own parser does, once, at
 * the edge:
 *
 *   {@see stored()}  user input → the name as SNOWFLAKE STORES IT. A bare
 *                    identifier is upper-cased; an input the user wrapped in
 *                    double quotes keeps its case. This is what goes into
 *                    `WHERE table_schema = ?` and into the request's
 *                    database/schema/warehouse/role fields.
 *   {@see quote()}   a stored name → SQL text. ALWAYS double-quoted, because a
 *                    stored name is by definition already the exact one.
 *
 * Everything below the edge (the semantic layer, the schema tree, dataset
 * definitions) only ever sees STORED names — they come from INFORMATION_SCHEMA,
 * which reports what is stored — and {@see SnowflakeGrammar}
 * double-quotes them verbatim. That is why a model built on Snowflake keeps
 * working: no layer ever re-folds a name that was already resolved.
 */
final class SnowflakeIdentifier
{
    /**
     * User input => the name as Snowflake stores it.
     *
     * `"My Schema"` (typed with the quotes) is verbatim; `my_schema` becomes
     * MY_SCHEMA. Inner `""` un-escapes to a single `"`.
     */
    public static function stored(string $input, string $what = 'identifier'): string
    {
        $value = trim($input);

        if ($value === '') {
            throw new RuntimeException("Snowflake: the {$what} is empty.");
        }

        if (str_starts_with($value, '"') && str_ends_with($value, '"') && strlen($value) >= 2) {
            $inner = str_replace('""', '"', substr($value, 1, -1));
            if ($inner === '') {
                throw new RuntimeException("Snowflake: the {$what} is empty.");
            }

            return $inner;
        }

        if (preg_match('/^[A-Za-z_][A-Za-z0-9_$]*$/', $value) !== 1) {
            throw new RuntimeException(
                "Snowflake: invalid {$what} [{$value}] — use letters, digits and underscores, "
                .'or wrap the name in double quotes if it really contains other characters.'
            );
        }

        return strtoupper($value);
    }

    /**
     * A STORED name => SQL text. Always quoted: the name is already exact, and
     * quoting it is the only spelling that cannot be re-folded. `"` is escaped
     * by doubling, which also makes the splice injection-free.
     */
    public static function quote(string $stored): string
    {
        return '"'.str_replace('"', '""', $stored).'"';
    }
}
