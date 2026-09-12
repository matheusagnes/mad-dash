<?php

namespace App\Services\Widgets;

use App\Models\Widget;

/** Only author-declared reader text, taken from the exact spec being rendered. */
final class ReaderNotes
{
    public static function forWidget(Widget $widget): array
    {
        $notes = $widget->spec['display']['style']['readerNotes'] ?? [];
        $out = [];
        foreach (['definition' => 2000, 'source' => 300] as $key => $limit) {
            $value = is_array($notes) ? ($notes[$key] ?? null) : null;
            if (is_string($value) && trim($value) !== '') {
                $out[$key] = mb_substr(trim($value), 0, $limit);
            }
        }

        return $out;
    }
}
