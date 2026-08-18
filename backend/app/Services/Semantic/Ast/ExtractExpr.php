<?php

namespace App\Services\Semantic\Ast;

/** `extract(unit, expr)` — unit validated at parse time. */
final class ExtractExpr extends Node
{
    public function __construct(
        public readonly string $unit,
        public readonly Node $expr,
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
