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
use App\Services\Semantic\Ast\Node;
use App\Services\Semantic\Ast\NullLit;
use App\Services\Semantic\Ast\NumberLit;
use App\Services\Semantic\Ast\StringLit;
use App\Services\Semantic\Ast\UnaryOp;
use App\Services\Semantic\Dialects\Dialect;
use App\Support\ErrorCodes;

/**
 * Compiles an expression AST into a raw SQL fragment + ordered bindings for
 * one dialect.
 *
 * Invariants:
 *  - EVERY user literal (numbers included) becomes a `?` binding; the only
 *    inline constants are compiler-generated ones (the divide guard's 0,
 *    strftime format strings). `null` compiles to the SQL keyword.
 *  - Identifiers resolve ONLY through the injected resolver callback (field
 *    name → already-compiled fragment); this class never sees raw columns.
 *  - Bare `/` compiles through Dialect::safeDivide (division by zero → NULL);
 *    the divisor fragment is spliced twice and its bindings are duplicated
 *    in occurrence order.
 *  - Aggregates never compile: the parser rejects them, and compile() throws
 *    again here as defense in depth.
 */
final class ExpressionCompiler
{
    public function __construct(private readonly Dialect $dialect) {}

    /**
     * @param  callable(FieldRef): array{sql: string, bindings: list<mixed>}  $resolveField
     * @return array{sql: string, bindings: list<mixed>}
     */
    public function compile(Node $node, callable $resolveField): array
    {
        return match (true) {
            $node instanceof NumberLit => ['sql' => $this->numericPlaceholder(), 'bindings' => [$node->value]],
            $node instanceof StringLit => ['sql' => '?', 'bindings' => [$node->value]],
            // Bound as 1/0: portable across engines (pgsql coerces the text
            // representation back to boolean; pdo_pgsql mangles real bools).
            $node instanceof BoolLit => ['sql' => $this->numericPlaceholder(), 'bindings' => [(int) $node->value]],
            $node instanceof NullLit => ['sql' => 'null', 'bindings' => []],
            $node instanceof FieldRef => $resolveField($node),
            $node instanceof UnaryOp => $this->unary($node, $resolveField),
            $node instanceof BinaryOp => $this->binary($node, $resolveField),
            $node instanceof IsNullOp => $this->isNull($node, $resolveField),
            $node instanceof InListOp => $this->inList($node, $resolveField),
            $node instanceof LikeMatch => $this->like($node, $resolveField),
            $node instanceof CaseExpr => $this->case($node, $resolveField),
            $node instanceof CastExpr => self::spliceThrough(
                fn (string $e) => $this->dialect->castSql($e, $node->type),
                [$this->compile($node->expr, $resolveField)],
            ),
            $node instanceof ExtractExpr => self::spliceThrough(
                fn (string $e) => $this->dialect->extractSql($node->unit, $e),
                [$this->compile($node->expr, $resolveField)],
            ),
            $node instanceof DateDiffExpr => self::spliceThrough(
                fn (string $a, string $b) => $this->dialect->dateDiffSql($node->unit, $a, $b),
                [$this->compile($node->a, $resolveField), $this->compile($node->b, $resolveField)],
            ),
            $node instanceof FuncCall => $this->func($node, $resolveField),
            default => $this->fail($node, 'Unsupported expression node.'),
        };
    }

    /**
     * Placeholder for numeric/boolean literal bindings. PDO's execute() binds
     * every value as TEXT; sqlite gives EXPRESSIONS (unlike bare columns) no
     * type affinity, so `coalesce(total, ?) >= ?` would compare number to
     * text and always be false. The compiler-generated cast restores numeric
     * affinity; mysql/pgsql coerce text parameters natively and keep a bare
     * `?`. The value still ALWAYS travels as a binding.
     */
    private function numericPlaceholder(): string
    {
        return $this->dialect->name() === 'sqlite' ? 'cast(? as numeric)' : '?';
    }

    /**
     * Splice already-compiled fragments into a dialect template that may use
     * each input any number of times, duplicating bindings in occurrence
     * order. $template receives one opaque marker string per fragment and
     * must return SQL text containing those markers; positional binding
     * correctness is preserved no matter how the dialect rearranged or
     * repeated its inputs.
     *
     * @param  list<array{sql: string, bindings: list<mixed>}>  $fragments
     * @return array{sql: string, bindings: list<mixed>}
     */
    public static function spliceThrough(callable $template, array $fragments): array
    {
        $markers = array_map(fn (int $i) => "\x00".$i."\x00", array_keys($fragments));
        $templated = $template(...$markers);

        $sql = '';
        $bindings = [];
        $offset = 0;

        while (preg_match('/\x00(\d+)\x00/', $templated, $m, PREG_OFFSET_CAPTURE, $offset)) {
            $index = (int) $m[1][0];
            $sql .= substr($templated, $offset, $m[0][1] - $offset).$fragments[$index]['sql'];
            foreach ($fragments[$index]['bindings'] as $binding) {
                $bindings[] = $binding;
            }
            $offset = $m[0][1] + strlen($m[0][0]);
        }

        return ['sql' => $sql.substr($templated, $offset), 'bindings' => $bindings];
    }

    /** @return array{sql: string, bindings: list<mixed>} */
    private function unary(UnaryOp $node, callable $resolveField): array
    {
        $operand = $this->compile($node->operand, $resolveField);

        return [
            'sql' => $node->op === 'not' ? '(not '.$operand['sql'].')' : '(-'.$operand['sql'].')',
            'bindings' => $operand['bindings'],
        ];
    }

    /** @return array{sql: string, bindings: list<mixed>} */
    private function binary(BinaryOp $node, callable $resolveField): array
    {
        $left = $this->compile($node->left, $resolveField);
        $right = $this->compile($node->right, $resolveField);

        if ($node->op === '/') {
            return self::spliceThrough(
                fn (string $l, string $r) => $this->dialect->safeDivide($l, $r),
                [$left, $right],
            );
        }

        return [
            'sql' => '('.$left['sql'].' '.$node->op.' '.$right['sql'].')',
            'bindings' => [...$left['bindings'], ...$right['bindings']],
        ];
    }

    /** @return array{sql: string, bindings: list<mixed>} */
    private function isNull(IsNullOp $node, callable $resolveField): array
    {
        $expr = $this->compile($node->expr, $resolveField);

        return [
            'sql' => '('.$expr['sql'].($node->negated ? ' is not null' : ' is null').')',
            'bindings' => $expr['bindings'],
        ];
    }

    /** @return array{sql: string, bindings: list<mixed>} */
    private function inList(InListOp $node, callable $resolveField): array
    {
        $expr = $this->compile($node->expr, $resolveField);
        $bindings = $expr['bindings'];
        $items = [];

        foreach ($node->items as $item) {
            $compiled = $this->compile($item, $resolveField);
            $items[] = $compiled['sql'];
            $bindings = [...$bindings, ...$compiled['bindings']];
        }

        return [
            'sql' => '('.$expr['sql'].($node->negated ? ' not in (' : ' in (').implode(', ', $items).'))',
            'bindings' => $bindings,
        ];
    }

    /** @return array{sql: string, bindings: list<mixed>} */
    private function like(LikeMatch $node, callable $resolveField): array
    {
        $expr = $this->compile($node->expr, $resolveField);
        $pattern = $this->compile($node->pattern, $resolveField);
        $operator = $this->dialect->likeOperator(false);

        return [
            'sql' => '('.$expr['sql'].($node->negated ? ' not ' : ' ').$operator.' '.$pattern['sql'].')',
            'bindings' => [...$expr['bindings'], ...$pattern['bindings']],
        ];
    }

    /** @return array{sql: string, bindings: list<mixed>} */
    private function case(CaseExpr $node, callable $resolveField): array
    {
        $sql = '(case';
        $bindings = [];

        foreach ($node->whens as [$cond, $result]) {
            $c = $this->compile($cond, $resolveField);
            $r = $this->compile($result, $resolveField);
            $sql .= ' when '.$c['sql'].' then '.$r['sql'];
            $bindings = [...$bindings, ...$c['bindings'], ...$r['bindings']];
        }

        if ($node->else !== null) {
            $e = $this->compile($node->else, $resolveField);
            $sql .= ' else '.$e['sql'];
            $bindings = [...$bindings, ...$e['bindings']];
        }

        return ['sql' => $sql.' end)', 'bindings' => $bindings];
    }

    /** @return array{sql: string, bindings: list<mixed>} */
    private function func(FuncCall $node, callable $resolveField): array
    {
        if (in_array($node->name, ExpressionParser::AGGREGATES, true)) {
            // Defense in depth — the parser already refuses these.
            $this->fail($node, "Aggregate function '{$node->name}' is not allowed in expressions; define a metric with this aggregation instead.");
        }

        $args = array_map(fn (Node $arg) => $this->compile($arg, $resolveField), $node->args);
        $sqls = array_column($args, 'sql');
        $bindings = array_merge(...[[], ...array_column($args, 'bindings')]);

        switch ($node->name) {
            case 'concat':
                return self::spliceThrough(fn (string ...$parts) => $this->dialect->concatSql($parts), $args);

            case 'length':
                // mysql and clickhouse LENGTH() both count BYTES; CHAR_LENGTH()
                // counts characters like pgsql/sqlite LENGTH() do (on
                // clickhouse CHAR_LENGTH is the documented alias of
                // lengthUTF8).
                $fn = in_array($this->dialect->name(), ['mysql', 'clickhouse'], true)
                    ? 'char_length'
                    : 'length';

                return ['sql' => $fn.'('.$sqls[0].')', 'bindings' => $bindings];

            case 'round':
                if (count($args) === 2) {
                    // pgsql only has round(numeric, int); the semantic number
                    // cast is applied on every engine for identical behavior.
                    $casted = self::spliceThrough(
                        fn (string $e) => $this->dialect->castSql($e, 'number'),
                        [$args[0]],
                    );

                    return [
                        'sql' => 'round('.$casted['sql'].', '.$args[1]['sql'].')',
                        'bindings' => [...$casted['bindings'], ...$args[1]['bindings']],
                    ];
                }

                return ['sql' => 'round('.$sqls[0].')', 'bindings' => $bindings];

            case 'floor':
            case 'ceil':
                if ($this->dialect->name() === 'sqlite') {
                    // sqlite math functions are a compile-time option; this
                    // CAST/CASE form works everywhere. The operand is spliced
                    // three times (bindings duplicated in occurrence order).
                    $template = $node->name === 'floor'
                        ? fn (string $x) => "(cast($x as integer) - (case when $x < cast($x as integer) then 1 else 0 end))"
                        : fn (string $x) => "(cast($x as integer) + (case when $x > cast($x as integer) then 1 else 0 end))";

                    return self::spliceThrough($template, [$args[0]]);
                }

                return ['sql' => $node->name.'('.$sqls[0].')', 'bindings' => $bindings];

            case 'coalesce':
            case 'nullif':
            case 'abs':
            case 'lower':
            case 'upper':
            case 'trim':
            case 'substr':
                return ['sql' => $node->name.'('.implode(', ', $sqls).')', 'bindings' => $bindings];
        }

        // Defense in depth — the parser only emits allowlisted names.
        $this->fail($node, "Unknown function '{$node->name}'.");
    }

    private function fail(Node $node, string $message): never
    {
        throw new ApiException(
            ErrorCodes::DATASET_INVALID_EXPRESSION,
            $message,
            422,
            ['line' => $node->line, 'col' => $node->col, 'token' => null],
        );
    }
}
