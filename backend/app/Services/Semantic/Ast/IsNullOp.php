<?php

namespace App\Services\Semantic\Ast;

/** `expr is [not] null`. */
final class IsNullOp extends Node
{
    public function __construct(
        public readonly Node $expr,
        public readonly bool $negated,
        int $line,
        int $col,
    ) {
        parent::__construct($line, $col);
    }

    public function children(): array
    {
        return [$this->expr];
    }
}
