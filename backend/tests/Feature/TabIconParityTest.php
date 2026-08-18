<?php

namespace Tests\Feature;

use App\Services\Dashboards\LayoutSanitizer;
use Tests\TestCase;

/**
 * The tab-icon allowlist exists TWICE — once in the sanitizer (what the server
 * accepts) and once in frontend/src/shared/icons/tab-icons.ts (what any of the
 * three entries can actually draw). They must stay identical: a name the
 * server accepts but the client cannot draw renders an invisible tab icon, and
 * a name the client offers but the server rejects silently loses the user's
 * choice on save.
 *
 * Same precedent as ErrorCodesDocTest: read the other side and compare.
 */
class TabIconParityTest extends TestCase
{
    private const SOURCE = __DIR__.'/../../../frontend/src/shared/icons/tab-icons.ts';

    public function test_the_allowlists_match_name_for_name_and_in_order(): void
    {
        $this->assertFileExists(self::SOURCE);

        $source = (string) file_get_contents(self::SOURCE);

        $this->assertSame(
            1,
            preg_match('/export const TAB_ICONS = \[(.*?)\] as const;/s', $source, $m),
            'TAB_ICONS was renamed or reshaped in tab-icons.ts.',
        );

        preg_match_all("/'([a-z0-9-]+)'/", $m[1], $names);

        $this->assertSame(
            LayoutSanitizer::TAB_ICONS,
            $names[1],
            'LayoutSanitizer::TAB_ICONS and tab-icons.ts::TAB_ICONS drifted.',
        );
    }

    public function test_every_allowed_name_has_path_data_on_the_client(): void
    {
        $source = (string) file_get_contents(self::SOURCE);

        $this->assertSame(
            1,
            preg_match('/TAB_ICON_PATHS: Record<TabIcon, string\[\]> = \{(.*?)\n\};/s', $source, $m),
            'TAB_ICON_PATHS was renamed or reshaped in tab-icons.ts.',
        );

        foreach (LayoutSanitizer::TAB_ICONS as $icon) {
            $this->assertMatchesRegularExpression(
                "/(^|\n)\s*'?".preg_quote($icon, '/')."'?:\s*\[/",
                $m[1],
                "Icon \"{$icon}\" is allowed but has no path data — it would render as nothing.",
            );
        }
    }
}
