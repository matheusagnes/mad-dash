<?php

namespace Tests\Unit\Semantic;

use App\Exceptions\ApiException;
use App\Services\Semantic\Ast\BinaryOp;
use App\Services\Semantic\Ast\CaseExpr;
use App\Services\Semantic\Ast\FieldRef;
use App\Services\Semantic\Ast\StringLit;
use App\Services\Semantic\ExpressionParser;
use App\Support\ErrorCodes;
use PHPUnit\Framework\TestCase;

class ExpressionParserTest extends TestCase
{
    private ExpressionParser $parser;

    protected function setUp(): void
    {
        $this->parser = new ExpressionParser;
    }

    /** Assert the expression is rejected; optionally pin the error position. */
    private function assertRejected(string $expression, ?string $messagePart = null, ?int $line = null, ?int $col = null): void
    {
        try {
            $this->parser->parse($expression);
            $this->fail("Expected rejection of: $expression");
        } catch (ApiException $e) {
            $this->assertSame(ErrorCodes::DATASET_INVALID_EXPRESSION, $e->errorCode);
            $this->assertSame(422, $e->status);
            $this->assertArrayHasKey('line', $e->details);
            $this->assertArrayHasKey('col', $e->details);
            $this->assertArrayHasKey('token', $e->details);
            if ($messagePart !== null) {
                $this->assertStringContainsString($messagePart, $e->getMessage(), "for: $expression");
            }
            if ($line !== null) {
                $this->assertSame($line, $e->details['line'], "line for: $expression");
            }
            if ($col !== null) {
                $this->assertSame($col, $e->details['col'], "col for: $expression");
            }
        }
    }

    public function test_accepts_the_grammar(): void
    {
        $accepted = [
            'price * qty',
            'revenue - cost',
            'total / qty',
            'qty % 2 = 0',
            '-discount + 5',
            "case when status = 'paid' then total else 0 end",
            'case when a then 1 when b then 2 end',
            'not (a and b) or c',
            'x in (1, 2, 3)',
            'country not in (\'BR\', \'US\')',
            "name like 'A%'",
            "name not like '%z'",
            'total is null',
            'total is not null',
            'not total is null',
            "coalesce(nickname, name, 'anon')",
            'nullif(total, 0)',
            'abs(delta) + round(price, 2) + floor(a) + ceil(b)',
            'lower(trim(name))',
            "concat(upper(code), '-', cast(id as text))",
            'substr(name, 1, 3)',
            'cast(total as number)',
            'cast(created as date)',
            'extract(year, order_date) = 2025',
            'date_diff(day, shipped_at, order_date) > 2',
            "'it''s' = note",
            'true and false or x',
            'price >= 1.5 and price <= 10.25',
        ];

        foreach ($accepted as $expression) {
            $node = $this->parser->parse($expression);
            $this->assertNotNull($node, "should parse: $expression");
        }
    }

    public function test_parses_structure_and_positions(): void
    {
        $node = $this->parser->parse("status = 'paid'");
        $this->assertInstanceOf(BinaryOp::class, $node);
        $this->assertSame('=', $node->op);
        $this->assertInstanceOf(FieldRef::class, $node->left);
        $this->assertSame('status', $node->left->name);
        $this->assertSame(1, $node->left->line);
        $this->assertSame(1, $node->left->col);
        $this->assertInstanceOf(StringLit::class, $node->right);
        $this->assertSame('paid', $node->right->value);

        $case = $this->parser->parse('case when a then b else c end');
        $this->assertInstanceOf(CaseExpr::class, $case);
        $this->assertCount(1, $case->whens);
        $this->assertNotNull($case->else);

        // != normalizes to <>
        $ne = $this->parser->parse('a != b');
        $this->assertInstanceOf(BinaryOp::class, $ne);
        $this->assertSame('<>', $ne->op);
    }

    public function test_collects_field_refs(): void
    {
        $node = $this->parser->parse('case when status = \'x\' then total / qty else margin end');
        $this->assertSame(['status', 'total', 'qty', 'margin'], $node->fieldRefs());
    }

    public function test_rejects_injection_payloads(): void
    {
        // No `;` token → multi-statement is unrepresentable.
        $this->assertRejected('1; DROP TABLE x', 'Unexpected character', 1, 2);

        // No comment syntax → `/*` is a bare operator sequence that fails to parse.
        $this->assertRejected('a /*c*/ b', "Unexpected token '*'", 1, 4);

        // No SELECT keyword → a "subquery" is just an identifier followed by garbage.
        $this->assertRejected('(SELECT 1)', "Expected ')'", 1, 9);
        $this->assertRejected('(SELECT country FROM users)');

        $this->assertRejected("x = 'unterminated", 'Unterminated string', 1, 5);
        $this->assertRejected('x = "double"', 'Unexpected character');
        $this->assertRejected('`col` = 1', 'Unexpected character', 1, 1);
    }

    public function test_rejects_aggregates_with_metric_hint(): void
    {
        $this->assertRejected('sum(x)', 'define a metric', 1, 1);
        $this->assertRejected('avg(total) + 1', 'define a metric');
        $this->assertRejected('count(x)', 'define a metric');
        $this->assertRejected('min(x)', 'define a metric');
        $this->assertRejected('max(x)', 'define a metric');
        $this->assertRejected('1 + sum(x)', 'define a metric', 1, 5);
    }

    public function test_rejects_unknown_functions(): void
    {
        $this->assertRejected('foo(x)', "Unknown function 'foo'", 1, 1);
        $this->assertRejected('load_extension(\'evil\')', 'Unknown function');
        $this->assertRejected('sleep(10)', 'Unknown function');
        $this->assertRejected('version()', 'Unknown function');
    }

    public function test_rejects_malformed_syntax(): void
    {
        $this->assertRejected('(a + b', "Expected ')'");
        $this->assertRejected('a + b)', "Unexpected token ')'");
        $this->assertRejected('a like', 'Unexpected end of expression');
        $this->assertRejected('x in ()', "Unexpected token ')'");
        $this->assertRejected('case when a then b', "Expected 'end'");
        $this->assertRejected('case else 1 end', "Expected 'when'");
        $this->assertRejected('cast(x as blob)', 'Cast type must be one of');
        $this->assertRejected('extract(fortnight, x)', 'Extract unit must be one of');
        $this->assertRejected('date_diff(hour, a, b)', 'date_diff unit must be one of');
        $this->assertRejected('coalesce(x)', 'expects between 2 and 32');
        $this->assertRejected('nullif(a, b, c)', 'expects exactly 2');
        $this->assertRejected('a = b = c', 'cannot be chained');
        $this->assertRejected('a not b', "Expected 'in' or 'like'");
        $this->assertRejected('', 'Unexpected end of expression');
        $this->assertRejected('1 2', "Unexpected token '2'");
    }

    public function test_reports_positions_across_lines(): void
    {
        $this->assertRejected("a +\n;", 'Unexpected character', 2, 1);
        $this->assertRejected("case when a then b\nelse sum(x) end", 'define a metric', 2, 6);
    }

    public function test_caps_length_nodes_and_depth(): void
    {
        // 3000-char input dies on the length cap before lexing.
        $this->assertRejected(str_repeat('1', 3000), 'too long');

        // Depth bomb: 50 nested parens exceed max depth 12.
        $this->assertRejected(str_repeat('(', 50).'1'.str_repeat(')', 50), 'deeply nested');

        // Node bomb: 251 literals + 250 operators > 200 nodes.
        $this->assertRejected('1'.str_repeat('+1', 250), 'too complex');

        // Under the caps → fine.
        $this->assertNotNull($this->parser->parse(str_repeat('(', 11).'1'.str_repeat(')', 11)));
        $this->assertNotNull($this->parser->parse('1'.str_repeat('+1', 90)));
    }
}
