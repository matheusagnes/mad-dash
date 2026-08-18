<?php

namespace App\Services\Semantic\Ast;

final class NumberLit extends Node
{
    public function __construct(
        public readonly int|float $value,
        int $line,
        int $col,
    ) {
        parent::__construct($line, $col);
    }

    public function children(): array
    {
        return [];
    }
}
