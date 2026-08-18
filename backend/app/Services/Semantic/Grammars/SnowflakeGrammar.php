<?php

namespace App\Services\Semantic\Grammars;

use App\Services\DatabaseManager\Transport\SnowflakeHttpTransport;
use App\Services\DatabaseManager\Transport\SnowflakeIdentifier;
use Illuminate\Database\Query\Builder;
use Illuminate\Database\Query\Grammars\PostgresGrammar;
use RuntimeException;

/**
 * Snowflake query grammar, derived from the PostgreSQL one.
 *
 * WHY PostgreSQL and not MySQL: Snowflake's dialect is the standard-SQL one
 * where it matters to the semantic layer — DOUBLE-QUOTED identifiers,
 * `LIMIT n [OFFSET m]`, ILIKE for case-insensitive matching, the same
 * SELECT / JOIN … ON / GROUP BY / HAVING / ORDER BY clause order — so
 * inheriting gets all of that for free and only a handful of pgsql-isms have
 * to be undone.
 *
 * ── IDENTIFIER CASE: the thing to get right ───────────────────────────────
 * Snowflake folds UNQUOTED identifiers to upper case and takes QUOTED ones
 * verbatim, so `"orders"` and `ORDERS` are two different tables. This grammar
 * quotes every identifier (inherited from the pgsql grammar) and NEVER folds
 * one, which is correct precisely because every name it receives is already
 * the STORED name:
 *
 *   table/column names   come from INFORMATION_SCHEMA, which reports what is
 *                        stored — so `ORDERS`, `TOTAL`, or `myTable` for an
 *                        object somebody created quoted.
 *   database/schema/…    resolved once, at the edge, by
 *                        {@see SnowflakeIdentifier::stored()}.
 *
 * Folding here as well would break the second case and re-break the first, so
 * the rule is: fold at the edge, quote verbatim everywhere below it.
 *
 * What is overridden and why:
 *
 *   compileLock      `for update` / `for share` do not exist — Snowflake has no
 *                    row locks and mad-dash never locks anyway (read-only
 *                    product), so this compiles away.
 *   compileRandom    pgsql's `RANDOM()` exists; the seeded form differs
 *                    (Snowflake's RANDOM(seed) takes an INTEGER), so a numeric
 *                    seed is passed through and anything else dropped.
 *   $operators       the pgsql operator list is full of PostgreSQL-only
 *                    operators (`@>`, `?|`, `#-`, `is distinct from` …) that
 *                    Snowflake would reject; the list is emptied so only the
 *                    standard comparison set the builder validates itself
 *                    remains reachable.
 *   wrapJsonSelector pgsql's `column->path` sugar compiles to `->>`, which
 *                    Snowflake does not have (it has `:path` and GET_PATH with
 *                    different semantics). Refused loudly instead of emitting
 *                    SQL the server would reject with a confusing message.
 *
 * NOT overridden on purpose: parameter markers stay `?`. That IS Snowflake's
 * native binding syntax for the SQL API — the values ride in an ordinal
 * `bindings` map — so the statement travels to
 * {@see SnowflakeHttpTransport}
 * completely unchanged.
 */
class SnowflakeGrammar extends PostgresGrammar
{
    /** See the class docblock: the pgsql-only operators are not Snowflake's. */
    protected $operators = [
        '=', '<', '>', '<=', '>=', '<>', '!=',
        'like', 'not like', 'ilike', 'not ilike', 'between',
        'rlike', 'not rlike', 'regexp', 'not regexp',
    ];

    /** {@inheritDoc} */
    protected function compileLock(Builder $query, $value)
    {
        return '';
    }

    /** {@inheritDoc} */
    public function compileRandom($seed)
    {
        // RANDOM() takes an optional INTEGER seed; a non-numeric one would be
        // a syntax error, so it is dropped rather than passed through.
        return is_numeric($seed) ? 'random('.(int) $seed.')' : 'random()';
    }

    /** {@inheritDoc} */
    protected function wrapJsonSelector($value)
    {
        throw new RuntimeException('Snowflake does not support the `column->path` JSON selector.');
    }
}
