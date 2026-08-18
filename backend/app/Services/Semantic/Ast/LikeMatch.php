<?php

namespace App\Services\Semantic\Ast;

/**
 * `expr [not] like pattern`. The pattern is a user-authored LIKE pattern:
 * wildcards are the author's responsibility here (unlike FilterCompiler's
 * contains/starts_with/ends_with, which escape the bound value).
 */
final class LikeMatch extends Node
{
    public function __construct(
        public readonly Node $expr,
        public readonly Node $pattern,
        public readonly bool $negated,
        int $line,
        int $col,
    ) {
        parent::__construct($line, $col);
    }

    public function children(): array
    {
        return [$this->expr, $this->pattern];
    }
}
