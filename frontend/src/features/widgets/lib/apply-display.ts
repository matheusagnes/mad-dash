/**
 * Tier B of the 2-tier preview: pure, client-side display application on an
 * already-built block — zero network.
 *
 * convertBlockType() mirrors the semantics of the server exactly
 * (apply-display.test.ts pins its answers):
 *  - label+value family: bar ↔ donut ↔ funnel ↔ progress
 *  - time-series family: line ↔ area, and (single-series only) → bar/donut
 *  - the rebuilt block goes through the SAME contract validator the server
 *    uses (validateBlock, a byte-for-byte contract) —
 *    e.g. donut drops `unit`, area drops dashed/area flags, progress items
 *    gain max = max(values);
 *  - any impossible conversion (unknown family, multi-series → label+value)
 *    returns the original block untouched (fail-safe).
 *
 * applyDisplay() = convert + re-apply the style-derived block fields
 * (title/unit/stacked/…) the way engine/block would on the next server build,
 * so style edits reflect instantly without a refetch.
 */
import { validateBlock } from '@/shared/blocks/contract/validate';
import type { Block, TableColumn } from '@/shared/blocks/types';
import type { BlockType, DisplayStyle, FormatDescriptor, WidgetDisplay } from '../types';

const LABEL_VALUE = ['bar', 'donut', 'pie', 'funnel', 'progress', 'stages'] as const;
const SERIES = ['line', 'area'] as const;

type LabelValuePair = { label: string; value: number };

function isLabelValue(type: string): boolean {
  return (LABEL_VALUE as readonly string[]).includes(type);
}
function isSeries(type: string): boolean {
  return (SERIES as readonly string[]).includes(type);
}

/** Mirror of engine/block. */
export function allowedDisplayTypes(baseType: string, block?: Block | null): string[] {
  if (isLabelValue(baseType)) return [...LABEL_VALUE];
  if (isSeries(baseType)) {
    if (block && 'series' in block && Array.isArray(block.series) && block.series.length !== 1) {
      return [...SERIES];
    }
    return ['line', 'area', 'bar', 'donut', 'pie'];
  }
  return [];
}

/** Whether switching baseType → target is a pure display (Tier B) move. */
export function isDisplayOnlySwitch(baseType: BlockType, target: BlockType): boolean {
  if (baseType === target) return true;
  return allowedDisplayTypes(baseType).includes(target);
}

/** Single series → (xLabel, point) pairs; multi-series does not convert. */
function seriesPairs(block: Block): LabelValuePair[] | null {
  if (!('series' in block) || !('xLabels' in block)) return null;
  const series = block.series;
  const labels = block.xLabels;
  if (!Array.isArray(series) || series.length !== 1 || !Array.isArray(labels)) return null;
  const points = series[0]?.points;
  if (!Array.isArray(points)) return null;
  const out: LabelValuePair[] = [];
  labels.slice(0, points.length).forEach((label, i) => {
    out.push({ label: String(label), value: Number(points[i]) });
  });
  return out.length ? out : null;
}

/** Mirror of engine/block. */
function labelValuePairs(block: Block): LabelValuePair[] | null {
  let rows: unknown;
  switch (block.type) {
    case 'bar':
    case 'donut':
    case 'pie':
      rows = block.data;
      break;
    case 'funnel':
    case 'stages':
      rows = block.steps;
      break;
    case 'progress':
      rows = block.items;
      break;
    case 'line':
    case 'area':
      return seriesPairs(block);
    default:
      return null;
  }
  if (!Array.isArray(rows)) return null;
  const out: LabelValuePair[] = [];
  for (const r of rows) {
    if (
      r !== null &&
      typeof r === 'object' &&
      'label' in r &&
      'value' in r &&
      typeof (r as { value: unknown }).value === 'number' &&
      Number.isFinite((r as { value: number }).value)
    ) {
      out.push({
        label: String((r as { label: unknown }).label),
        value: (r as { value: number }).value,
      });
    }
  }
  return out.length ? out : null;
}

/**
 * Between-step annotations, mirroring backend/engine/block exactly.
 *
 * The server is the source of truth for what SHIPS in a block (so alerts and
 * CSV see the same numbers a viewer does); this re-derivation exists so a
 * live preview reflects an `annotate` change without a refetch. Same formula,
 * pinned by apply-display.test.ts — if the two ever
 * disagree, the same widget renders different numbers in the builder and on
 * the dashboard.
 *
 * A zero baseline yields NO entry: an undefined ratio must never read as 0%.
 */
function stageAnnotations(
  steps: LabelValuePair[],
  style: DisplayStyle,
  format: Record<string, unknown> | undefined,
): Array<Record<string, unknown>> {
  const raw = style.annotate;
  if (raw === undefined || raw === 'off') return [];
  const kinds = Array.isArray(raw) ? raw : null;
  const notes = Array.isArray(style.stageNotes) ? style.stageNotes : [];
  const invert = style.invert === true;

  const out: Array<Record<string, unknown>> = [];
  for (let i = 0; i < steps.length - 1; i++) {
    const kind = kinds === null ? raw : (kinds[i] ?? 'off');
    if (kind !== 'ratio' && kind !== 'pct' && kind !== 'delta') continue;

    const prev = steps[i]?.value;
    const next = steps[i + 1]?.value;
    if (typeof prev !== 'number' || typeof next !== 'number') continue;

    let value: number | null;
    if (kind === 'ratio') value = prev === 0 ? null : round((next / prev) * 100, 2);
    else if (kind === 'pct')
      value = prev === 0 ? null : round(((next - prev) / Math.abs(prev)) * 100, 2);
    else value = round(next - prev, 6);
    if (value === null) continue;

    // 'ratio' compares against 100% (parity), the other two against 0.
    const baseline = kind === 'ratio' ? 100 : 0;
    const dir = value > baseline ? 'up' : value < baseline ? 'down' : null;

    // A delta is a real quantity and takes the block's descriptor. A ratio/pct
    // is ALREADY a percentage NUMBER (the deltaPct convention), so it carries
    // no percent descriptor — Intl would scale it a second time.
    const entry: Record<string, unknown> = { after: i, kind, value };
    if (kind === 'delta' && format) entry.format = format;
    if (dir !== null) {
      entry.dir = dir;
      entry.tone = (dir === 'up') === !invert ? 'pos' : 'neg';
    }
    const note = notes[i];
    if (typeof note === 'string' && note !== '') entry.note = note;

    out.push(entry);
  }
  return out;
}

function round(n: number, digits: number): number {
  const f = 10 ** digits;
  return Math.round(n * f) / f;
}

/** Mirror of engine/block. */
function inputFromPairs(target: string, pairs: LabelValuePair[]): Record<string, unknown> {
  switch (target) {
    case 'funnel':
      return { steps: pairs };
    // No annotations seeded here on purpose: they are a pure function of
    // style.annotate (patchStyle re-derives them right after), and engine/block
    // emits none when the style says nothing. Seeding would make a converted
    // block differ from the same widget's next server build. The registry sets
    // annotate:'ratio' when the type is PICKED, so a fresh stages widget still
    // reads correctly.
    case 'stages':
      return { steps: pairs };
    case 'progress': {
      const max = Math.max(...pairs.map((p) => p.value));
      return { items: pairs.map((p) => ({ ...p, max })) };
    }
    default:
      return { data: pairs }; // bar, donut
  }
}

/** What the new block keeps of the source one: its name, and how its labels are written. */
function carry(input: Record<string, unknown>, block: Block): void {
  for (const key of ['title', 'unit'] as const) {
    const value = (block as unknown as Record<string, unknown>)[key];
    if (typeof value === 'string') input[key] = value;
  }
  if ('labelFormat' in block) input.labelFormat = block.labelFormat;
  if ('seriesFormat' in block) input.seriesFormat = block.seriesFormat;
  if ('notices' in block) input.notices = block.notices;
  if ('format' in block) input.format = block.format;
}

/** Drop `undefined` members so converted blocks compare deep-equal to wire blocks. */
function clean<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T;
}

/** Mirror of engine/block — fail-safe, returns input on any miss. */
export function convertBlockType(block: Block, target: string): Block {
  const from = block.type;
  if (from === target || !allowedDisplayTypes(from).includes(target)) return block;

  // line ↔ area: same shape (xLabels + series), only the type changes.
  if (isSeries(from) && isSeries(target)) {
    const input: Record<string, unknown> = {
      xLabels: 'xLabels' in block ? block.xLabels : [],
      series: 'series' in block ? block.series : [],
    };
    carry(input, block);
    return clean(validateBlock({ ...input, type: target }) ?? block);
  }

  const pairs = labelValuePairs(block);
  if (pairs === null) return block; // e.g. multi-series → bar has no faithful conversion

  const input = inputFromPairs(target, pairs);
  carry(input, block);
  return clean(validateBlock({ ...input, type: target }) ?? block);
}

function setOrDelete(target: Record<string, unknown>, key: string, value: unknown): void {
  if (value === undefined || value === null || value === '') delete target[key];
  else target[key] = value;
}

/** A descriptor is only worth patching in once it names a kind. */
/** style.align — a {columnKey: 'left'|'right'} map, anything else is ignored. */
function isAlignMap(x: unknown): x is Record<string, 'left' | 'right'> {
  return (
    typeof x === 'object' &&
    x !== null &&
    !Array.isArray(x) &&
    Object.values(x).every((v) => v === 'left' || v === 'right')
  );
}

function isFormatDescriptor(x: unknown): x is FormatDescriptor {
  return (
    typeof x === 'object' &&
    x !== null &&
    ['number', 'currency', 'percent', 'duration'].includes((x as FormatDescriptor).kind)
  );
}

/** The types whose legend, and whose written values, are of the style. */
const LEGEND = ['bars', 'line', 'area', 'donut', 'pie', 'combo'];
const PANELS = ['bars', 'line', 'area', 'combo'];
const VALUES = [...LEGEND, 'bar', 'funnel'];

/**
 * Re-apply style-derived fields onto the (possibly converted) block, matching
 * what engine/block would emit for the same style on the next Tier A build.
 * Only keys the target type actually supports are touched.
 */
function patchStyle(block: Block, style: DisplayStyle): Block {
  const out = clean(block) as unknown as Record<string, unknown>;
  const type = block.type;

  if (type !== 'kpis' && type !== 'callout') {
    setOrDelete(
      out,
      'title',
      typeof style.title === 'string' ? style.title.trim() || undefined : undefined,
    );
  }
  if (['bar', 'bars', 'line', 'area', 'gauge', 'funnel', 'combo', 'trend'].includes(type)) {
    setOrDelete(
      out,
      'unit',
      typeof style.unit === 'string' ? style.unit.trim() || undefined : undefined,
    );
  }
  if (LEGEND.includes(type)) {
    setOrDelete(out, 'legend', style.legend === 'auto' ? undefined : style.legend);
  }
  if (VALUES.includes(type)) setOrDelete(out, 'showValues', style.showValues || undefined);
  if (PANELS.includes(type)) setOrDelete(out, 'panels', style.panels || undefined);
  if (type === 'bar' || type === 'bars') out.horizontal = style.horizontal === true;
  if (type === 'bars') out.stacked = style.stacked === true;
  if (type === 'donut') {
    setOrDelete(out, 'centerValue', style.centerValue);
    setOrDelete(out, 'centerLabel', style.centerLabel);
  }
  if (type === 'gauge') {
    if (typeof style.max === 'number') out.max = style.max;
    if (typeof style.min === 'number') out.min = style.min;
    if (block.type === 'gauge' && block.goal) {
      out.min = 0;
      out.max = block.goal.target;
    }
    setOrDelete(out, 'label', style.label);
    setOrDelete(
      out,
      'zones',
      Array.isArray(style.zones) && style.zones.length ? style.zones : undefined,
    );
  }
  if (type === 'table') {
    setOrDelete(out, 'note', style.note);
    // Grouping, totals and alignment are pure presentation over rows the
    // client already holds — DataTable derives the bands and the sums itself,
    // so they apply instantly instead of waiting for a rebuild.
    setOrDelete(
      out,
      'groupBy',
      typeof style.groupBy === 'string' && style.groupBy ? style.groupBy : undefined,
    );
    const totals = Array.isArray(style.totals)
      ? style.totals.filter((c): c is string => typeof c === 'string')
      : [];
    setOrDelete(out, 'totals', totals.length ? totals : undefined);
    setOrDelete(out, 'grandTotal', style.grandTotal === false ? false : undefined);
    setOrDelete(out, 'grid', style.grid);

    const align = isAlignMap(style.align) ? style.align : undefined;
    if (align) {
      out.columns = (out.columns as TableColumn[]).map((c) =>
        align[c.key] ? { ...c, align: align[c.key] } : c,
      );
    }
  }
  // Types added with the scatter/combo/trend renderers. Only the fields the
  // server derives FROM STYLE are patched — the data-derived ones (points,
  // value, deltaPct, the bar/line split) need a rebuild and stay untouched.
  if (type === 'scatter') {
    setOrDelete(
      out,
      'pointSize',
      typeof style.pointSize === 'number' ? style.pointSize : undefined,
    );
    setOrDelete(out, 'xLabel', style.xLabel);
    setOrDelete(out, 'yLabel', style.yLabel);
  }
  if (type === 'combo') out.dualAxis = style.dualAxis === true;
  if (type === 'trend') {
    out.invert = style.invert === true;
    setOrDelete(out, 'label', style.label);
    setOrDelete(out, 'info', style.info);
    setOrDelete(out, 'caption', style.caption);
    setOrDelete(out, 'accent', style.accent);
    setOrDelete(out, 'variant', style.variant);
    setOrDelete(out, 'spark', style.spark);
  }
  if (type === 'stages') {
    setOrDelete(out, 'widthMode', style.widthMode);
    setOrDelete(
      out,
      'indentPct',
      typeof style.indentPct === 'number'
        ? Math.max(0, Math.min(20, Math.trunc(style.indentPct)))
        : undefined,
    );
    const fmt = isFormatDescriptor(style.format) ? style.format : undefined;
    // The annotations are RE-DERIVED from the step values already in hand,
    // with the same formula engine/block uses. `style` is
    // outside the query projection, so without this an annotate change would
    // sit inert until something else forced a refetch.
    const annotations = stageAnnotations(
      (out.steps as LabelValuePair[]) ?? [],
      style,
      fmt as Record<string, unknown> | undefined,
    );
    setOrDelete(out, 'annotations', annotations.length ? annotations : undefined);
  }
  if (type === 'kpis') {
    setOrDelete(out, 'variant', style.variant);
    setOrDelete(out, 'emptyText', style.emptyText);
    setOrDelete(
      out,
      'columns',
      typeof style.columns === 'number'
        ? Math.max(1, Math.min(6, Math.trunc(style.columns)))
        : undefined,
    );
  }

  // style.colors is a palette, applied wherever the server would apply it:
  // per ITEM on the label+value family and on kpis, per SERIES elsewhere. The
  // combo offset MUST match engine/block,
  // or Tier A and Tier B disagree on the line colors.
  const colors = Array.isArray(style.colors)
    ? style.colors.filter((c): c is string => typeof c === 'string' && c !== '')
    : [];
  if (colors.length) {
    const at = (i: number) => colors[i % colors.length];
    const recolor = (list: unknown, offset = 0) =>
      (list as Array<Record<string, unknown>>).map((d, i) => ({ ...d, color: at(offset + i) }));

    if (type === 'bar' && out.histogram === true) {
      out.data = (out.data as Array<Record<string, unknown>>).map((d) => ({ ...d, color: at(0) }));
    } else if (type === 'bar' || type === 'donut' || type === 'pie') {
      out.data = recolor(out.data);
    }
    if (type === 'funnel' || type === 'stages') out.steps = recolor(out.steps);
    if (type === 'kpis') out.items = recolor(out.items);
    if (type === 'bars' || type === 'line' || type === 'area') out.series = recolor(out.series);
    if (type === 'combo') {
      const bars = (out.bars as unknown[]) ?? [];
      out.bars = recolor(bars);
      out.lines = recolor(out.lines, bars.length);
    }
  }

  return out as unknown as Block;
}

/**
 * Tier B entry point: cached block + current display → block to render.
 * Never throws, never returns an invalid block.
 */
export function applyDisplay(block: Block, display: Pick<WidgetDisplay, 'type' | 'style'>): Block {
  const converted = convertBlockType(block, display.type);
  return patchStyle(converted, display.style ?? {});
}
