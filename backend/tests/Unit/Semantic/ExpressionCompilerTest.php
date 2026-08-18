<?php

namespace Tests\Unit\Semantic;

use App\Exceptions\ApiException;
use App\Services\Semantic\Ast\FieldRef;
use App\Services\Semantic\Ast\FuncCall;
use App\Services\Semantic\Ast\NumberLit;
use App\Services\Semantic\Dialects\MysqlDialect;
use App\Services\Semantic\Dialects\PgsqlDialect;
use App\Services\Semantic\Dialects\SqliteDialect;
use App\Services\Semantic\ExpressionCompiler;
use App\Services\Semantic\ExpressionParser;
use App\Support\ErrorCodes;
use PHPUnit\Framework\TestCase;

class ExpressionCompilerTest extends TestCase
{
    /**
     * Field resolver stub: quotes as "o"."<name>" (dialect-independent here —
     * quoting is the grammar's job in production, injected via the resolver).
     */
    private function resolver(): callable
    {
        return fn (FieldRef $ref) => ['sql' => '"o"."'.$ref->name.'"', 'bindings' => []];
    }

    /** @return array{sql: string, bindings: list<mixed>} */
    private function compile(string $expression, string $engine): array
    {
        $dialect = match ($engine) {
            'mysql' => new MysqlDialect,
            'pgsql' => new PgsqlDialect,
            'sqlite' => new SqliteDialect,
        };

        return (new ExpressionCompiler($dialect))
            ->compile((new ExpressionParser)->parse($expression), $this->resolver());
    }

    public function test_golden_sql_and_bindings_per_dialect(): void
    {
        // [expression, engine => [sql, bindings]]
        $cases = [
            ['price * qty', [
                'mysql' => ['("o"."price" * "o"."qty")', []],
                'pgsql' => ['("o"."price" * "o"."qty")', []],
                'sqlite' => ['("o"."price" * "o"."qty")', []],
            ]],
            ["status = 'paid' and total > 100", [
                'mysql' => ['(("o"."status" = ?) and ("o"."total" > ?))', ['paid', 100]],
                'pgsql' => ['(("o"."status" = ?) and ("o"."total" > ?))', ['paid', 100]],
                'sqlite' => ['(("o"."status" = ?) and ("o"."total" > cast(? as numeric)))', ['paid', 100]],
            ]],
            ['concat(code, \'-\')', [
                'mysql' => ['concat("o"."code", ?)', ['-']],
                'pgsql' => ['("o"."code" || ?)', ['-']],
                'sqlite' => ['("o"."code" || ?)', ['-']],
            ]],
            ['length(name)', [
                'mysql' => ['char_length("o"."name")', []],
                'pgsql' => ['length("o"."name")', []],
                'sqlite' => ['length("o"."name")', []],
            ]],
            ['cast(total as number)', [
                'mysql' => ['cast("o"."total" as decimal(32, 8))', []],
                'pgsql' => ['cast("o"."total" as numeric)', []],
                'sqlite' => ['cast("o"."total" as numeric)', []],
            ]],
            ['extract(quarter, order_date)', [
                'mysql' => ['extract(quarter from "o"."order_date")', []],
                'pgsql' => ['extract(quarter from "o"."order_date")', []],
                'sqlite' => ["((cast(strftime('%m', \"o\".\"order_date\") as integer) + 2) / 3)", []],
            ]],
            ['date_diff(day, a, b)', [
                'mysql' => ['datediff("o"."a", "o"."b")', []],
                'pgsql' => ['(cast("o"."a" as date) - cast("o"."b" as date))', []],
                'sqlite' => ['cast(julianday(date("o"."a")) - julianday(date("o"."b")) as integer)', []],
            ]],
            ['round(total, 2)', [
                'mysql' => ['round(cast("o"."total" as decimal(32, 8)), ?)', [2]],
                'pgsql' => ['round(cast("o"."total" as numeric), ?)', [2]],
                'sqlite' => ['round(cast("o"."total" as numeric), cast(? as numeric))', [2]],
            ]],
            ['total is not null', [
                'mysql' => ['("o"."total" is not null)', []],
                'pgsql' => ['("o"."total" is not null)', []],
                'sqlite' => ['("o"."total" is not null)', []],
            ]],
            ["country in ('BR', 'US')", [
                'mysql' => ['("o"."country" in (?, ?))', ['BR', 'US']],
                'pgsql' => ['("o"."country" in (?, ?))', ['BR', 'US']],
                'sqlite' => ['("o"."country" in (?, ?))', ['BR', 'US']],
            ]],
            ["name like 'A%'", [
                // Expression-level LIKE keeps the dialect default (never ILIKE).
                'mysql' => ['("o"."name" like ?)', ['A%']],
                'pgsql' => ['("o"."name" like ?)', ['A%']],
                'sqlite' => ['("o"."name" like ?)', ['A%']],
            ]],
            ['coalesce(total, null)', [
                'mysql' => ['coalesce("o"."total", null)', []],
                'pgsql' => ['coalesce("o"."total", null)', []],
                'sqlite' => ['coalesce("o"."total", null)', []],
            ]],
            ['-discount', [
                'mysql' => ['(-"o"."discount")', []],
                'pgsql' => ['(-"o"."discount")', []],
                'sqlite' => ['(-"o"."discount")', []],
            ]],
            ['flag = true', [
                'mysql' => ['("o"."flag" = ?)', [1]],
                'pgsql' => ['("o"."flag" = ?)', [1]],
                'sqlite' => ['("o"."flag" = cast(? as numeric))', [1]],
            ]],
        ];

        foreach ($cases as [$expression, $expected]) {
            foreach ($expected as $engine => [$sql, $bindings]) {
                $out = $this->compile($expression, $engine);
                $this->assertSame($sql, $out['sql'], "$engine: $expression");
                $this->assertSame($bindings, $out['bindings'], "$engine bindings: $expression");
            }
        }
    }

    public function test_every_literal_becomes_a_binding(): void
    {
        $out = $this->compile("case when status = 'paid' then total * 100 else 0 end", 'pgsql');

        $this->assertSame(
            '(case when ("o"."status" = ?) then ("o"."total" * ?) else ? end)',
            $out['sql'],
        );
        $this->assertSame(['paid', 100, 0], $out['bindings']);
        // No user value ever appears in the SQL text.
        $this->assertStringNotContainsString('paid', $out['sql']);
        $this->assertStringNotContainsString('100', $out['sql']);
    }

    public function test_divide_guard_duplicates_divisor_bindings_in_order(): void
    {
        // Resolver that returns fragments WITH bindings so positional
        // correspondence through the guard's r/l/r splice is observable.
        $resolver = fn (FieldRef $ref) => match ($ref->name) {
            'a' => ['sql' => '(x + ?)', 'bindings' => ['A']],
            'b' => ['sql' => '(y + ?)', 'bindings' => ['B']],
        };

        $out = (new ExpressionCompiler(new PgsqlDialect))
            ->compile((new ExpressionParser)->parse('a / b'), $resolver);

        $this->assertSame(
            'case when (y + ?) = 0 then null else ((x + ?) / (y + ?)) end',
            $out['sql'],
        );
        $this->assertSame(['B', 'A', 'B'], $out['bindings']);
    }

    public function test_sqlite_floor_ceil_are_portable_with_duplicated_bindings(): void
    {
        $out = $this->compile('floor(total)', 'sqlite');
        $this->assertSame(
            '(cast("o"."total" as integer) - (case when "o"."total" < cast("o"."total" as integer) then 1 else 0 end))',
            $out['sql'],
        );

        $resolver = fn (FieldRef $ref) => ['sql' => '(t + ?)', 'bindings' => [7]];
        $out = (new ExpressionCompiler(new SqliteDialect))
            ->compile((new ExpressionParser)->parse('ceil(total)'), $resolver);
        $this->assertSame([7, 7, 7], $out['bindings']);

        // mysql/pgsql use the native functions.
        $this->assertSame('floor("o"."total")', $this->compile('floor(total)', 'mysql')['sql']);
        $this->assertSame('ceil("o"."total")', $this->compile('ceil(total)', 'pgsql')['sql']);
    }

    public function test_aggregates_rejected_as_defense_in_depth(): void
    {
        // Hand-built AST (the parser would already refuse to produce this).
        $node = new FuncCall('sum', [new NumberLit(1, 1, 5)], 1, 1);

        try {
            (new ExpressionCompiler(new SqliteDialect))->compile($node, $this->resolver());
            $this->fail('Expected rejection');
        } catch (ApiException $e) {
            $this->assertSame(ErrorCodes::DATASET_INVALID_EXPRESSION, $e->errorCode);
            $this->assertStringContainsString('define a metric', $e->getMessage());
        }
    }

    public function test_unknown_function_rejected_as_defense_in_depth(): void
    {
        $node = new FuncCall('load_extension', [], 1, 1);

        $this->expectException(ApiException::class);
        (new ExpressionCompiler(new SqliteDialect))->compile($node, $this->resolver());
    }

    public function test_at_time_zone_converts_from_utc_per_engine(): void
    {
        // pgsql resolves the zone through its own tzdata — no server setup.
        $this->assertSame(
            "((x at time zone 'UTC') at time zone 'America/Sao_Paulo')",
            (new PgsqlDialect)->atTimeZone('x', 'America/Sao_Paulo'),
        );

        // mysql prefers the named zone (DST-correct) and degrades to the
        // zone's current fixed offset when the tz tables are not loaded.
        $this->assertSame(
            "coalesce(convert_tz(x, 'UTC', 'America/Sao_Paulo'), convert_tz(x, '+00:00', '-03:00'))",
            (new MysqlDialect)->atTimeZone('x', 'America/Sao_Paulo'),
        );

        // sqlite has no tz database: documented no-op, never an exception.
        $this->assertSame('x', (new SqliteDialect)->atTimeZone('x', 'America/Sao_Paulo'));
    }

    public function test_at_time_zone_refuses_to_inline_an_unshaped_zone(): void
    {
        // Defense in depth behind the save-time DateTimeZone validation.
        $this->expectException(\InvalidArgumentException::class);
        (new PgsqlDialect)->atTimeZone('x', "UTC'; drop table users--");
    }
}
