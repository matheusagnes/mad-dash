<?php

namespace App\Services\DatabaseManager;

use App\Services\Query\SqlGuard;
use RuntimeException;

/**
 * Fail-closed read-only belt for the cloud warehouses (BigQuery, Snowflake).
 *
 * WHY A SEPARATE GUARD EXISTS FOR THESE TWO ENGINES
 * -------------------------------------------------
 * Every other connector has a SERVER-SIDE switch that makes a write physically
 * impossible, and the transports set it:
 *
 *   mysql/pgsql   `SET TRANSACTION READ ONLY` (PdoTransport::prime)
 *   sqlite        `PRAGMA query_only`
 *   clickhouse    `readonly=1` on the request URL
 *
 * BigQuery and Snowflake have NO equivalent. There is no read-only session, no
 * read-only job flag, no per-statement switch: if the credentials may write,
 * a statement that writes will write. That leaves exactly two fences, and both
 * are mandatory:
 *
 *   1. THE WAREHOUSE-SIDE ROLE — the real one. The service account must hold
 *      only `roles/bigquery.dataViewer` + `roles/bigquery.jobUser`; the
 *      Snowflake role must hold only USAGE + SELECT. See docs/connectors.md.
 *   2. THIS GUARD — the statement-shape rule, applied to EVERY statement,
 *      including the ones mad-dash generates itself.
 *
 * Because fence 1 lives outside the product and cannot be verified from here,
 * fence 2 is NOT optional and NOT tied to the connection's `read_only` flag.
 * On the PDO engines that flag decides whether to ask the server for a
 * read-only session; here there is no server switch to ask for, so turning the
 * flag off would silently mean "no protection at all". It therefore has no
 * effect on this guard — the belt is always on.
 *
 * ── The rules, and why each one is here ───────────────────────────────────
 * The statement is first stripped of literals, quoted identifiers and comments
 * by {@see SqlGuard::strip()} (reused, not re-implemented: it is the same
 * fail-closed walker the user-SQL path already trusts, and it THROWS on an
 * unterminated literal instead of guessing). Then:
 *
 *   ; anywhere        Both engines accept several statements in one request:
 *                     BigQuery runs multi-statement SCRIPTS, and Snowflake
 *                     unlocks them with MULTI_STATEMENT_COUNT. `SELECT 1;
 *                     DROP TABLE t` must never reach either.
 *   first keyword     Must be SELECT or WITH. This alone makes every
 *                     statement-leading verb unreachable — BigQuery's
 *                     `EXPORT DATA` (writes files to GCS), `CREATE`, `LOAD`,
 *                     `CALL`, `EXECUTE IMMEDIATE`, `BEGIN`, and Snowflake's
 *                     `COPY INTO <location>` (unloads a table to a stage),
 *                     `PUT`, `GET`, `REMOVE`, `USE`, `ALTER SESSION`.
 *   deny-list         Verbs that remain reachable INSIDE a statement: a
 *                     data-modifying CTE (`WITH x AS (INSERT …)`) and the DDL
 *                     verbs. Kept to whole words, so `created_at`,
 *                     `update_count` and `deleted_by` are unaffected.
 *
 * A quoted identifier that happens to be a keyword (`` `delete` ``, "MERGE")
 * is stripped before the scan, so schemas that use such names still work —
 * and every identifier mad-dash generates is quoted by the grammar.
 */
final class WarehouseReadGuard
{
    /**
     * Verbs that can still appear mid-statement. Leading verbs are NOT listed:
     * the SELECT/WITH rule already makes them unreachable, and bare-word
     * denying them would break legitimate column names for no added safety
     * (the same reasoning SqlGuard documents for `copy`/`merge`/`lock`).
     */
    private const DENY_WORDS = [
        // data-modifying CTE bodies
        'insert', 'update', 'delete', 'merge',
        // DDL / DCL
        'create', 'drop', 'alter', 'truncate', 'grant', 'revoke',
        // BigQuery writes results OUT of the warehouse with these
        'export',
        // Snowflake unloads a result set to a stage with these
        'unload',
    ];

    /**
     * @param  string  $engine  'bigquery' | 'snowflake' — only used to shape the
     *                          error message and the literal walker
     *
     * @throws RuntimeException when the statement is not a single read
     */
    public static function assertRead(string $engine, string $sql): void
    {
        $label = $engine === 'bigquery' ? 'BigQuery' : 'Snowflake';

        // strip() throws on unterminated literals/comments — fail-closed, and
        // exactly what we want before scanning for keywords.
        $scan = (new SqlGuard)->strip($sql, $engine);

        // One trailing `;` is tolerated (mad-dash strips it before execution
        // anyway); anything else means more than one statement.
        $scan = rtrim($scan);
        if (str_ends_with($scan, ';')) {
            $scan = rtrim(substr($scan, 0, -1));
        }

        if (trim($scan) === '') {
            self::refuse($label, 'the statement contains no executable code');
        }

        if (str_contains($scan, ';')) {
            self::refuse($label, 'only a single statement may be sent (multi-statement scripts are refused)');
        }

        if (preg_match('/^\s*(select|with)\b/i', $scan) !== 1) {
            self::refuse($label, 'only SELECT (or WITH … SELECT) statements are allowed');
        }

        foreach (self::DENY_WORDS as $word) {
            if (preg_match('/\b'.$word.'\b/i', $scan) === 1) {
                self::refuse($label, "the keyword \"{$word}\" is not allowed");
            }
        }
    }

    private static function refuse(string $label, string $reason): never
    {
        // "read-only" is in the text on purpose: QueryErrorTranslator's
        // permission hint keys off it, so the studio shows the same
        // "permission denied" shape it shows for a server-side refusal.
        throw new RuntimeException(
            $label.' connections are read-only: '.$reason.'.'
        );
    }
}
