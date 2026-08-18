<?php

namespace Tests\Unit\Query;

use App\Services\Query\NamedParamBinder;
use PHPUnit\Framework\TestCase;

class NamedParamBinderTest extends TestCase
{
    private NamedParamBinder $binder;

    protected function setUp(): void
    {
        $this->binder = new NamedParamBinder;
    }

    public function test_binds_single_placeholder(): void
    {
        [$sql, $bindings] = $this->binder->bind('SELECT * FROM t WHERE a = :a', ['a' => 5]);

        $this->assertSame('SELECT * FROM t WHERE a = ?', $sql);
        $this->assertSame([5], $bindings);
    }

    public function test_repeated_placeholder_duplicates_binding_per_occurrence(): void
    {
        [$sql, $bindings] = $this->binder->bind(
            'SELECT * FROM t WHERE (:x IS NULL OR a = :x)',
            ['x' => 'BR'],
        );

        $this->assertSame('SELECT * FROM t WHERE (? IS NULL OR a = ?)', $sql);
        $this->assertSame(['BR', 'BR'], $bindings);
    }

    public function test_placeholder_inside_string_literal_is_untouched(): void
    {
        [$sql, $bindings] = $this->binder->bind(
            "SELECT * FROM t WHERE note = ':x' AND a = :x",
            ['x' => 7],
        );

        $this->assertSame("SELECT * FROM t WHERE note = ':x' AND a = ?", $sql);
        $this->assertSame([7], $bindings);
    }

    public function test_placeholder_inside_literal_with_doubled_quote_is_untouched(): void
    {
        [$sql, $bindings] = $this->binder->bind(
            "SELECT * FROM t WHERE a = 'it''s :x' AND b = :b",
            ['b' => 1, 'x' => 2],
        );

        $this->assertSame("SELECT * FROM t WHERE a = 'it''s :x' AND b = ?", $sql);
        $this->assertSame([1], $bindings);
    }

    public function test_pgsql_cast_is_not_a_placeholder(): void
    {
        [$sql, $bindings] = $this->binder->bind(
            'SELECT created_at::date FROM t WHERE id = :id',
            ['id' => 42],
        );

        $this->assertSame('SELECT created_at::date FROM t WHERE id = ?', $sql);
        $this->assertSame([42], $bindings);
    }

    public function test_missing_value_binds_null(): void
    {
        [$sql, $bindings] = $this->binder->bind('SELECT * FROM t WHERE a = :missing', []);

        $this->assertSame('SELECT * FROM t WHERE a = ?', $sql);
        $this->assertSame([null], $bindings);
    }

    public function test_unknown_supplied_keys_are_ignored(): void
    {
        [, $bindings] = $this->binder->bind('SELECT * FROM t WHERE a = :a', ['a' => 1, 'evil' => 'x']);

        $this->assertSame([1], $bindings);
    }

    public function test_placeholder_inside_comment_is_untouched(): void
    {
        [$sql, $bindings] = $this->binder->bind(
            "SELECT a FROM t -- :not_a_param\nWHERE b = :b /* :also_not */",
            ['b' => 3, 'not_a_param' => 9, 'also_not' => 9],
        );

        $this->assertSame("SELECT a FROM t -- :not_a_param\nWHERE b = ? /* :also_not */", $sql);
        $this->assertSame([3], $bindings);
    }

    public function test_placeholder_inside_quoted_identifier_is_untouched(): void
    {
        [$sql, $bindings] = $this->binder->bind('SELECT `col:x`, ":a" FROM t WHERE b = :b', ['b' => 1]);

        $this->assertSame('SELECT `col:x`, ":a" FROM t WHERE b = ?', $sql);
        $this->assertSame([1], $bindings);
    }

    public function test_dollar_quoted_literal_is_skipped_for_pgsql_engine(): void
    {
        [$sql, $bindings] = $this->binder->bind(
            'SELECT $$:x$$ AS s FROM t WHERE a = :a',
            ['a' => 1, 'x' => 2],
            'pgsql',
        );

        $this->assertSame('SELECT $$:x$$ AS s FROM t WHERE a = ?', $sql);
        $this->assertSame([1], $bindings);
    }

    public function test_placeholders_returns_distinct_names_in_first_occurrence_order(): void
    {
        $names = $this->binder->placeholders(
            "SELECT * FROM t WHERE a = :a AND b = :b AND c = ':c' AND d = :a AND e = x::int -- :f",
        );

        $this->assertSame(['a', 'b'], $names);
    }

    public function test_placeholders_of_sql_without_params_is_empty(): void
    {
        $this->assertSame([], $this->binder->placeholders('SELECT 1 FROM t'));
    }

    public function test_colon_inside_a_bracketed_identifier_is_not_a_placeholder_on_sqlsrv(): void
    {
        [$sql, $bindings] = $this->binder->bind(
            'SELECT [odd:name] FROM [t] WHERE a = :a',
            ['a' => 7],
            'sqlsrv',
        );

        $this->assertSame('SELECT [odd:name] FROM [t] WHERE a = ?', $sql);
        $this->assertSame([7], $bindings);
    }

    public function test_placeholder_at_start_of_sql(): void
    {
        [$sql, $bindings] = $this->binder->bind(':a', ['a' => 1]);

        $this->assertSame('?', $sql);
        $this->assertSame([1], $bindings);
    }

    // ── clickhouse arm ────────────────────────────────────────────────────

    public function test_clickhouse_rewrites_positional_markers_to_native_parameters(): void
    {
        // The whole pipeline above the transport is engine-agnostic and hands
        // over `?` + a positional list; toClickHouse() is the last step.
        [$sql, $params] = $this->binder->toClickHouse(
            'SELECT * FROM t WHERE a = ? AND b = ?',
            ['BR', 5],
        );

        $this->assertSame('SELECT * FROM t WHERE a = {md_p0:String} AND b = {md_p1:Int64}', $sql);
        $this->assertSame(['md_p0' => 'BR', 'md_p1' => '5'], $params);
    }

    public function test_clickhouse_keeps_named_placeholders_and_sends_a_repeat_once(): void
    {
        // ClickHouse resolves each occurrence itself, unlike a positional
        // driver — so a repeated name is ONE parameter, not two.
        [$sql, $params] = $this->binder->toClickHouse(
            'SELECT * FROM t WHERE (:x IS NULL OR a = :x)',
            ['x' => 'BR'],
        );

        $this->assertSame('SELECT * FROM t WHERE ({x:String} IS NULL OR a = {x:String})', $sql);
        $this->assertSame(['x' => 'BR'], $params);
    }

    public function test_clickhouse_infers_the_parameter_type_from_the_php_value(): void
    {
        [$sql, $params] = $this->binder->toClickHouse(
            'SELECT :s, :i, :f, :b, :n',
            ['s' => 'text', 'i' => 42, 'f' => 1.5, 'b' => true, 'n' => null],
        );

        $this->assertSame(
            'SELECT {s:String}, {i:Int64}, {f:Float64}, {b:UInt8}, {n:Nullable(String)}',
            $sql,
        );
        $this->assertSame(
            // `\N` is the text spelling of NULL for a Nullable type; UInt8 is
            // what ClickHouse's Bool actually is.
            ['s' => 'text', 'i' => '42', 'f' => '1.5', 'b' => '1', 'n' => '\\N'],
            $params,
        );
    }

    public function test_clickhouse_binds_null_for_a_marker_with_no_value(): void
    {
        // Same contract as bind(): a placeholder nobody supplied binds NULL,
        // which is what makes the optional-filter idiom work.
        [$sql, $params] = $this->binder->toClickHouse('SELECT * FROM t WHERE a = :missing');

        $this->assertSame('SELECT * FROM t WHERE a = {missing:Nullable(String)}', $sql);
        $this->assertSame(['missing' => '\\N'], $params);
    }

    public function test_clickhouse_never_splices_a_value_into_the_sql(): void
    {
        [$sql, $params] = $this->binder->toClickHouse(
            'SELECT * FROM t WHERE a = ?',
            ["'; DROP TABLE users --"],
        );

        $this->assertSame('SELECT * FROM t WHERE a = {md_p0:String}', $sql);
        $this->assertStringNotContainsString('DROP', $sql);
        $this->assertSame("'; DROP TABLE users --", $params['md_p0']);
    }

    public function test_clickhouse_leaves_markers_inside_literals_and_comments_alone(): void
    {
        [$sql, $params] = $this->binder->toClickHouse(
            "SELECT '?' AS q, `weird?col` FROM t /* ? :nope */ WHERE a = ?",
            ['v'],
        );

        $this->assertSame(
            "SELECT '?' AS q, `weird?col` FROM t /* ? :nope */ WHERE a = {md_p0:String}",
            $sql,
        );
        $this->assertSame(['md_p0' => 'v'], $params);
    }

    public function test_clickhouse_mixes_named_and_positional_markers_in_one_pass(): void
    {
        // The semantic layer's SQL-based datasets already normalize `:name` to
        // `?`, but the introspection statements arrive named — one pass has to
        // handle a statement carrying both.
        [$sql, $params] = $this->binder->toClickHouse(
            'SELECT * FROM system.columns WHERE database = :db AND rank > ?',
            [0 => 3, 'db' => 'analytics'],
        );

        $this->assertSame(
            'SELECT * FROM system.columns WHERE database = {db:String} AND rank > {md_p0:Int64}',
            $sql,
        );
        $this->assertSame(['db' => 'analytics', 'md_p0' => '3'], $params);
    }

    public function test_bind_still_produces_positional_markers_for_clickhouse(): void
    {
        // Callers stay engine-agnostic: bind() behaves identically on every
        // engine and only the transport knows about {name:Type}.
        [$sql, $bindings] = $this->binder->bind('SELECT * FROM t WHERE a = :a', ['a' => 5], 'clickhouse');

        $this->assertSame('SELECT * FROM t WHERE a = ?', $sql);
        $this->assertSame([5], $bindings);
    }
}
