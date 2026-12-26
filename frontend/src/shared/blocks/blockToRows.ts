// Derives the TABULAR form of an already-rendered block (no extra request) —
// feeds the "Data" tab of the fullscreen dashboard and the EXPORT (xlsx/csv).
// Numbers stay as number (the xlsx writer emits a real numeric cell); whoever
// needs a string (table render) converts at the edge.
// Types without an obvious tabular form (callout/badges/confirm/dashboard) → null.

import { formatNumber, isNameFormat } from './format';
import { placeName } from './brazil-map';
import { gaps } from './gaps';
import { named } from './names';
import { blockTexts } from './texts';
import type { BadgeItem, Block, PivotBlock, TreeNode } from './types';

export type Cell = string | number;

function pivotToRows(block: PivotBlock): { headers: string[]; rows: Cell[][] } {
  const multi = block.measures.length > 1;
  const groups = block.colHeaders.length ? block.colHeaders : [[]];
  const n = (v: number | null): Cell => (v == null ? '' : v);
  const colLabel = (path: string[], label: string) => {
    const g = path.join(' / ');
    if (!g) return label;
    return multi ? `${g} — ${label}` : g;
  };

  const headers = [
    ...block.rowFields,
    ...groups.flatMap((p) => block.measures.map((m) => colLabel(p, m.label))),
  ];
  const hasTotalColumns = block.rowTotals !== undefined || block.grandTotal !== undefined;
  if (hasTotalColumns) {
    headers.push(...block.measures.map((m) => (multi ? `Total — ${m.label}` : 'Total')));
  }

  const rows: Cell[][] = block.rowHeaders.map((h, i) => {
    const out: Cell[] = [...h, ...block.cells[i].map(n)];
    if (hasTotalColumns)
      out.push(...(block.rowTotals?.[i] ?? block.measures.map(() => null)).map(n));
    return out;
  });

  if (block.colTotals !== undefined || block.grandTotal !== undefined) {
    const total: Cell[] = [
      ...block.rowFields.map((_, i) => (i === 0 ? 'Total' : '')),
      ...(block.colTotals ?? groups.flatMap(() => block.measures.map(() => null))).map(n),
    ];
    if (hasTotalColumns) {
      total.push(...(block.grandTotal ?? block.measures.map(() => null)).map(n));
    }
    rows.push(total);
  }

  return { headers, rows };
}

/** One row for each of the smallest groups, with the names of the ones around it. */
function treeToRows(nodes: TreeNode[], unit: string): { headers: string[]; rows: Cell[][] } {
  const rows: Cell[][] = [];
  const walk = (list: TreeNode[], path: string[]) => {
    for (const node of list) {
      const at = [...path, node.label];
      if (node.children) walk(node.children, at);
      else rows.push([...at, node.value]);
    }
  };
  walk(nodes, []);
  return { headers: [...(rows[0] ?? []).slice(1).map(() => ''), unit], rows };
}

export function blockToRows(sent: Block): { headers: string[]; rows: Cell[][] } | null {
  const block = named(sent);
  const s = (v: unknown): Cell => (v == null ? '' : typeof v === 'number' ? v : String(v));
  switch (block.type) {
    case 'table':
      return {
        headers: block.columns.map((c) => c.label),
        rows: block.rows.map((r) =>
          block.columns.map((c) => {
            const v = r[c.key];
            if (typeof v === 'number' && isNameFormat(c.format)) return formatNumber(v, c.format);
            return typeof v === 'object' && v !== null ? (v as BadgeItem).label : s(v);
          }),
        ),
      };
    case 'kpis':
      return {
        headers: ['', ''],
        rows: block.items.flatMap((k) => [
          [k.label, k.value + (k.delta ? ` (${k.delta})` : '')],
          ...(k.comparisons ?? []).map((c) => [`${k.label}: ${c.label}`, c.value]),
        ]),
      };
    case 'bar':
    case 'donut':
    case 'pie':
      return {
        headers: ['', block.unit ?? ''],
        rows: block.data.map((d) => [d.label, s(d.value)]),
      };
    case 'line':
    case 'area':
      return {
        headers: ['', ...block.series.map((sr) => sr.name)],
        rows: block.xLabels.map((x, i) => [
          x,
          ...block.series.map((sr) => s(gaps(sr.points, sr.missing)[i])),
        ]),
      };
    case 'bars':
      return {
        headers: ['', ...block.series.map((sr) => sr.name)],
        rows: block.categories.map((c, i) => [
          c,
          ...block.series.map((sr) => s(gaps(sr.values, sr.missing)[i])),
        ]),
      };
    case 'combo':
      return {
        headers: ['', ...block.bars.map((b) => b.name), ...block.lines.map((l) => l.name)],
        rows: block.categories.map((c, i) => [
          c,
          ...block.bars.map((b) => s(gaps(b.values, b.missing)[i])),
          ...block.lines.map((l) => s(gaps(l.points, l.missing)[i])),
        ]),
      };
    case 'scatter':
      return {
        headers: ['', block.xLabel ?? 'x', block.yLabel ?? 'y'],
        rows: block.points.map((p, i) => [p.label ?? `#${i + 1}`, p.x, p.y]),
      };
    case 'heatmap':
      return {
        headers: ['', ...block.xLabels],
        rows: block.yLabels.map((y, yi) => [y, ...block.values[yi].map((v) => s(v))]),
      };
    case 'calendar':
      return {
        headers: ['', block.unit ?? ''],
        rows: block.days.map((d) => [d.date, d.value]),
      };
    case 'waterfall':
      return {
        headers: ['', block.unit ?? ''],
        rows: [
          ...block.steps.map((st): Cell[] => [st.label, st.value]),
          [block.totalLabel || blockTexts().total, block.total],
        ],
      };
    case 'radar':
      return {
        headers: ['', ...block.series.map((sr) => sr.name)],
        rows: block.categories.map((c, i) => [
          c,
          ...block.series.map((sr) => s(gaps(sr.values, sr.missing)[i])),
        ]),
      };
    case 'treemap':
    case 'sunburst':
      return treeToRows(block.nodes, block.unit ?? '');
    case 'sankey':
      return {
        headers: ['', '', block.unit ?? ''],
        rows: block.links.map((l) => [l.from, l.to, l.value]),
      };
    case 'boxplot': {
      const texts = blockTexts();
      return {
        headers: ['', texts.rows, texts.low, texts.q1, texts.median, texts.q3, texts.high],
        rows: block.boxes.map((b) => [b.label, b.count, b.low, b.q1, b.median, b.q3, b.high]),
      };
    }
    case 'gantt':
      return {
        headers: ['', '', blockTexts().from, blockTexts().to],
        rows: block.tasks.map((x) => [x.label, x.group ?? '', x.start, x.end ?? '']),
      };
    case 'map_br':
      return {
        headers: [block.region ? '' : 'UF', block.unit ?? ''],
        rows: block.data.map((d) => [placeName(d), d.value]),
      };
    case 'map_points':
      return {
        headers: ['', block.unit ?? ''],
        rows: block.pins.map((pin) => [pin.label, pin.value ?? pin.count ?? '']),
      };
    case 'funnel':
    case 'stages':
      // The annotations are DERIVED from these very values — exporting them
      // would ship the same number twice, once as a ratio.
      return {
        headers: ['', block.unit ?? ''],
        rows: block.steps.map((st) => [st.label, s(st.value)]),
      };
    case 'progress':
      return {
        headers: ['', ''],
        rows: block.items.map((it) => [
          it.label,
          it.max != null ? `${it.value} / ${it.max}` : s(it.value),
        ]),
      };
    case 'gauge':
      if (block.goal)
        return {
          headers: ['', block.unit ?? '', 'from', 'to'],
          rows: [
            [
              block.label ?? '',
              `${block.value} / ${block.goal.target}`,
              block.goal.from,
              block.goal.to,
            ],
          ],
        };
      return {
        headers: ['', block.unit ?? ''],
        rows: [[block.label ?? '', `${block.value} / ${block.max}`]],
      };
    case 'trend':
      // The SERIES is the exportable form (the big number is just its tail);
      // bucket labels when they exist, positional indexes otherwise.
      return {
        headers: ['', block.unit ?? ''],
        rows: gaps(block.points, block.missing).map((p, i) => [
          block.xLabels?.[i] ?? `#${i + 1}`,
          s(p),
        ]),
      };
    case 'list':
      return {
        headers: ['', '', ''],
        rows: block.items.map((it) => [it.title, it.sub ?? '', it.right ?? it.badge?.label ?? '']),
      };
    case 'timeline':
      return {
        headers: ['', '', ''],
        rows: block.items.map((it) => [it.time ?? '', it.title, it.sub ?? '']),
      };
    case 'detail':
      return {
        headers: ['', ''],
        rows: block.items.map((it) => [it.label, it.value]),
      };
    case 'pivot':
      // Flattened export: one column per (column group × measure) + optional
      // row-total columns + optional "Total" footer row. Subtotal rows are NOT
      // exported (they would double-count on re-aggregation in a spreadsheet).
      return pivotToRows(block);
    default:
      return null;
  }
}
