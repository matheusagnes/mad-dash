<?php

namespace App\Mcp\Resources;

use App\Services\Dashboards\DashboardService;
use App\Services\Dashboards\LayoutSanitizer;
use Laravel\Mcp\Request;
use Laravel\Mcp\Response;
use Laravel\Mcp\Server\Attributes\Description;
use Laravel\Mcp\Server\Attributes\MimeType;
use Laravel\Mcp\Server\Attributes\Uri;
use Laravel\Mcp\Server\Resource;

/**
 * The layout document, with its real caps read from LayoutSanitizer rather
 * than retyped — an agent that knows the limits does not have to discover them
 * by being rejected.
 */
#[Uri('mad-dash://reference/dashboard-layout')]
#[MimeType('text/markdown')]
#[Description('The dashboard layout document: tabs, grid geometry, text cards, per-card style and global filters.')]
class DashboardLayoutReference extends Resource
{
    public function handle(Request $request): Response
    {
        $icons = implode(', ', LayoutSanitizer::TAB_ICONS);
        $variants = implode('|', LayoutSanitizer::TEXT_VARIANTS);
        $tones = implode('|', LayoutSanitizer::TEXT_TONES);
        $filterTypes = implode(', ', LayoutSanitizer::FILTER_TYPES);
        $intervals = implode(', ', DashboardService::REFRESH_INTERVALS);
        $maxItems = LayoutSanitizer::MAX_LAYOUT_ITEMS;
        $maxTabs = LayoutSanitizer::MAX_TABS;
        $maxFilters = LayoutSanitizer::MAX_FILTERS;
        $maxText = LayoutSanitizer::MAX_TEXT_LENGTH;

        return Response::text(<<<MARKDOWN
        # Dashboard layout

        `update_dashboard` REPLACES this document. Read the current one with
        `get_dashboard`, edit it, send it whole — or pass `addWidgetUlid` to append
        a single widget and let the server place it.

        ```json
        {
          "tabs": [{ "id": "tab-vendas", "title": "Vendas", "icon": "shopping-cart" }],
          "items": [
            { "kind": "widget", "widget": "<ulid>", "x": 0, "y": 0, "w": 6, "h": 4, "tabId": "tab-vendas" },
            { "kind": "text", "id": "t1", "variant": "heading", "text": "ANALÍTICO",
              "x": 0, "y": 4, "w": 12, "h": 1, "tabId": "tab-vendas" }
          ]
        }
        ```

        ## Grid

        12 columns. `x` 0–11, `w` 1–12, `h` 1–40, `y` >= 0. Cards compact upward, so
        leaving gaps in `y` is harmless. A comfortable widget is `w: 6, h: 4`; a KPI
        card `w: 3, h: 3`; a full-width heading `w: 12, h: 1`.

        ## Tabs

        `tabs: []` means one implicit tab and no tab bar — that is the right shape for
        a simple dashboard. Up to {$maxTabs} tabs. An item with no `tabId` falls to the
        first tab. Allowed `icon` values: {$icons}.

        ## Text cards — `kind: "text"`

        `variant` is {$variants}:

        - `text` — a boxed markdown note.
        - `heading` — a section rule (small tracked label + hairline). Use these to
          separate rows of cards instead of inventing spacing.
        - `callout` — a banner. Takes `tone` ({$tones}) and an optional `title`.

        ## Per-card style — `items[].style`

        An override that applies to THIS placement only, leaving the widget itself
        untouched: `{accent, variant, spark, columns, hideTitle}`. This is how a row of
        five KPI cards gets five different colors without cloning the widget five
        times. `hideTitle` drops the cell header so a `variant: "kpi"` trend card can
        draw its own.

        ## Global filters — `filters`

        `[{key, label, type, multiple?, options?, default?, required?}]`, type one of:
        {$filterTypes}. Bind a filter to a card with
        `items[].bindings: {filterKey: {target: "field"|"param"|"ignore", field?, param?, op?}}`.

        ## Caps

        {$maxItems} items per dashboard, {$maxTabs} tabs, {$maxFilters} filters,
        {$maxText} characters per text card.

        ## Auto-refresh

        `refreshIntervalS` is one of {$intervals} seconds; 0 or anything else turns it off.
        MARKDOWN);
    }
}
