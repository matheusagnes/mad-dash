<?php

namespace App\Services\Semantic\Dialects;

/**
 * Per-engine SQL fragment vocabulary for the semantic layer.
 *
 * A Dialect emits only raw SQL TEXT fragments — it never touches values.
 * Every user-provided literal travels as a PDO binding assembled by the
 * callers (ExpressionCompiler / FilterCompiler / SqlBuilder); the only
 * constants a dialect may inline are structural ones it generates itself
 * (the `0` in the divide guard, strftime format strings, interval words).
 *
 * Identifier quoting is NOT handled here: identifiers are wrapped by the
 * headless connection's query grammar (see HeadlessConnectionFactory), so
 * dialects always receive already-quoted/compiled sub-fragments.
 *
 * Fragments may splice `$expr` more than once (e.g. the sqlite week shift
 * repeats the input). Callers that carry bindings inside `$expr` must
 * duplicate them in occurrence order — ExpressionCompiler::spliceThrough()
 * does exactly that; never assume a fragment uses its input only once.
 */
interface Dialect
{
    /** Engine key: 'mysql' | 'pgsql' | 'sqlite' | 'sqlsrv' | 'clickhouse'. */
    public function name(): string;

    /**
     * Truncate a date/datetime expression to the start of the bucket.
     *
     * Contract: ALWAYS returns a DATE value normalized to the bucket start
     * (weeks start on Monday), never a display-formatted string. Chronological
     * ordering and locale formatting are the client's job.
     *
     * When $timezone is given, the expression is first converted from UTC to
     * that zone (see atTimeZone) and only then truncated — so "yesterday" for
     * a São Paulo organization means its own local day, not the UTC one. The
     * conversion happens INSIDE the truncation, which means the input may be
     * spliced several times over; callers duplicate bindings in occurrence
     * order (ExpressionCompiler::spliceThrough).
     *
     * @param  string  $unit  day|week|month|quarter|year
     * @param  string|null  $timezone  IANA identifier, or null for no conversion
     */
    public function dateTrunc(string $expr, string $unit, ?string $timezone = null): string;

    /**
     * NULL-safe division: `l / r` guarded so `r = 0` yields NULL instead of a
     * division error. The returned fragment references $right twice (guard,
     * then divisor) BEFORE and AFTER $left — callers must order bindings
     * accordingly (spliceThrough handles it).
     */
    public function safeDivide(string $left, string $right): string;

    /**
     * LIKE operator keyword. Case-insensitive matching maps to ILIKE on
     * pgsql; mysql/sqlite LIKE is already case-insensitive for ASCII, and
     * sqlsrv resolves it through the column collation.
     */
    public function likeOperator(bool $caseInsensitive): string;

    /**
     * Convert a datetime expression from UTC to $timezone (an IANA
     * identifier), returning a fragment whose calendar parts are the LOCAL
     * ones in that zone.
     *
     * Encoded assumption: stored datetimes are UTC. An organization whose data
     * source stores local time leaves its timezone unset and never reaches
     * here. Engines that cannot convert (sqlite) return $expr untouched — the
     * documented no-op — rather than raising. clickhouse is the opposite
     * extreme: it carries its own tzdata, so the conversion needs no server
     * setup at all.
     *
     * The fragment may reference $expr more than once; callers duplicate
     * bindings in occurrence order (ExpressionCompiler::spliceThrough).
     */
    public function atTimeZone(string $expr, string $timezone): string;

    /**
     * CAST to a semantic type.
     *
     * @param  string  $type  number|text|date
     */
    public function castSql(string $expr, string $type): string;

    /**
     * Extract a calendar part as an integer-valued expression.
     *
     * @param  string  $unit  year|quarter|month|day|hour|minute|second
     */
    public function extractSql(string $unit, string $expr): string;

    /**
     * Calendar difference `a - b` in whole units. Semantics: calendar
     * boundaries crossed (year/month deltas), not elapsed complete periods —
     * identical across engines by construction.
     *
     * @param  string  $unit  day|month|year
     */
    public function dateDiffSql(string $unit, string $a, string $b): string;

    /**
     * String concatenation of two or more fragments. NULL input yields NULL
     * on every engine (mysql CONCAT, `||` on pgsql/sqlite and `+` on sqlsrv
     * all agree — sqlsrv's CONCAT() does NOT, which is why it is not used).
     *
     * @param  list<string>  $parts
     */
    public function concatSql(array $parts): string;

    /**
     * `ROW_NUMBER()` numbered inside each partition — the fan-out dedup
     * primitive (see SqlBuilder / FanoutPlanner): rows sharing a partition
     * are duplicates of the same source row, so `rn = 1` picks exactly one.
     *
     * The row ORDER inside a partition is deliberately unspecified: every
     * row of a partition carries the same value for the aggregated
     * expression, so which one wins cannot change a result. Engines that
     * REQUIRE an ORDER BY inside OVER() (SQL Server) emit a constant one.
     *
     * Window functions exist on every supported engine: PostgreSQL 8.4+,
     * MySQL 8.0+, SQLite 3.25+, SQL Server 2005+, ClickHouse 21.x+.
     *
     * @param  list<string>  $partitionBy  already-compiled fragments (never empty)
     */
    public function rowNumberOver(array $partitionBy): string;
}
