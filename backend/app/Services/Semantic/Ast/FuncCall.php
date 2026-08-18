<?php

namespace App\Services\Semantic\Ast;

/** Allowlisted function call (cast/extract/date_diff have dedicated nodes). */
final class FuncCall extends Node
{
    /** @param  list<Node>  $args */
    public function __construct(
        public readonly string $name,
        public readonly array $args,
        int $line,
        int $col,
    ) {
        parent::__construct($line, $col);
    }

    public function children(): array
    {
        return $this->args;
    }
}
