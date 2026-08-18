<?php

namespace Tests\Unit\Dashboards;

use App\Services\Dashboards\LayoutDoc;
use PHPUnit\Framework\TestCase;

/**
 * `normalize()` is what lets the API answer ONE layout shape while storage
 * keeps both forever. It must be lossless in both directions: a legacy bare
 * list IS `{tabs: [], items: [...]}` — no tabs declared means one implicit tab
 * — and a current document must come back unchanged.
 */
class LayoutDocTest extends TestCase
{
    private const ITEM = ['widget' => 'w1', 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4];

    public function test_a_legacy_bare_list_becomes_a_tabless_document(): void
    {
        $this->assertSame(
            ['tabs' => [], 'items' => [self::ITEM]],
            LayoutDoc::normalize([self::ITEM]),
        );
    }

    public function test_a_current_document_survives_unchanged(): void
    {
        $doc = [
            'tabs' => [['id' => 'ov', 'title' => 'Visão geral']],
            'items' => [
                self::ITEM + ['tabId' => 'ov'],
                ['kind' => 'text', 'id' => 'n1', 'x' => 0, 'y' => 4, 'w' => 12, 'h' => 2, 'text' => '## Oi'],
            ],
        ];

        $this->assertSame($doc, LayoutDoc::normalize($doc));
    }

    /** Nothing stored, a null column, or junk: the same empty document. */
    public function test_every_empty_input_normalizes_to_the_same_document(): void
    {
        foreach ([null, [], ['tabs' => [], 'items' => []], 'nonsense', 42] as $input) {
            $this->assertSame(['tabs' => [], 'items' => []], LayoutDoc::normalize($input));
        }
    }

    /** A document declaring only tabs keeps them and reports no items. */
    public function test_a_document_with_tabs_but_no_items_keeps_the_tabs(): void
    {
        $this->assertSame(
            ['tabs' => [['id' => 'a', 'title' => 'A']], 'items' => []],
            LayoutDoc::normalize(['tabs' => [['id' => 'a', 'title' => 'A']]]),
        );
    }

    /** Normalizing twice changes nothing — the read path may run either way. */
    public function test_normalize_is_idempotent(): void
    {
        $once = LayoutDoc::normalize([self::ITEM]);

        $this->assertSame($once, LayoutDoc::normalize($once));
    }
}
