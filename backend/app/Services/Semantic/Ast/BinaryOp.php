<?php

namespace App\Services\Semantic\Ast;

/** Arithmetic (+ - * / %), comparison (= <> < <= > >=) or logical (and/or). */
final class BinaryOp extends Node
{
    public function __construct(
        public readonly string $op,
        public readonly Node $left,
        public readonly Node $right,
        int $line,
        int $col,
    ) {
        parent::__construct($line, $col);
    }

    public function children(): array
    {
        return [$this->left, $this->right];
    }
}
