<?php

namespace App\Services\Semantic\Ast;

/** `date_diff(unit, a, b)` = a - b in whole calendar units (day|month|year). */
final class DateDiffExpr extends Node
{
    public function __construct(
        public readonly string $unit,
        public readonly Node $a,
        public readonly Node $b,
        int $line,
        int $col,
    ) {
        parent::__construct($line, $col);
    }

    public function children(): array
    {
        return [$this->a, $this->b];
    }
}
