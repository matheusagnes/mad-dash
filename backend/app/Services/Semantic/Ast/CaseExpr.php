<?php

namespace App\Services\Semantic\Ast;

/** Searched CASE: `case when cond then result … [else result] end`. */
final class CaseExpr extends Node
{
    /** @param  list<array{0: Node, 1: Node}>  $whens  [condition, result] pairs */
    public function __construct(
        public readonly array $whens,
        public readonly ?Node $else,
        int $line,
        int $col,
    ) {
        parent::__construct($line, $col);
    }

    public function children(): array
    {
        $children = [];

        foreach ($this->whens as [$cond, $result]) {
            $children[] = $cond;
            $children[] = $result;
        }

        if ($this->else !== null) {
            $children[] = $this->else;
        }

        return $children;
    }
}
