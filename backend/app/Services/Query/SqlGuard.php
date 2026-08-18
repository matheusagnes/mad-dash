<?php

namespace App\Services\Query;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;

/**
 * SqlGuard — fail-closed validator for user-authored SQL (widget "sql" kind,
 * ad-hoc datasource queries). It never executes anything; it only decides
 * whether a string is an acceptable single read-only SELECT.
 *
 * Pipeline position: validate() runs before NamedParamBinder / ResultLimiter,
 * and the query then executes on a hardened read-only session
 * (PdoTransport::prime()). The guard is the first fence, not the only one.
 *
 * DESIGN INVARIANT (everything below follows from it):
 *
 *   The stripper must NEVER classify as literal/comment any byte that some
 *   supported engine (MySQL/MariaDB, PostgreSQL, SQLite) might execute as
 *   code. Erring the other way — scanning literal content as code — can only
 *   produce false REJECTS, which is the failure mode we accept.
 *
 * The guard usually does not know which engine will run the SQL, so each
 * dialect divergence is resolved in the fail-closed direction:
 *
 *   - String escapes: only doubled quotes ('' "" ``) are honored. Backslash
 *     escapes (MySQL) are NOT: honoring them would let text that PostgreSQL
 *     executes as code hide inside what we would consider a literal
 *     ('\'; DROP TABLE x --'). Ignoring them merely closes MySQL literals
 *     early, so literal content gets scanned as code → false reject at worst.
 *   - `--` starts a comment only when followed by whitespace or end of input.
 *     In MySQL `--1` is arithmetic, not a comment; stripping to EOL there
 *     would hide a real `;DROP` from the single-statement check.
 *   - Block comments do not nest. PostgreSQL nests them, MySQL does not;
 *     honoring nesting would let `/* /* * / ; DROP … * /` slip past on MySQL.
 *   - `/*!` versioned comments are REJECTED outright: MySQL executes their
 *     content, so neither stripping nor keeping them is faithful to every
 *     engine at once.
 *   - `#` is NOT treated as a comment: it is an operator in PostgreSQL, and
 *     stripping to EOL could hide a real `; DROP` there. MySQL `#` comment
 *     content gets scanned instead (false reject at worst).
 *   - $tag$…$tag$ dollar-quoted literals are stripped ONLY when the caller
 *     passes engine 'pgsql'. `$$` is a legal identifier in MySQL, so
 *     unconditional stripping would hide real MySQL code inside a fake
 *     "literal". With no engine hint the dollars are scanned as plain text
 *     (worst case: a pgsql $$…$$ body containing `;` is falsely rejected).
 *   - Unterminated literals / block comments are rejected, never tolerated.
 *
 * KEYWORD CONTEXT — why columns named `into`, `copy`, `merge`, `lock`, `call`
 * PASS (the reference guard's known false positives):
 *
 *   After stripping we require exactly ONE statement whose first keyword is
 *   SELECT or WITH. Verbs that can ONLY open a statement (COPY, MERGE, LOCK,
 *   CALL, PRAGMA, DO, HANDLER, SHUTDOWN, EXEC, …) are therefore already
 *   unreachable in any dangerous position — mid-query they can only be
 *   identifiers, so bare-word denying them buys no safety and breaks
 *   legitimate schemas. They are checked once, in leading position only
 *   (LEADING_DENY — technically shadowed by the SELECT/WITH rule, kept for a
 *   clearer error message and belt-and-braces).
 *
 *   The bare-word denylist (DENY_WORDS) is reserved for tokens dangerous in
 *   ANY position: DML verbs PostgreSQL accepts inside a CTE (INSERT/UPDATE/
 *   DELETE — MERGE-in-CTE is covered by the dedicated pattern) and
 *   server-side functions (sleep, benchmark, load_file, pg_read_file, …).
 *
 *   `INTO` is denied only in its `INTO OUTFILE|DUMPFILE` form. The residual
 *   `SELECT … INTO new_table` (pgsql) / `SELECT … INTO @var` (mysql) shapes
 *   are neutralized by the read-only session the transport primes — denying
 *   the bare word would reject every column named `into`.
 *
 * Accepted trade-offs (documented, deliberate):
 *   - `replace` stays word-denied per spec, so the REPLACE() string function
 *     is falsely rejected. Fail-closed beats fail-open.
 *   - `(SELECT 1) UNION (SELECT 2)` — leading parenthesis — is rejected by
 *     the first-keyword rule; users can drop the outer parens.
 */
final class SqlGuard
{
    /**
     * Tokens forbidden ANYWHERE (as whole words) in the stripped SQL.
     * See class docblock for why leading-only verbs are NOT in this list.
     */
    private const DENY_WORDS = [
        // DML/DDL/DCL verbs (insert/update/delete also matter mid-query via pgsql CTEs)
        'insert', 'update', 'delete', 'drop', 'alter', 'truncate', 'create',
        'grant', 'revoke', 'replace', 'attach', 'detach', 'vacuum', 'reindex',
        // server-side file / timing / remote-execution functions
        'load_file', 'pg_read_file', 'pg_read_binary_file',
        'pg_sleep', 'pg_sleep_for', 'pg_sleep_until',
        'benchmark', 'sleep', 'dblink',
    ];

    /**
     * Verbs that only have meaning at statement start. Already unreachable
     * mid-query thanks to the single-statement + SELECT/WITH rules; checked in
     * leading position for a precise error message.
     */
    private const LEADING_DENY = [
        'copy', 'merge', 'lock', 'call', 'pragma', 'do', 'handler',
        'shutdown', 'exec', 'execute', 'load', 'set',
    ];

    /** MySQL file-write forms of SELECT … INTO. */
    private const INTO_FILE_PATTERN = '/\binto\s+(outfile|dumpfile)\b/i';

    /** PostgreSQL data-modifying CTE: WITH x AS (INSERT|UPDATE|DELETE|MERGE …). */
    private const DML_CTE_PATTERN = '/\bwith\b[\s\S]*?\bas\s*\(\s*(insert|update|delete|merge)\b/i';

    /**
     * ClickHouse `… FORMAT <Name>` trailer. mad-dash pins the response format
     * through the URL (`default_format=JSONCompact`) because the transport
     * parses that envelope; a FORMAT clause in the statement OVERRIDES the URL
     * and would hand back CSV/TSV/Native bytes the parser cannot read — or,
     * with `FORMAT Null`, silently drop every row. Only the trailing position
     * is checked because that is the only place ClickHouse accepts it.
     */
    private const FORMAT_CLAUSE_PATTERN = '/\bformat\s+([A-Za-z][A-Za-z0-9_]*)\s*$/i';

    /**
     * Validate user SQL; throws ApiException(sql.forbidden, 422) on any rule
     * violation. $engine ('mysql'|'pgsql'|'sqlite'|'sqlsrv'|'clickhouse'|null)
     * only widens literal recognition where it is safe to do so
     * (dollar-quoting on pgsql, [bracket] identifiers on sqlsrv) and adds the
     * one rule that exists on a single engine (the clickhouse FORMAT trailer).
     */
    public function validate(string $sql, ?string $engine = null): void
    {
        if (trim($sql) === '') {
            $this->fail('empty', 'SQL statement is empty.');
        }

        $scan = $this->strip($sql, $engine);

        // Tolerate exactly one trailing ';' (comments were stripped already,
        // so "SELECT 1; -- done" also lands here as "SELECT 1;").
        $scan = rtrim($scan);
        if (str_ends_with($scan, ';')) {
            $scan = rtrim(substr($scan, 0, -1));
        }

        if (trim($scan) === '') {
            $this->fail('empty', 'SQL statement contains no executable code.');
        }

        if (str_contains($scan, ';')) {
            $this->fail('multiple_statements', 'Only a single SQL statement is allowed.');
        }

        if (preg_match('/^\s*('.implode('|', self::LEADING_DENY).')\b/i', $scan, $m)) {
            $this->fail('forbidden_keyword', "Statement \"{$m[1]}\" is not allowed.", ['keyword' => strtolower($m[1])]);
        }

        if (! preg_match('/^\s*(select|with)\b/i', $scan)) {
            $this->fail('not_select', 'Only SELECT (or WITH … SELECT) queries are allowed.');
        }

        if (preg_match(self::DML_CTE_PATTERN, $scan, $m)) {
            $this->fail('dml_in_cte', "Data-modifying CTE (\"{$m[1]}\") is not allowed.", ['keyword' => strtolower($m[1])]);
        }

        foreach (self::DENY_WORDS as $word) {
            $this->assertKeywordAllowed($scan, $word);
        }

        if (preg_match(self::INTO_FILE_PATTERN, $scan, $m)) {
            $this->fail('forbidden_pattern', "\"INTO {$m[1]}\" is not allowed.", ['keyword' => 'into '.strtolower($m[1])]);
        }

        // clickhouse ONLY: `FORMAT x` is ordinary-identifier text everywhere
        // else, so denying it unconditionally would reject `ORDER BY format`
        // on four engines to protect one. A ClickHouse user who really has a
        // column called `format` in trailing position quotes it (`format`) —
        // the stripper removes quoted identifiers before this scan runs.
        if ($engine === 'clickhouse' && preg_match(self::FORMAT_CLAUSE_PATTERN, $scan, $m)) {
            $this->fail(
                'forbidden_pattern',
                "\"FORMAT {$m[1]}\" is not allowed; the response format is fixed by mad-dash.",
                ['keyword' => 'format'],
            );
        }
    }

    /**
     * Throws when $keyword appears as a standalone word in $strippedSql.
     * Expects text that already went through strip() — raw SQL would trip on
     * literals/comments. Word boundaries make `sleep_quality` pass while
     * `sleep(10)` fails ('_' is a word character, so \b does the right thing).
     */
    public function assertKeywordAllowed(string $strippedSql, string $keyword): void
    {
        if (preg_match('/\b'.preg_quote($keyword, '/').'\b/i', $strippedSql)) {
            $this->fail('forbidden_keyword', "Keyword \"{$keyword}\" is not allowed.", ['keyword' => $keyword]);
        }
    }

    /**
     * Remove string literals, quoted identifiers and comments so keyword
     * scanning cannot be fooled by (or false-positive on) quoted text.
     * Each removed region becomes a single space to preserve token separation.
     *
     * Public because save-time validators reuse it. Throws (fail-closed) on
     * unterminated literals/comments and on MySQL `/*!` versioned comments.
     */
    public function strip(string $sql, ?string $engine = null): string
    {
        $out = '';
        $len = strlen($sql);
        $dollarQuotes = $engine === 'pgsql';
        $brackets = $engine === 'sqlsrv';
        $i = 0;

        while ($i < $len) {
            $c = $sql[$i];

            // 'string' / "string or identifier" / `identifier` — doubled-quote
            // escaping only; backslash is an ordinary character (see docblock).
            if ($c === "'" || $c === '"' || $c === '`') {
                $i++;
                $closed = false;
                while ($i < $len) {
                    if ($sql[$i] === $c) {
                        if ($i + 1 < $len && $sql[$i + 1] === $c) {
                            $i += 2; // doubled quote inside the literal

                            continue;
                        }
                        $closed = true;
                        $i++;
                        break;
                    }
                    $i++;
                }
                if (! $closed) {
                    $this->fail('unterminated_literal', 'Unterminated string literal or quoted identifier.');
                }
                $out .= ' ';

                continue;
            }

            // -- line comment, only when followed by whitespace or EOF (MySQL
            // parses `--1` as arithmetic — see docblock).
            if ($c === '-' && ($sql[$i + 1] ?? null) === '-'
                && in_array($sql[$i + 2] ?? null, [null, ' ', "\t", "\r", "\n"], true)) {
                while ($i < $len && $sql[$i] !== "\n") {
                    $i++;
                }
                $out .= ' '; // the \n itself (if any) is copied by the next iteration

                continue;
            }

            // /* block comment */ — non-nesting; /*! rejected (MySQL executes it).
            if ($c === '/' && ($sql[$i + 1] ?? null) === '*') {
                if (($sql[$i + 2] ?? null) === '!') {
                    $this->fail('versioned_comment', 'MySQL versioned comments (/*! … */) are not allowed.');
                }
                $end = strpos($sql, '*/', $i + 2);
                if ($end === false) {
                    $this->fail('unterminated_comment', 'Unterminated block comment.');
                }
                $i = $end + 2;
                $out .= ' ';

                continue;
            }

            // [identifier] (sqlsrv only): a bracketed name is a QUOTED
            // IDENTIFIER, never a string literal, and `]` escapes by doubling.
            // Stripping it keeps `SELECT [grant] FROM t` from tripping the
            // keyword scan. Not universal: '[' is an ordinary character in
            // mysql/pgsql/sqlite.
            if ($brackets && $c === '[') {
                $i++;
                $closed = false;
                while ($i < $len) {
                    if ($sql[$i] === ']') {
                        if (($sql[$i + 1] ?? null) === ']') {
                            $i += 2; // doubled ] inside the identifier

                            continue;
                        }
                        $closed = true;
                        $i++;
                        break;
                    }
                    $i++;
                }
                if (! $closed) {
                    $this->fail('unterminated_literal', 'Unterminated bracketed identifier.');
                }
                $out .= ' ';

                continue;
            }

            // $tag$ … $tag$ (pgsql only; see docblock for why not universal).
            // A '$' directly after an identifier character is part of that
            // identifier, not a quote tag — matches pgsql's own tokenizer.
            if ($dollarQuotes && $c === '$'
                && ($i === 0 || ! preg_match('/[\w$]/', $sql[$i - 1]))
                && preg_match('/^\$([A-Za-z_][A-Za-z0-9_]*)?\$/', substr($sql, $i), $m)) {
                $tag = $m[0];
                $close = strpos($sql, $tag, $i + strlen($tag));
                if ($close === false) {
                    $this->fail('unterminated_literal', 'Unterminated dollar-quoted string.');
                }
                $i = $close + strlen($tag);
                $out .= ' ';

                continue;
            }

            $out .= $c;
            $i++;
        }

        return $out;
    }

    private function fail(string $reason, string $message, array $extra = []): never
    {
        throw new ApiException(
            ErrorCodes::SQL_FORBIDDEN,
            $message,
            422,
            ['reason' => $reason] + $extra,
        );
    }
}
