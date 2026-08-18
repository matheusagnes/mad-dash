<?php

namespace App\Services\Semantic\Ast;

/**
 * Base class for calculated-field expression AST nodes. Nodes are immutable
 * value objects carrying their source position (1-based line/col) for error
 * reporting. Identifiers in expressions are ALWAYS dataset field references
 * (FieldRef) — the AST never holds raw column names.
 */
abstract class Node
{
    public function __construct(
        public readonly int $line,
        public readonly int $col,
    ) {}

    /** @return list<Node> */
    abstract public function children(): array;

    /** Distinct referenced dataset field names, in first-seen order. @return list<string> */
    public function fieldRefs(): array
    {
        $refs = [];
        $this->collectFieldRefs($refs);

        return array_keys($refs);
    }

    /** @param  array<string, true>  $refs */
    protected function collectFieldRefs(array &$refs): void
    {
        if ($this instanceof FieldRef) {
            $refs[$this->name] = true;
        }

        foreach ($this->children() as $child) {
            $child->collectFieldRefs($refs);
        }
    }
}
