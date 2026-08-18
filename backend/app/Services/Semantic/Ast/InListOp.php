<?php

namespace App\Services\Semantic\Ast;

/** `expr [not] in (item, …)` — the list is never empty (parser enforces). */
final class InListOp extends Node
{
    /** @param  list<Node>  $items */
    public function __construct(
        public readonly Node $expr,
        public readonly array $items,
        public readonly bool $negated,
        int $line,
        int $col,
    ) {
        parent::__construct($line, $col);
    }

    public function children(): array
    {
        return [$this->expr, ...$this->items];
    }
}
