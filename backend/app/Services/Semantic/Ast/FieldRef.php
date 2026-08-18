<?php

namespace App\Services\Semantic\Ast;

/** A reference to a dataset field by name — never a raw column. */
final class FieldRef extends Node
{
    public function __construct(
        public readonly string $name,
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
