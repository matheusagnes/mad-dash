<?php

namespace App\Mcp\Resources;

use App\Models\Widget;
use App\Services\Widgets\BlockBuilder;
use Laravel\Mcp\Request;
use Laravel\Mcp\Response;
use Laravel\Mcp\Server\Attributes\Description;
use Laravel\Mcp\Server\Attributes\MimeType;
use Laravel\Mcp\Server\Attributes\Uri;
use Laravel\Mcp\Server\Resource;

/**
 * The widget spec contract, for an agent that has never seen this codebase.
 *
 * Without it the model invents visualization types and map keys, and burns
 * turns on validation errors. The type list is read from BlockBuilder::TYPES
 * rather than retyped, so a new visualization cannot silently go undocumented
 * — a parity test asserts every type in that constant appears below.
 */
#[Uri('mad-dash://reference/widget-spec')]
#[MimeType('text/markdown')]
#[Description('How to write a widget spec: kinds, per-type column mapping, and the visualization catalog.')]
class WidgetSpecReference extends Resource
{
    public function handle(Request $request): Response
    {
        $kinds = implode(', ', Widget::KINDS);
        $types = implode(', ', BlockBuilder::TYPES);
        $chartTypes = implode(', ', BlockBuilder::CHART_TYPES);

        return Response::text(<<<MARKDOWN
        # Widget spec

        A widget is `{name, kind, spec}` plus a source. `kind` is one of: {$kinds}.

        Validate every spec with `preview_widget` before saving. The error tells you
        which field is wrong; guessing twice costs more than previewing once.

        ## kind = sql

        ```json
        {
          "sql": "SELECT country, SUM(total) AS revenue FROM orders GROUP BY 1 ORDER BY 2 DESC",
          "params": [],
          "map": { "labelCol": "country", "valueCol": "revenue" },
          "display": { "type": "bar", "style": { "title": "Revenue by country" } },
          "limit": 1000
        }
        ```

        One read-only statement. `:name` placeholders must each be declared in
        `params` as `{name, type, default?, required?}` — declared-but-unused and
        used-but-undeclared are both rejected. Needs `dataSourceUlid`.

        ## kind = model

        ```json
        {
          "query": {
            "dimensions": [{ "field": "country" }],
            "metrics": ["revenue"],
            "filters": [], "orderBy": [], "limit": 100
          },
          "display": { "type": "bar", "style": {} }
        }
        ```

        `field` and metric names are DATASET names (see `get_dataset`), never raw
        columns. A date dimension takes `bucket`: day|week|month|quarter|year.
        Needs `datasetUlid`; `map` is optional (the server auto-maps).

        ## kind = pivot

        ```json
        {
          "pivot": { "rows": [{"field":"country"}], "cols": [], "values": [{"metric":"revenue"}], "filters": [] },
          "display": { "style": {} }
        }
        ```

        Needs `datasetUlid`. 1–3 row dimensions, 0–2 column dimensions, 1–5 values.

        ## display.type — the whole catalog

        {$types}

        Drawn by a chart engine (and therefore PNG-exportable): {$chartTypes}.
        The rest are DOM renderers.

        ## map, per display type

        Omit `map` entirely to let the server infer it from the result column types.

        | type | map |
        |---|---|
        | bar, donut, funnel, progress, stages | `{labelCol, valueCol, colorCol?}` |
        | bars, combo | `{labelCol, series: [{name, col}]}` |
        | line, area | `{xCol, series: [{name, col}]}` |
        | trend | `{xCol, valueCol}` — xCol must be temporal |
        | kpis | `{items: [{label, col, subCol?, deltaCol?}]}` |
        | gauge | `{valueCol, maxCol?}` |
        | scatter | `{xCol, yCol, sizeCol?, labelCol?, colorCol?}` |
        | table | `{columns: [{key, label}]}` — or omit for every result column |
        | list | `{titleCol, subCol?, rightCol?}` |

        ## display.style — presentation, never data

        Common: `title`, `unit`, `format` `{kind: number|currency|percent, currency?, decimals?, compact?}`.

        Per type, the useful ones:

        - **trend** — `variant: "kpi"` (executive card: uppercase title, delta pill,
          sparkline at the bottom), `spark: line|area|none`, `accent` (a CSS color;
          prefer `var(--c-1)`…`var(--c-6)` so dark mode follows), `caption`, `info`,
          `invert` (a rise is bad).
        - **kpis** — `variant: "boxed"`, `columns` 1–6, `emptyText`.
        - **stages** — an ordered ladder with the movement between steps annotated:
          `annotate` is `ratio|pct|delta|off`, either one value for every gap or a
          list aligned with the gaps; `stageNotes` adds a caption per gap;
          `widthMode: ladder|value`, `indentPct` 0–20.
        - **table** — `groupBy` (band header rows), `totals: [col]` (subtotals),
          `grandTotal`, `align: {col: left|right}`.
        - **bars** — `stacked`, `horizontal`. **gauge** — `min`, `max`, `zones`.
        - **combo** — `comboRoles: {col: bar|line}`, `dualAxis`.
        - Any list-shaped type — `colors: ["var(--c-1)", …]` cycles per item or series.

        ## display.drill — click behavior

        `{enabled, mode: filter|dashboard|url, emit: [{from, as}], target: {...}}`.
        `emit` is REQUIRED for kind=sql (result columns are unknown at save time).
        MARKDOWN);
    }
}
