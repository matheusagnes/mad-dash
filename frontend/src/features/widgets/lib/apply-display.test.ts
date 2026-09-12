/**
 * Tier B parity tests. The expected blocks are FIXTURES of the backend
 * behavior: WidgetDisplay::convertType() piped through BlockValidator::build()
 * (read from the PHP sources) — if these fail, client-side conversion has
 * drifted from what the server would emit for the same display.
 */
import { describe, expect, it } from 'vitest';
import type { BarBlock, Block, LineBlock } from '@/shared/blocks/types';
import { allowedDisplayTypes, applyDisplay, convertBlockType } from './apply-display';

const barBlock = (): BarBlock => ({
  type: 'bar',
  title: 'Sales',
  unit: 'un',
  horizontal: false,
  data: [
    { label: 'BR', value: 10, color: '#f00' },
    { label: 'US', value: 5 },
  ],
});

const singleLine = (): LineBlock => ({
  type: 'line',
  title: 'Trend',
  unit: 'R$',
  xLabels: ['Jan', 'Feb'],
  series: [{ name: 'Revenue', color: '#00f', points: [1, 2] }],
});

const multiLine = (): LineBlock => ({
  type: 'line',
  xLabels: ['Jan'],
  series: [
    { name: 'A', color: '#00f', points: [1] },
    { name: 'B', color: '#0f0', points: [2] },
  ],
});

describe('allowedDisplayTypes (WidgetDisplay::allowedTypes parity)', () => {
  it('label+value family is mutually convertible', () => {
    const family = ['bar', 'donut', 'funnel', 'progress', 'stages'];
    for (const type of family) {
      expect(allowedDisplayTypes(type)).toEqual(family);
    }
  });

  it('series family: single series adds bar/donut, multi stays line/area', () => {
    expect(allowedDisplayTypes('line', singleLine())).toEqual(['line', 'area', 'bar', 'donut']);
    expect(allowedDisplayTypes('line', multiLine())).toEqual(['line', 'area']);
    expect(allowedDisplayTypes('area')).toEqual(['line', 'area', 'bar', 'donut']);
  });

  it('other types do not convert', () => {
    for (const type of ['kpis', 'gauge', 'table', 'list', 'bars']) {
      expect(allowedDisplayTypes(type)).toEqual([]);
    }
  });
});

describe('convertBlockType (WidgetDisplay::convertType ∘ BlockValidator fixtures)', () => {
  it('bar → donut: keeps title, DROPS unit and per-item colors (donut contract)', () => {
    // PHP: labelValuePairs strips color; BlockValidator donut has no unit key.
    expect(convertBlockType(barBlock(), 'donut')).toEqual({
      type: 'donut',
      title: 'Sales',
      data: [
        { label: 'BR', value: 10 },
        { label: 'US', value: 5 },
      ],
    });
  });

  it('bar → funnel: pairs become steps, title/unit carried', () => {
    expect(convertBlockType(barBlock(), 'funnel')).toEqual({
      type: 'funnel',
      title: 'Sales',
      unit: 'un',
      steps: [
        { label: 'BR', value: 10 },
        { label: 'US', value: 5 },
      ],
    });
  });

  it('bar → progress: every item gains max = largest value', () => {
    expect(convertBlockType(barBlock(), 'progress')).toEqual({
      type: 'progress',
      title: 'Sales',
      items: [
        { label: 'BR', value: 10, max: 10 },
        { label: 'US', value: 5, max: 10 },
      ],
    });
  });

  it('single-series line → bar: xLabels×points become data, horizontal false', () => {
    expect(convertBlockType(singleLine(), 'bar')).toEqual({
      type: 'bar',
      title: 'Trend',
      unit: 'R$',
      horizontal: false,
      data: [
        { label: 'Jan', value: 1 },
        { label: 'Feb', value: 2 },
      ],
    });
  });

  it('line → area: same shape, dashed/area series flags dropped', () => {
    const line: LineBlock = {
      ...singleLine(),
      series: [{ name: 'Revenue', color: '#00f', points: [1, 2], dashed: true, area: true }],
    };
    expect(convertBlockType(line, 'area')).toEqual({
      type: 'area',
      title: 'Trend',
      unit: 'R$',
      xLabels: ['Jan', 'Feb'],
      series: [{ name: 'Revenue', color: '#00f', points: [1, 2] }],
    });
  });

  it('multi-series line → bar is impossible: returns the block untouched', () => {
    const block = multiLine();
    expect(convertBlockType(block, 'bar')).toBe(block);
  });

  it('unknown family (kpis) returns the block untouched', () => {
    const block: Block = { type: 'kpis', items: [{ label: 'A', value: '1' }] };
    expect(convertBlockType(block, 'bar')).toBe(block);
  });

  it('same target returns the block untouched', () => {
    const block = barBlock();
    expect(convertBlockType(block, 'bar')).toBe(block);
  });
});

describe('applyDisplay (conversion + style patch)', () => {
  it('applies title/orientation style patches without conversion', () => {
    const out = applyDisplay(barBlock(), {
      type: 'bar',
      style: { title: 'New title', horizontal: true },
    }) as BarBlock;
    expect(out.type).toBe('bar');
    expect(out.title).toBe('New title');
    expect(out.horizontal).toBe(true);
    expect(out.data).toEqual(barBlock().data);
  });

  it('clears the title when the style has none (server derives title from style only)', () => {
    const out = applyDisplay(barBlock(), { type: 'bar', style: {} }) as BarBlock;
    expect(out.title).toBeUndefined();
  });

  it('converts and patches in one pass (bar → donut with a new title)', () => {
    const out = applyDisplay(barBlock(), {
      type: 'donut',
      style: { title: 'Share', centerLabel: 'Total' },
    });
    expect(out).toEqual({
      type: 'donut',
      title: 'Share',
      centerLabel: 'Total',
      data: [
        { label: 'BR', value: 10 },
        { label: 'US', value: 5 },
      ],
    });
  });

  it('leaves an unconvertible block renderable (cross-family switch pre-refetch)', () => {
    const out = applyDisplay(multiLine(), { type: 'bar', style: { title: 'X' } });
    expect(out.type).toBe('line');
  });
});

describe('applyDisplay — table presentation is Tier B', () => {
  const table = (): Block => ({
    type: 'table',
    columns: [
      { key: 'region', label: 'region' },
      { key: 'franchise', label: 'franchise' },
      { key: 'received', label: 'received', align: 'right' },
    ],
    rows: [
      { region: 'SUDESTE', franchise: 'A', received: 35222 },
      { region: 'SUDESTE', franchise: 'B', received: 15000 },
    ],
  });

  it('applies grouping, totals and the grand-total opt-out without a rebuild', () => {
    const out = applyDisplay(table(), {
      type: 'table',
      style: { groupBy: 'region', totals: ['received'], grandTotal: false },
    }) as Extract<Block, { type: 'table' }>;

    expect(out.groupBy).toBe('region');
    expect(out.totals).toEqual(['received']);
    expect(out.grandTotal).toBe(false);
    // Rows are untouched — DataTable derives the bands and the sums itself.
    expect(out.rows).toHaveLength(2);
  });

  it('drops grouping/totals again when the style clears them', () => {
    const grouped = applyDisplay(table(), {
      type: 'table',
      style: { groupBy: 'region', totals: ['received'] },
    });
    const cleared = applyDisplay(grouped, { type: 'table', style: {} }) as Extract<
      Block,
      { type: 'table' }
    >;

    expect(cleared.groupBy).toBeUndefined();
    expect(cleared.totals).toBeUndefined();
    // grandTotal only exists as an explicit `false`; absent means "yes".
    expect(cleared.grandTotal).toBeUndefined();
  });

  it('overrides per-column alignment, leaving unnamed columns alone', () => {
    const out = applyDisplay(table(), {
      type: 'table',
      style: { align: { region: 'right', received: 'left' } },
    }) as Extract<Block, { type: 'table' }>;

    expect(out.columns.map((c) => c.align)).toEqual(['right', undefined, 'left']);
  });

  it('ignores a malformed align map instead of corrupting the columns', () => {
    const out = applyDisplay(table(), {
      type: 'table',
      style: { align: { region: 'center' } as unknown as Record<string, 'left' | 'right'> },
    }) as Extract<Block, { type: 'table' }>;

    expect(out.columns.map((c) => c.align)).toEqual([undefined, undefined, 'right']);
  });
});

describe('applyDisplay — KPI-card style and the color palette are Tier B', () => {
  const trend = (): Block => ({ type: 'trend', value: 30, points: [10, 30], invert: false });

  it('patches the trend card fields client-side', () => {
    const out = applyDisplay(trend(), {
      type: 'trend',
      style: {
        info: 'Soma',
        caption: 'vs mês ant.',
        accent: 'var(--c-3)',
        variant: 'kpi',
        spark: 'area',
      },
    }) as Extract<Block, { type: 'trend' }>;

    expect(out.info).toBe('Soma');
    expect(out.caption).toBe('vs mês ant.');
    expect(out.accent).toBe('var(--c-3)');
    expect(out.variant).toBe('kpi');
    expect(out.spark).toBe('area');
    // The delta stays exactly as the server measured it.
    expect(out.value).toBe(30);
  });

  it('clears the card fields again when the style drops them', () => {
    const kpi = applyDisplay(trend(), { type: 'trend', style: { variant: 'kpi', accent: '#fff' } });
    const plain = applyDisplay(kpi, { type: 'trend', style: {} }) as Extract<
      Block,
      { type: 'trend' }
    >;
    expect(plain.variant).toBeUndefined();
    expect(plain.accent).toBeUndefined();
  });

  it('recolors bar items and cycles a shorter palette', () => {
    const out = applyDisplay(barBlock(), {
      type: 'bar',
      style: { colors: ['#111111', '#222222'] },
    }) as BarBlock;
    expect(out.data.map((d) => d.color)).toEqual(['#111111', '#222222']);
  });

  it('recolors line series', () => {
    const out = applyDisplay(multiLine(), {
      type: 'line',
      style: { colors: ['#111111', '#222222'] },
    }) as LineBlock;
    expect(out.series.map((s) => s.color)).toEqual(['#111111', '#222222']);
  });

  it('offsets combo lines after its bars — the offset MUST match BlockValidator::multiSeries', () => {
    const combo: Block = {
      type: 'combo',
      categories: ['Jan'],
      bars: [{ name: 'A', color: 'x', values: [1] }],
      lines: [
        { name: 'B', color: 'x', points: [2] },
        { name: 'C', color: 'x', points: [3] },
      ],
      dualAxis: false,
    };

    const out = applyDisplay(combo, {
      type: 'combo',
      style: { colors: ['#111111', '#222222', '#333333'] },
    }) as Extract<Block, { type: 'combo' }>;

    expect(out.bars.map((s) => s.color)).toEqual(['#111111']);
    expect(out.lines.map((s) => s.color)).toEqual(['#222222', '#333333']);
  });

  it('leaves colors alone when the style has no palette', () => {
    const out = applyDisplay(barBlock(), { type: 'bar', style: {} }) as BarBlock;
    expect(out.data.map((d) => d.color)).toEqual(['#f00', undefined]);
  });
});

describe('applyDisplay — stages (pinned against BlockBuilder::stageAnnotations)', () => {
  const stages = (): Block =>
    ({
      type: 'stages',
      steps: [
        { label: 'Base', value: 100 },
        { label: 'Projeção', value: 250 },
        { label: 'Saldo', value: 300 },
      ],
    }) as Block;

  it('re-derives the annotations client-side with the server formula', () => {
    const out = applyDisplay(stages(), {
      type: 'stages',
      style: { annotate: 'ratio', stageNotes: ['da base'] },
    }) as Extract<Block, { type: 'stages' }>;

    // ratio/pct carry NO percent descriptor: the value is already a percentage
    // number (the deltaPct convention), so Intl would scale it twice.
    expect(out.annotations).toEqual([
      { after: 0, kind: 'ratio', value: 250, dir: 'up', tone: 'pos', note: 'da base' },
      { after: 1, kind: 'ratio', value: 120, dir: 'up', tone: 'pos' },
    ]);
  });

  it('mixes a per-gap flavor the way the reference layout does', () => {
    const out = applyDisplay(stages(), {
      type: 'stages',
      style: { annotate: ['ratio', 'delta'] },
    }) as Extract<Block, { type: 'stages' }>;

    expect(out.annotations?.map((a) => [a.kind, a.value])).toEqual([
      ['ratio', 250],
      ['delta', 50],
    ]);
  });

  it('skips a gap marked off, and one whose baseline is zero', () => {
    const off = applyDisplay(stages(), {
      type: 'stages',
      style: { annotate: ['off', 'pct'] },
    }) as Extract<Block, { type: 'stages' }>;
    expect(off.annotations?.map((a) => a.after)).toEqual([1]);

    const zero = applyDisplay(
      {
        type: 'stages',
        steps: [
          { label: 'A', value: 0 },
          { label: 'B', value: 20 },
        ],
      } as Block,
      { type: 'stages', style: { annotate: 'ratio' } },
    ) as Extract<Block, { type: 'stages' }>;
    // Growth from nothing is undefined — never 0%.
    expect(zero.annotations).toBeUndefined();
  });

  it('invert flips the annotation tone', () => {
    const out = applyDisplay(stages(), {
      type: 'stages',
      style: { annotate: 'pct', invert: true },
    }) as Extract<Block, { type: 'stages' }>;
    expect(out.annotations?.[0].tone).toBe('neg');
  });

  it('converts bar → stages, annotating only what the STYLE asks for', () => {
    // Matching BlockBuilder: no annotate in the style, no annotations in the
    // block. The registry writes annotate:'ratio' when the type is picked, so
    // a fresh stages widget still reads correctly.
    const bare = applyDisplay(barBlock(), { type: 'stages', style: {} }) as Extract<
      Block,
      { type: 'stages' }
    >;
    expect(bare.type).toBe('stages');
    expect(bare.steps.map((s) => s.label)).toEqual(['BR', 'US']);
    expect(bare.annotations).toBeUndefined();

    const annotated = applyDisplay(barBlock(), {
      type: 'stages',
      style: { annotate: 'ratio' },
    }) as Extract<Block, { type: 'stages' }>;
    expect(annotated.annotations).toEqual([
      { after: 0, kind: 'ratio', value: 50, dir: 'down', tone: 'neg' },
    ]);
  });

  it('applies the ladder geometry and clamps the indent', () => {
    const out = applyDisplay(stages(), {
      type: 'stages',
      style: { widthMode: 'value', indentPct: 99 },
    }) as Extract<Block, { type: 'stages' }>;

    expect(out.widthMode).toBe('value');
    expect(out.indentPct).toBe(20);
  });
});

it('preserves a calculated period goal denominator during presentation-only edits', () => {
  const block: Block = {
    type: 'gauge',
    value: 200,
    min: 0,
    max: 250,
    goal: { field: 'paid_at', from: '2026-08-01', to: '2026-08-31', target: 250 },
  };
  expect(applyDisplay(block, { type: 'gauge', style: { min: -1, max: 900 } })).toMatchObject(block);
});
