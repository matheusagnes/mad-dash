<?php

namespace App\Services\Semantic;

use App\Exceptions\ApiException;
use App\Services\Semantic\Ast\BinaryOp;
use App\Services\Semantic\Ast\BoolLit;
use App\Services\Semantic\Ast\CaseExpr;
use App\Services\Semantic\Ast\CastExpr;
use App\Services\Semantic\Ast\DateDiffExpr;
use App\Services\Semantic\Ast\ExtractExpr;
use App\Services\Semantic\Ast\FieldRef;
use App\Services\Semantic\Ast\FuncCall;
use App\Services\Semantic\Ast\InListOp;
use App\Services\Semantic\Ast\IsNullOp;
use App\Services\Semantic\Ast\LikeMatch;
use App\Services\Semantic\Ast\NullLit;
use App\Services\Semantic\Ast\NumberLit;
use App\Services\Semantic\Ast\StringLit;
use App\Services\Semantic\Ast\UnaryOp;
use App\Support\ErrorCodes;

/**
 * Pratt parser for calculated-field expressions, implementing exactly:
 *
 *   expr    := or | and | not | cmp | additive | multiplicative | unary | primary
 *   cmp     := add ( (= != <> < <= > >=) add | is [not] null
 *                  | [not] in (expr, …) | [not] like add )?      — non-chaining
 *   primary := number | string | true | false | null | ident
 *            | func(args) | case when … end | (expr)
 *
 * Identifiers are dataset field references; function names are checked here
 * against the fixed allowlist (aggregates get a pointed "define a metric"
 * rejection, everything unknown is refused with its position). There is no
 * SELECT, no semicolon and no comment token — subqueries and multi-statement
 * payloads are unrepresentable.
 *
 * Caps: input length 2000 chars (lexer), 200 AST nodes, nesting depth 12.
 * Every error is an ApiException(dataset.invalid_expression, 422) carrying
 * {line, col, token}.
 */
final class ExpressionParser
{
    public const MAX_NODES = 200;

    public const MAX_DEPTH = 12;

    /** Rejected with a message pointing at metrics (aggregation lives there). */
    public const AGGREGATES = [
        'sum', 'avg', 'count', 'min', 'max', 'count_distinct', 'countdistinct',
        'median', 'total', 'group_concat', 'string_agg', 'array_agg', 'stddev', 'variance',
    ];

    /** Plain allowlisted functions => [min arity, max arity]. */
    private const FUNCTIONS = [
        'coalesce' => [2, 32],
        'nullif' => [2, 2],
        'abs' => [1, 1],
        'round' => [1, 2],
        'floor' => [1, 1],
        'ceil' => [1, 1],
        'lower' => [1, 1],
        'upper' => [1, 1],
        'trim' => [1, 1],
        'length' => [1, 1],
        'concat' => [2, 32],
        'substr' => [2, 3],
    ];

    private const CAST_TYPES = ['number', 'text', 'date'];

    private const EXTRACT_UNITS = ['year', 'quarter', 'month', 'day', 'hour', 'minute', 'second'];

    private const DATE_DIFF_UNITS = ['day', 'month', 'year'];

    private const CMP_BP = 30;

    /** @var list<array{type: string, value: string, line: int, col: int}> */
    private array $tokens = [];

    private int $pos = 0;

    private int $nodeCount = 0;

    private int $depth = 0;

    public function parse(string $expression): Ast\Node
    {
        $this->tokens = (new ExpressionLexer)->tokenize($expression);
        $this->pos = 0;
        $this->nodeCount = 0;
        $this->depth = 0;

        $node = $this->parseExpression(0);

        if ($this->current()['type'] !== 'eof') {
            $this->fail("Unexpected token '{$this->current()['value']}'.");
        }

        return $node;
    }

    private function parseExpression(int $minBp): Ast\Node
    {
        if (++$this->depth > self::MAX_DEPTH) {
            $this->fail('Expression is too deeply nested (max depth '.self::MAX_DEPTH.').');
        }

        $left = $this->parsePrefix();

        while (($bp = $this->infixBindingPower()) > $minBp) {
            $left = $this->parseInfix($left, $bp);

            // Comparisons do not chain: `a = b = c` needs parentheses.
            if ($bp === self::CMP_BP && $this->infixBindingPower() === self::CMP_BP) {
                $this->fail('Comparisons cannot be chained; use parentheses.');
            }
        }

        $this->depth--;

        return $left;
    }

    private function infixBindingPower(): int
    {
        $t = $this->current();

        if ($t['type'] === 'op') {
            return match ($t['value']) {
                '*', '/', '%' => 50,
                '+', '-' => 40,
                '=', '<>', '<', '<=', '>', '>=' => self::CMP_BP,
                default => 0,
            };
        }

        if ($t['type'] === 'keyword') {
            return match ($t['value']) {
                'is', 'in', 'like', 'not' => self::CMP_BP,
                'and' => 20,
                'or' => 10,
                default => 0,
            };
        }

        return 0;
    }

    private function parsePrefix(): Ast\Node
    {
        $t = $this->current();

        if ($t['type'] === 'number') {
            $this->advance();

            $value = str_contains($t['value'], '.') ? (float) $t['value'] : (int) $t['value'];

            return $this->node(new NumberLit($value, $t['line'], $t['col']));
        }

        if ($t['type'] === 'string') {
            $this->advance();

            return $this->node(new StringLit($t['value'], $t['line'], $t['col']));
        }

        if ($t['type'] === 'keyword') {
            switch ($t['value']) {
                case 'true':
                case 'false':
                    $this->advance();

                    return $this->node(new BoolLit($t['value'] === 'true', $t['line'], $t['col']));
                case 'null':
                    $this->advance();

                    return $this->node(new NullLit($t['line'], $t['col']));
                case 'not':
                    $this->advance();

                    return $this->node(new UnaryOp('not', $this->parseExpression(25), $t['line'], $t['col']));
                case 'case':
                    return $this->parseCase();
            }
        }

        if ($t['type'] === 'op' && $t['value'] === '-') {
            $this->advance();

            return $this->node(new UnaryOp('-', $this->parseExpression(60), $t['line'], $t['col']));
        }

        if ($t['type'] === '(') {
            $this->advance();
            $inner = $this->parseExpression(0);
            $this->expect(')');

            return $inner;
        }

        if ($t['type'] === 'ident') {
            $this->advance();

            if ($this->current()['type'] === '(') {
                return $this->parseFunction($t);
            }

            return $this->node(new FieldRef($t['value'], $t['line'], $t['col']));
        }

        $this->fail($t['type'] === 'eof' ? 'Unexpected end of expression.' : "Unexpected token '{$t['value']}'.");
    }

    /** @param  array{type: string, value: string, line: int, col: int}  $name */
    private function parseFunction(array $name): Ast\Node
    {
        $lower = strtolower($name['value']);

        if (in_array($lower, self::AGGREGATES, true)) {
            $this->fail(
                "Aggregate function '{$lower}' is not allowed in expressions; define a metric with this aggregation instead.",
                $name,
            );
        }

        if ($lower === 'cast') {
            return $this->parseCast($name);
        }

        if ($lower === 'extract') {
            return $this->parseExtract($name);
        }

        if ($lower === 'date_diff') {
            return $this->parseDateDiff($name);
        }

        if (! isset(self::FUNCTIONS[$lower])) {
            $this->fail("Unknown function '{$name['value']}'.", $name);
        }

        $this->expect('(');
        $args = [$this->parseExpression(0)];
        while ($this->current()['type'] === ',') {
            $this->advance();
            $args[] = $this->parseExpression(0);
        }
        $this->expect(')');

        [$min, $max] = self::FUNCTIONS[$lower];
        if (count($args) < $min || count($args) > $max) {
            $arity = $min === $max ? "exactly {$min}" : "between {$min} and {$max}";
            $this->fail("Function '{$lower}' expects {$arity} argument(s), got ".count($args).'.', $name);
        }

        return $this->node(new FuncCall($lower, $args, $name['line'], $name['col']));
    }

    /** @param  array{type: string, value: string, line: int, col: int}  $name */
    private function parseCast(array $name): Ast\Node
    {
        $this->expect('(');
        $expr = $this->parseExpression(0);
        $this->expectKeyword('as');

        $type = $this->current();
        if ($type['type'] !== 'ident' || ! in_array(strtolower($type['value']), self::CAST_TYPES, true)) {
            $this->fail('Cast type must be one of: '.implode(', ', self::CAST_TYPES).'.');
        }
        $this->advance();
        $this->expect(')');

        return $this->node(new CastExpr($expr, strtolower($type['value']), $name['line'], $name['col']));
    }

    /** @param  array{type: string, value: string, line: int, col: int}  $name */
    private function parseExtract(array $name): Ast\Node
    {
        $this->expect('(');

        $unit = $this->current();
        if ($unit['type'] !== 'ident' || ! in_array(strtolower($unit['value']), self::EXTRACT_UNITS, true)) {
            $this->fail('Extract unit must be one of: '.implode(', ', self::EXTRACT_UNITS).'.');
        }
        $this->advance();
        $this->expect(',');
        $expr = $this->parseExpression(0);
        $this->expect(')');

        return $this->node(new ExtractExpr(strtolower($unit['value']), $expr, $name['line'], $name['col']));
    }

    /** @param  array{type: string, value: string, line: int, col: int}  $name */
    private function parseDateDiff(array $name): Ast\Node
    {
        $this->expect('(');

        $unit = $this->current();
        if ($unit['type'] !== 'ident' || ! in_array(strtolower($unit['value']), self::DATE_DIFF_UNITS, true)) {
            $this->fail('date_diff unit must be one of: '.implode(', ', self::DATE_DIFF_UNITS).'.');
        }
        $this->advance();
        $this->expect(',');
        $a = $this->parseExpression(0);
        $this->expect(',');
        $b = $this->parseExpression(0);
        $this->expect(')');

        return $this->node(new DateDiffExpr(strtolower($unit['value']), $a, $b, $name['line'], $name['col']));
    }

    private function parseCase(): Ast\Node
    {
        $case = $this->current();
        $this->expectKeyword('case');

        $whens = [];
        while ($this->currentIsKeyword('when')) {
            $this->advance();
            $cond = $this->parseExpression(0);
            $this->expectKeyword('then');
            $whens[] = [$cond, $this->parseExpression(0)];
        }

        if ($whens === []) {
            $this->fail("Expected 'when' after 'case' (only searched case is supported).");
        }

        $else = null;
        if ($this->currentIsKeyword('else')) {
            $this->advance();
            $else = $this->parseExpression(0);
        }

        $this->expectKeyword('end');

        return $this->node(new CaseExpr($whens, $else, $case['line'], $case['col']));
    }

    private function parseInfix(Ast\Node $left, int $bp): Ast\Node
    {
        $t = $this->current();

        if ($t['type'] === 'op') {
            $this->advance();

            // Left-associative for arithmetic; comparisons never re-enter (chain check).
            return $this->node(new BinaryOp($t['value'], $left, $this->parseExpression($bp), $t['line'], $t['col']));
        }

        // Keyword infixes.
        switch ($t['value']) {
            case 'and':
            case 'or':
                $this->advance();

                return $this->node(new BinaryOp($t['value'], $left, $this->parseExpression($bp), $t['line'], $t['col']));

            case 'is':
                $this->advance();
                $negated = false;
                if ($this->currentIsKeyword('not')) {
                    $this->advance();
                    $negated = true;
                }
                $this->expectKeyword('null');

                return $this->node(new IsNullOp($left, $negated, $t['line'], $t['col']));

            case 'in':
                $this->advance();

                return $this->parseInList($left, false, $t);

            case 'like':
                $this->advance();

                return $this->node(new LikeMatch($left, $this->parseExpression(self::CMP_BP), false, $t['line'], $t['col']));

            case 'not':
                $this->advance();
                if ($this->currentIsKeyword('in')) {
                    $this->advance();

                    return $this->parseInList($left, true, $t);
                }
                if ($this->currentIsKeyword('like')) {
                    $this->advance();

                    return $this->node(new LikeMatch($left, $this->parseExpression(self::CMP_BP), true, $t['line'], $t['col']));
                }
                $this->fail("Expected 'in' or 'like' after 'not'.");
        }

        $this->fail("Unexpected token '{$t['value']}'."); // @codeCoverageIgnore — unreachable
    }

    /** @param  array{type: string, value: string, line: int, col: int}  $t */
    private function parseInList(Ast\Node $left, bool $negated, array $t): Ast\Node
    {
        $this->expect('(');
        $items = [$this->parseExpression(0)];
        while ($this->current()['type'] === ',') {
            $this->advance();
            $items[] = $this->parseExpression(0);
        }
        $this->expect(')');

        return $this->node(new InListOp($left, $items, $negated, $t['line'], $t['col']));
    }

    // ─── token helpers ──────────────────────────────────────────────────────

    /** @return array{type: string, value: string, line: int, col: int} */
    private function current(): array
    {
        return $this->tokens[$this->pos];
    }

    private function advance(): void
    {
        if ($this->tokens[$this->pos]['type'] !== 'eof') {
            $this->pos++;
        }
    }

    private function currentIsKeyword(string $keyword): bool
    {
        $t = $this->current();

        return $t['type'] === 'keyword' && $t['value'] === $keyword;
    }

    private function expect(string $type): void
    {
        if ($this->current()['type'] !== $type) {
            $found = $this->current()['type'] === 'eof' ? 'end of expression' : "'{$this->current()['value']}'";
            $this->fail("Expected '{$type}', found {$found}.");
        }
        $this->advance();
    }

    private function expectKeyword(string $keyword): void
    {
        if (! $this->currentIsKeyword($keyword)) {
            $found = $this->current()['type'] === 'eof' ? 'end of expression' : "'{$this->current()['value']}'";
            $this->fail("Expected '{$keyword}', found {$found}.");
        }
        $this->advance();
    }

    /** @template T of Ast\Node @param T $node @return T */
    private function node(Ast\Node $node): Ast\Node
    {
        if (++$this->nodeCount > self::MAX_NODES) {
            $this->fail('Expression is too complex (max '.self::MAX_NODES.' nodes).');
        }

        return $node;
    }

    /** @param  array{type: string, value: string, line: int, col: int}|null  $at */
    private function fail(string $message, ?array $at = null): never
    {
        $t = $at ?? $this->current();

        throw new ApiException(
            ErrorCodes::DATASET_INVALID_EXPRESSION,
            $message,
            422,
            [
                'line' => $t['line'],
                'col' => $t['col'],
                'token' => $t['type'] === 'eof' ? null : $t['value'],
            ],
        );
    }
}
