<?php

namespace Tests\Unit\Query;

use App\Exceptions\ApiException;
use App\Services\Query\SqlGuard;
use App\Support\ErrorCodes;
use PHPUnit\Framework\TestCase;

class SqlGuardTest extends TestCase
{
    private SqlGuard $guard;

    protected function setUp(): void
    {
        $this->guard = new SqlGuard;
    }

    private function assertAccepted(string $sql, ?string $engine = null): void
    {
        $this->guard->validate($sql, $engine);
        $this->addToAssertionCount(1); // no exception = pass
    }

    private function assertRejected(string $sql, ?string $reason = null, ?string $engine = null): void
    {
        try {
            $this->guard->validate($sql, $engine);
        } catch (ApiException $e) {
            $this->assertSame(ErrorCodes::SQL_FORBIDDEN, $e->errorCode);
            $this->assertSame(422, $e->status);
            $this->assertArrayHasKey('reason', $e->details);
            if ($reason !== null) {
                $this->assertSame($reason, $e->details['reason']);
            }

            return;
        }

        $this->fail("Expected SQL to be rejected: {$sql}");
    }

    // ─── accepts ────────────────────────────────────────────────────────────

    public function test_accepts_plain_select(): void
    {
        $this->assertAccepted('SELECT id, name FROM users WHERE active = 1 ORDER BY name');
    }

    public function test_accepts_with_cte_select(): void
    {
        $this->assertAccepted('WITH recent AS (SELECT * FROM orders WHERE created_at > :since) SELECT country, COUNT(*) FROM recent GROUP BY country');
    }

    public function test_accepts_single_trailing_semicolon(): void
    {
        $this->assertAccepted('SELECT * FROM t;');
        $this->assertAccepted("SELECT * FROM t ;\n");
        $this->assertAccepted('SELECT * FROM t; -- done');
    }

    public function test_accepts_unicode(): void
    {
        $this->assertAccepted("SELECT nome AS \"país\", 'ação' AS situação FROM município");
    }

    public function test_accepts_columns_named_like_leading_only_statement_verbs(): void
    {
        // The reference guard's false positives: these verbs only matter at
        // statement start, so as identifiers they must pass.
        $this->assertAccepted('SELECT into, copy, merge, lock, call FROM t');
        $this->assertAccepted('SELECT t.copy, t.merge FROM t WHERE t.lock = 1 ORDER BY t.call');
        $this->assertAccepted('SELECT "into", `copy` FROM t');
    }

    public function test_accepts_subqueries(): void
    {
        $this->assertAccepted('SELECT * FROM (SELECT id FROM t) s WHERE s.id IN (SELECT id FROM u)');
    }

    public function test_accepts_string_literal_containing_drop_statement(): void
    {
        $this->assertAccepted("SELECT 'please DROP TABLE users; thanks' AS note FROM t");
    }

    public function test_accepts_comment_containing_update(): void
    {
        $this->assertAccepted("SELECT a FROM t -- update this filter later\nWHERE a > 0");
        $this->assertAccepted('SELECT a /* update: reviewed 2026 */ FROM t');
    }

    public function test_accepts_doubled_quote_escape_hiding_semicolon(): void
    {
        $this->assertAccepted("SELECT 'it''s fine; really' FROM t");
    }

    public function test_accepts_pgsql_cast_syntax(): void
    {
        $this->assertAccepted('SELECT total::numeric, created_at::date FROM orders');
    }

    public function test_word_boundary_spares_identifiers_containing_denied_words(): void
    {
        $this->assertAccepted('SELECT sleep_quality, last_update_at FROM health_logs');
    }

    public function test_accepts_dollar_quoted_literal_when_engine_is_pgsql(): void
    {
        $this->assertAccepted("SELECT \$\$don't; DROP TABLE x\$\$ AS s FROM t", 'pgsql');
        $this->assertAccepted('SELECT $q$a;b$q$ FROM t', 'pgsql');
    }

    public function test_dollar_quotes_are_not_literals_without_engine_hint(): void
    {
        // $$ is a legal MySQL identifier, so without the pgsql hint the body
        // is scanned as code — the embedded ';' fails closed.
        $this->assertRejected('SELECT $q$a;b$q$ FROM t', 'multiple_statements');
    }

    // ─── rejects ────────────────────────────────────────────────────────────

    public function test_rejects_two_statements(): void
    {
        $this->assertRejected('SELECT 1; SELECT 2', 'multiple_statements');
    }

    public function test_rejects_piggybacked_drop_after_select(): void
    {
        $this->assertRejected('SELECT * FROM t;DROP TABLE t', 'multiple_statements');
    }

    public function test_rejects_dml_and_ddl_statements(): void
    {
        $this->assertRejected('INSERT INTO t VALUES (1)', 'not_select');
        $this->assertRejected('UPDATE t SET a = 1', 'not_select');
        $this->assertRejected('DELETE FROM t', 'not_select');
        $this->assertRejected('DROP TABLE t', 'not_select');
        $this->assertRejected('ALTER TABLE t ADD c int', 'not_select');
        $this->assertRejected('TRUNCATE t', 'not_select');
        $this->assertRejected('CREATE TABLE x (a int)', 'not_select');
        $this->assertRejected('GRANT ALL ON t TO u', 'not_select');
    }

    public function test_rejects_dml_words_in_any_position(): void
    {
        // insert/update/delete are dangerous mid-query too (pgsql CTEs), so
        // unlike the leading-only verbs they are denied everywhere.
        $this->assertRejected('SELECT update FROM t', 'forbidden_keyword');
        $this->assertRejected('SELECT * FROM t WHERE x = delete', 'forbidden_keyword');
    }

    public function test_rejects_leading_only_verbs_at_statement_start(): void
    {
        $this->assertRejected("COPY t TO '/tmp/f'", 'forbidden_keyword');
        $this->assertRejected('CALL some_proc()', 'forbidden_keyword');
        $this->assertRejected('LOCK TABLES t WRITE', 'forbidden_keyword');
        $this->assertRejected('MERGE INTO a USING b ON a.id = b.id WHEN MATCHED THEN DELETE', 'forbidden_keyword');
        $this->assertRejected('PRAGMA writable_schema = 1', 'forbidden_keyword');
    }

    public function test_rejects_pgsql_data_modifying_cte(): void
    {
        $this->assertRejected('WITH x AS (DELETE FROM t RETURNING id) SELECT * FROM x');
        $this->assertRejected('WITH m AS (MERGE INTO a USING b ON a.id = b.id RETURNING *) SELECT * FROM m', 'dml_in_cte');
    }

    public function test_rejects_into_outfile_and_dumpfile(): void
    {
        $this->assertRejected("SELECT * FROM users INTO OUTFILE '/tmp/pwn'", 'forbidden_pattern');
        $this->assertRejected("SELECT * FROM users INTO DUMPFILE '/tmp/pwn'", 'forbidden_pattern');
    }

    public function test_rejects_timing_and_file_functions(): void
    {
        $this->assertRejected('SELECT pg_sleep(10)', 'forbidden_keyword');
        $this->assertRejected('SELECT * FROM t WHERE sleep(5)', 'forbidden_keyword');
        $this->assertRejected("SELECT benchmark(1000000, sha1('x'))", 'forbidden_keyword');
        $this->assertRejected("SELECT load_file('/etc/passwd')", 'forbidden_keyword');
        $this->assertRejected("SELECT pg_read_file('/etc/passwd')", 'forbidden_keyword');
    }

    public function test_rejects_attach_database(): void
    {
        $this->assertRejected("ATTACH DATABASE '/tmp/x.db' AS other", 'not_select');
        $this->assertRejected("SELECT 1 FROM t WHERE attach = 'x'", 'forbidden_keyword');
    }

    public function test_rejects_mysql_dashdash_without_whitespace_trick(): void
    {
        // In MySQL `--1` is arithmetic, not a comment — stripping it would
        // hide the second statement. The guard must still see the ';'.
        $this->assertRejected('SELECT 1 --1; DROP TABLE x', 'multiple_statements');
    }

    public function test_rejects_mysql_versioned_comment(): void
    {
        // MySQL executes /*! … */ content, so it can smuggle anything.
        $this->assertRejected('SELECT /*!50000 1*/ FROM t', 'versioned_comment');
    }

    public function test_rejects_unterminated_literal_and_comment(): void
    {
        $this->assertRejected("SELECT 'unterminated FROM t", 'unterminated_literal');
        $this->assertRejected('SELECT 1 /* no end', 'unterminated_comment');
        $this->assertRejected('SELECT $$never closed FROM t', 'unterminated_literal', 'pgsql');
    }

    public function test_accepts_bracketed_identifiers_when_engine_is_sqlsrv(): void
    {
        // [grant] / [update] are legal SQL Server column names; the bracket
        // branch strips them so the keyword scan never sees them.
        $this->assertAccepted('SELECT [grant], [update] FROM [orders]', 'sqlsrv');
        // `]]` is the escape for a literal `]` inside a bracketed name.
        $this->assertAccepted('SELECT [odd]]name] FROM [t]', 'sqlsrv');
        // A ';' hidden after the bracket must still be seen.
        $this->assertRejected('SELECT [a] FROM t; DROP TABLE x', 'multiple_statements', 'sqlsrv');
        $this->assertRejected('SELECT [never closed FROM t', 'unterminated_literal', 'sqlsrv');
    }

    public function test_brackets_are_ordinary_characters_on_other_engines(): void
    {
        // '[' has no quoting meaning on mysql/pgsql/sqlite, so the keyword
        // inside is scanned — fail-closed, matching the dollar-quote rule.
        $this->assertRejected('SELECT [grant] FROM t', 'forbidden_keyword');
        $this->assertRejected('SELECT [grant] FROM t', 'forbidden_keyword', 'mysql');
    }

    public function test_rejects_empty_or_comment_only_sql(): void
    {
        $this->assertRejected('', 'empty');
        $this->assertRejected("  \n  ", 'empty');
        $this->assertRejected('-- just a comment', 'empty');
    }

    public function test_rejects_a_clickhouse_format_trailer(): void
    {
        // mad-dash pins the response format through the URL
        // (default_format=JSONCompact) because the transport parses that
        // envelope; a FORMAT clause overrides it and would hand back bytes the
        // parser cannot read — or, with `FORMAT Null`, drop every row.
        $this->assertRejected('SELECT * FROM t FORMAT CSV', 'forbidden_pattern', 'clickhouse');
        $this->assertRejected('SELECT * FROM t FORMAT Null', 'forbidden_pattern', 'clickhouse');
        $this->assertRejected("SELECT * FROM t WHERE a = 'x' format JSONEachRow", 'forbidden_pattern', 'clickhouse');
        // A trailing ';' and comments are stripped before the check runs.
        $this->assertRejected('SELECT * FROM t FORMAT TSV; -- done', 'forbidden_pattern', 'clickhouse');
    }

    public function test_format_is_an_ordinary_word_outside_the_trailing_position(): void
    {
        // `format` is a perfectly good column name; only ClickHouse's trailing
        // clause is denied, and only on ClickHouse.
        $this->assertAccepted('SELECT format FROM t', 'clickhouse');
        $this->assertAccepted('SELECT format, count(*) FROM t GROUP BY format', 'clickhouse');
        $this->assertAccepted("SELECT * FROM t WHERE format = 'csv'", 'clickhouse');
        // Quoting is the escape hatch when the column really is last: the
        // stripper removes quoted identifiers before this scan.
        $this->assertAccepted('SELECT a FROM t ORDER BY `format` DESC', 'clickhouse');

        // The four other engines never see the rule at all.
        $this->assertAccepted('SELECT * FROM t ORDER BY format desc', 'mysql');
        $this->assertAccepted('SELECT * FROM t ORDER BY format desc');
    }
}
