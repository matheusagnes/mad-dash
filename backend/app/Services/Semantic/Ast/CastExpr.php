<?php

namespace App\Services\Semantic\Ast;

/** `cast(expr as number|text|date)` — type validated at parse time. */
final class CastExpr extends Node
{
    public function __construct(
        public readonly Node $expr,
        public readonly string $type,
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
