<?php

namespace App\Services\Semantic\Ast;

final class StringLit extends Node
{
    public function __construct(
        public readonly string $value,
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
