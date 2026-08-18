<?php

namespace App\Services\Semantic\Ast;

/** Unary minus ('-') or logical negation ('not'). */
final class UnaryOp extends Node
{
    public function __construct(
        public readonly string $op,
        public readonly Node $operand,
        int $line,
        int $col,
    ) {
        parent::__construct($line, $col);
    }

    public function children(): array
    {
        return [$this->operand];
    }
}
