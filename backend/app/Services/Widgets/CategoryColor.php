<?php

namespace App\Services\Widgets;

/** Order-independent automatic categorical colors. Mirror of shared/blocks/category-color.ts. */
final class CategoryColor
{
    public static function token(string $label): string
    {
        // FNV-1a over UTF-8 bytes, unsigned 32-bit. No locale/case normalization:
        // differently named categories remain distinct; palette collisions are possible.
        $hash = 2166136261;
        for ($i = 0, $length = strlen($label); $i < $length; $i++) {
            $hash = (($hash ^ ord($label[$i])) * 16777619) & 0xFFFFFFFF;
        }

        return 'var(--c-'.(($hash % 6) + 1).')';
    }
}
