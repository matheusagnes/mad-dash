<?php

namespace App\Services\Semantic\Ast;

final class NullLit extends Node
{
    public function children(): array
    {
        return [];
    }
}
