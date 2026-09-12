import { describe, expect, it } from 'vitest';
import type { Block } from '../types';
import { validateBlock, validatePivot } from './validate';

describe('render contract', () => {
  it('builds a bar block and coerces numeric strings', () => {
    const block = validateBlock({
      type: 'bar',
      title: 'Top',
      horizontal: true,
      data: [{ label: 'A', value: 10 }, { label: 'B', value: '20' }], // numeric string coerced
    });
    expect(block).toEqual({
      type: 'bar',
      title: 'Top',
      unit: undefined,
      horizontal: true,
      data: [
        { label: 'A', value: 10, color: undefined },
        { label: 'B', value: 20, color: undefined },
      ],
    });
  });

  it('defaults line series colors from the palette', () => {
    const block = validateBlock({
      type: 'line',
      xLabels: ['Jan', 'Feb'],
      series: [{ name: 'X', points: [1, 2] }],
    });
    expect(block?.type).toBe('line');
    if (block?.type === 'line') expect(block.series[0].color).toBe('var(--c-6)');
  });

  it('synthesizes a confirm id when omitted', () => {
    const block = validateBlock({
      type: 'confirm',
      tool: 'billing.mark_paid',
      title: 'Settle?',
      fields: [{ k: 'Invoice', v: 'TR-1' }],
    });
    expect(block?.type).toBe('confirm');
    if (block?.type === 'confirm') {
      expect(block.id).toMatch(/^confirm-/);
      expect(block.tool).toBe('billing.mark_paid');
    }
  });

  it('drops malformed blocks cleanly', () => {
    expect(validateBlock({ type: 'kpis', items: [] })).toBeNull(); // no usable items
    expect(validateBlock({ type: 'kpis', items: [{ label: 'x' }] })).toBeNull(); // value missing
    expect(validateBlock({ type: 'bar', data: [{ label: 'x' }] })).toBeNull(); // value missing
    expect(validateBlock({ type: 'unknown' })).toBeNull();
    expect(validateBlock('nope')).toBeNull();
    expect(validateBlock(null)).toBeNull();
  });

  it('keeps valid items and drops invalid ones inside a table', () => {
    const block = validateBlock({
      type: 'table',
      columns: [{ key: 'customer', label: 'Customer' }, { key: 'st', label: 'Stage', type: 'badge' }],
      rows: [
        { customer: 'A', st: { label: 'Legal', tone: 'neg' } },
        'garbage-row',
      ],
    });
    expect(block?.type).toBe('table');
    if (block?.type === 'table') {
      expect(block.columns).toHaveLength(2);
      expect(block.rows).toHaveLength(1); // garbage row dropped
    }
  });
});

describe('provenance passthrough (id/source)', () => {
  it('keeps id and source emitted by the runtime', () => {
    const block = validateBlock({
      type: 'table',
      id: 'blk-abc123',
      source: { tool: 'sales.list_orders', args: { status: 'open' } },
      columns: [{ key: 'a', label: 'A' }],
      rows: [{ a: '1' }],
    });
    expect(block?.type).toBe('table');
    if (block?.type === 'table') {
      expect(block.id).toBe('blk-abc123');
      expect(block.source).toEqual({ tool: 'sales.list_orders', args: { status: 'open' } });
    }
  });

  it('omits id/source when absent or malformed (no regression)', () => {
    const plain = validateBlock({ type: 'kpis', items: [{ label: 'x', value: '1' }] });
    expect(plain && 'id' in plain).toBe(false);
    expect(plain && 'source' in plain).toBe(false);

    const badSource = validateBlock({
      type: 'bar',
      source: { args: {} }, // tool missing
      data: [{ label: 'a', value: 1 }],
    });
    expect(badSource && 'source' in badSource).toBe(false);
  });

  it('does not let source leak into confirm blocks', () => {
    const block = validateBlock({
      type: 'confirm',
      source: { tool: 'x', args: {} },
      tool: 'sales.delete_order',
      title: 'Delete?',
      fields: [],
    });
    expect(block?.type).toBe('confirm');
    expect(block && 'source' in block).toBe(false);
  });
});

describe('dashboard block', () => {
  it('validates nested widgets recursively', () => {
    const block = validateBlock({
      type: 'dashboard',
      id: 'dash-sales-1',
      title: 'Sales',
      filters: [
        { key: 'customer', label: 'Customer', kind: 'search' },
        { key: 'status', label: 'Status', kind: 'select', options: ['open', 'paid'] },
      ],
      widgets: [
        { span: 2, block: { type: 'kpis', items: [{ label: 'Total', value: '$ 10' }] } },
        { block: { type: 'bar', data: [{ label: 'A', value: 1 }] } },
        { block: { type: 'bar', data: [] } }, // invalid — dropped
      ],
    });
    expect(block?.type).toBe('dashboard');
    if (block?.type === 'dashboard') {
      expect(block.id).toBe('dash-sales-1');
      expect(block.widgets).toHaveLength(2);
      expect(block.widgets[0].span).toBe(2);
      expect(block.filters).toHaveLength(2);
      expect(block.filters?.[1].options).toEqual(['open', 'paid']);
    }
  });

  it('rejects confirm/dashboard as nested widgets and empty dashboards', () => {
    const nested = validateBlock({
      type: 'dashboard',
      id: 'd1',
      widgets: [
        { block: { type: 'confirm', tool: 'x.del_y', title: 'Delete?', fields: [] } },
        { block: { type: 'dashboard', id: 'd2', widgets: [] } },
      ],
    });
    expect(nested).toBeNull(); // every widget invalid → null
    expect(validateBlock({ type: 'dashboard', id: 'd3', widgets: [] })).toBeNull();
  });

  it('accepts widget.block as a JSON string', () => {
    const block = validateBlock({
      type: 'dashboard',
      id: 'd-str',
      widgets: [
        { span: 2, block: JSON.stringify({ type: 'kpis', items: [{ label: 'T', value: '1' }] }) },
        { block: 'not-json{{' }, // dropped
      ],
    });
    expect(block?.type).toBe('dashboard');
    if (block?.type === 'dashboard') {
      expect(block.widgets).toHaveLength(1);
      expect(block.widgets[0].block.type).toBe('kpis');
    }
  });

  it('synthesizes a dashboard id when omitted', () => {
    const block = validateBlock({
      type: 'dashboard',
      widgets: [{ block: { type: 'kpis', items: [{ label: 'x', value: '1' }] } }],
    });
    expect(block?.type).toBe('dashboard');
    if (block?.type === 'dashboard') expect(block.id).toMatch(/^dash-/);
  });
});

describe('extra rich blocks', () => {
  it('builds a gauge and keeps valid zones', () => {
    const block = validateBlock({
      type: 'gauge',
      value: 65,
      max: 100,
      zones: [{ upTo: 80, tone: 'warn' }, { upTo: 100, tone: 'pos' }],
    });
    expect(block?.type).toBe('gauge');
    if (block?.type === 'gauge') {
      expect(block.value).toBe(65);
      expect(block.zones).toHaveLength(2);
    }
    expect(validateBlock({ type: 'gauge', value: 1 })).toBeNull(); // max missing
  });

  it('builds funnel/progress/timeline/detail and defaults area colors', () => {
    expect(validateBlock({ type: 'funnel', steps: [{ label: 'A', value: 100 }, { label: 'B', value: 40 }] })?.type).toBe('funnel');
    expect(validateBlock({ type: 'progress', items: [{ label: 'X', value: 5, max: 10 }] })?.type).toBe('progress');
    expect(validateBlock({ type: 'timeline', items: [{ title: 'Ev' }] })?.type).toBe('timeline');
    expect(validateBlock({ type: 'detail', items: [{ label: 'k', value: 'v' }] })?.type).toBe('detail');

    const area = validateBlock({ type: 'area', xLabels: ['a', 'b'], series: [{ name: 's', points: [1, 2] }] });
    if (area?.type === 'area') expect(area.series[0].color).toBe('var(--c-5)');
  });

  it('normalizes callout intent and requires text', () => {
    const ok = validateBlock({ type: 'callout', text: 'hi', intent: 'warn' });
    if (ok?.type === 'callout') expect(ok.intent).toBe('warn');
    const bad = validateBlock({ type: 'callout', text: 'hi', intent: 'banana' });
    if (bad?.type === 'callout') expect(bad.intent).toBeUndefined(); // invalid intent dropped
    expect(validateBlock({ type: 'callout' })).toBeNull(); // text missing
  });
});

describe('pivot block', () => {
  const measures = [{ key: 'rev', label: 'Revenue' }];

  it('validates a well-formed pivot end to end', () => {
    const block = validateBlock({
      type: 'pivot',
      title: 'Revenue by region × year',
      rowFields: ['Region'],
      colFields: ['Year'],
      rowHeaders: [['South'], ['North']],
      colHeaders: [['2024'], ['2025']],
      measures,
      cells: [[10, 20], [30, null]],
      rowTotals: [[30], [30]],
      colTotals: [40, 20],
      grandTotal: [60],
    });
    expect(block?.type).toBe('pivot');
    if (block?.type === 'pivot') {
      expect(block.cells).toEqual([[10, 20], [30, null]]);
      expect(block.grandTotal).toEqual([60]);
    }
  });

  it('drops the whole block on a misaligned dense matrix', () => {
    // cells row narrower than colHeaders × measures
    expect(validatePivot({
      rowFields: ['Region'],
      colFields: ['Year'],
      rowHeaders: [['South']],
      colHeaders: [['2024'], ['2025']],
      measures,
      cells: [[10]],
    })).toBeNull();
    // rowHeaders tuple with the wrong arity
    expect(validatePivot({
      rowFields: ['Region', 'City'],
      colFields: [],
      rowHeaders: [['South']],
      colHeaders: [[]],
      measures,
      cells: [[10]],
    })).toBeNull();
    // no measures
    expect(validatePivot({
      rowFields: ['Region'],
      colFields: [],
      rowHeaders: [['South']],
      colHeaders: [[]],
      measures: [],
      cells: [[10]],
    })).toBeNull();
  });

  it('normalizes the degenerate 0-col pivot to a single empty column group', () => {
    const block = validatePivot({
      rowFields: ['Region'],
      colFields: [],
      rowHeaders: [['South']],
      colHeaders: [], // emitter omitted the implicit group
      measures,
      cells: [[10]],
    });
    expect(block?.colHeaders).toEqual([[]]);
  });

  it('degrades optional totals/subtotals without dropping the body', () => {
    const block = validatePivot({
      rowFields: ['Region', 'City'],
      colFields: [],
      rowHeaders: [['South', 'SP'], ['South', 'RJ']],
      colHeaders: [[]],
      measures,
      cells: [[10], [20]],
      rowTotals: [[10]], // misaligned (1 entry for 2 rows) → dropped
      rowSubtotals: [
        { path: ['South'], cells: [30], total: [30] },
        { path: ['South', 'SP'], cells: [10] }, // path length === rowFields.length → invalid, dropped
        { path: [], cells: [30] }, // empty path → invalid, dropped
      ],
    });
    expect(block?.type).toBe('pivot');
    expect(block?.rowTotals).toBeUndefined();
    expect(block?.rowSubtotals).toEqual([{ path: ['South'], cells: [30], total: [30] }]);
  });

  it('coerces numeric-string cells and turns garbage cells into empties', () => {
    const block = validatePivot({
      rowFields: ['Region'],
      colFields: [],
      rowHeaders: [['South']],
      colHeaders: [[]],
      measures,
      cells: [['12.5']],
    });
    expect(block?.cells).toEqual([[12.5]]);
    const garbage = validatePivot({
      rowFields: ['Region'],
      colFields: [],
      rowHeaders: [['South']],
      colHeaders: [[]],
      measures,
      cells: [['n/a']],
    });
    expect(garbage?.cells).toEqual([[null]]);
  });
});

describe('drill keys (k)', () => {
  it('keeps valid per-item k on bar/donut/funnel and drops garbage values', () => {
    const block = validateBlock({
      type: 'bar',
      data: [
        { label: 'BR', value: 1, k: { country: 'BR', n: 7, junk: { nested: true } } },
        { label: 'DE', value: 2 },
      ],
    });
    expect(block?.type).toBe('bar');
    if (block?.type === 'bar') {
      expect(block.data[0].k).toEqual({ country: 'BR', n: 7 }); // non-scalar dropped
      expect(block.data[1].k).toBeUndefined();
    }
  });

  it('keeps a block-level k list only when aligned with the axis', () => {
    const aligned = validateBlock({
      type: 'line',
      xLabels: ['Jan', 'Feb'],
      series: [{ name: 'X', points: [1, 2] }],
      k: [{ month: '2025-01' }, []], // PHP encodes an empty record as []
    });
    expect(aligned?.type).toBe('line');
    if (aligned?.type === 'line') expect(aligned.k).toEqual([{ month: '2025-01' }, {}]);

    const misaligned = validateBlock({
      type: 'line',
      xLabels: ['Jan', 'Feb'],
      series: [{ name: 'X', points: [1, 2] }],
      k: [{ month: '2025-01' }], // shifted keys would filter the wrong value
    });
    expect(misaligned?.type).toBe('line');
    if (misaligned?.type === 'line') expect(misaligned.k).toBeUndefined();
  });

  it('keeps table k aligned with rows (block-level, never per row)', () => {
    const block = validateBlock({
      type: 'table',
      columns: [{ key: 'country', label: 'Country' }],
      rows: [{ country: 'BR' }, { country: 'DE' }],
      k: [{ country: 'BR' }, { country: 'DE' }],
    });
    expect(block?.type).toBe('table');
    if (block?.type === 'table') {
      expect(block.k).toEqual([{ country: 'BR' }, { country: 'DE' }]);
      expect(block.rows[0]).toEqual({ country: 'BR' });
    }
  });

  it('keeps pivot kRowKeys/kColKeys only at exact depth, null allowed per depth', () => {
    const raw = {
      type: 'pivot',
      rowFields: ['Country', 'Status'],
      colFields: ['Quarter'],
      rowHeaders: [['BR', 'paid']],
      colHeaders: [['Q1']],
      measures: [{ key: 'revenue', label: 'Revenue' }],
      cells: [[1]],
      kRowKeys: ['country', null],
      kColKeys: ['quarter'],
    };
    const block = validatePivot(raw);
    expect(block?.kRowKeys).toEqual(['country', null]);
    expect(block?.kColKeys).toEqual(['quarter']);

    const misaligned = validatePivot({ ...raw, kRowKeys: ['country'] });
    expect(misaligned?.kRowKeys).toBeUndefined();
    expect(misaligned?.kColKeys).toEqual(['quarter']); // degrades per axis
  });
});

// The PHP mirror of these rules lives in BlockValidator::build (backend
// tests/Unit/Widgets/BlockValidatorTest.php) — the two must never diverge.
describe('render contract — scatter', () => {
  it('keeps the optional point fields and drops unusable points', () => {
    const block = validateBlock({
      type: 'scatter',
      title: 'ROI',
      xLabel: 'Spend',
      yLabel: 'Revenue',
      pointSize: 12,
      points: [
        { x: 1, y: 2, label: 'BR', size: 5, color: 'var(--c-1)' },
        { x: '3', y: '4' }, // numeric strings coerce
        { x: 'nope', y: 6 }, // dropped
        { y: 7 }, // dropped
      ],
    });

    expect(block).toEqual({
      type: 'scatter',
      title: 'ROI',
      xLabel: 'Spend',
      yLabel: 'Revenue',
      pointSize: 12,
      points: [
        { x: 1, y: 2, label: 'BR', size: 5, color: 'var(--c-1)' },
        { x: 3, y: 4, label: undefined, size: undefined, color: undefined },
      ],
    });
  });

  it('is null without a single usable point', () => {
    expect(validateBlock({ type: 'scatter', points: [] })).toBeNull();
    expect(validateBlock({ type: 'scatter', points: [{ x: null, y: null }] })).toBeNull();
  });
});

describe('render contract — trend', () => {
  it('normalizes a full trend block', () => {
    const block = validateBlock({
      type: 'trend',
      value: 150,
      previousValue: 120,
      deltaPct: 25,
      points: [100, 120, 150],
      xLabels: ['Jan', 'Feb', 'Mar'],
      label: 'This month',
      unit: 'R$',
      invert: true,
    });

    expect(block).toEqual({
      type: 'trend',
      title: undefined,
      label: 'This month',
      unit: 'R$',
      value: 150,
      previousValue: 120,
      deltaPct: 25,
      points: [100, 120, 150],
      xLabels: ['Jan', 'Feb', 'Mar'],
      invert: true,
    });
  });

  it('requires a numeric value', () => {
    expect(validateBlock({ type: 'trend', points: [1, 2] })).toBeNull();
    expect(validateBlock({ type: 'trend', value: 'n/a' })).toBeNull();
  });

  it('drops bucket labels that do not align with the points', () => {
    const block = validateBlock({
      type: 'trend',
      value: 3,
      points: [1, 2, 3],
      xLabels: ['Jan', 'Feb'],
    });
    expect(block?.type).toBe('trend');
    if (block?.type === 'trend') expect(block.xLabels).toBeUndefined();
  });

  it('leaves deltaPct undefined rather than 0 when the server omitted it', () => {
    const block = validateBlock({ type: 'trend', value: 10, points: [0, 10] });
    if (block?.type === 'trend') {
      expect(block.deltaPct).toBeUndefined();
      expect(block.previousValue).toBeUndefined();
      expect(block.invert).toBe(false);
    }
  });

  it('keeps an explicit zero delta (flat IS a result)', () => {
    const block = validateBlock({ type: 'trend', value: 10, points: [10, 10], deltaPct: 0 });
    if (block?.type === 'trend') expect(block.deltaPct).toBe(0);
  });
});

describe('render contract — combo', () => {
  it('assigns automatic colors by series name across both wells', () => {
    const block = validateBlock({
      type: 'combo',
      categories: ['Jan'],
      bars: [{ name: 'Revenue', values: [1] }, { name: 'Cost', values: [2] }],
      lines: [{ name: 'Margin', points: [3] }],
    });
    expect(block?.type).toBe('combo');
    if (block?.type === 'combo') {
      expect(block.bars.map((b) => b.color)).toEqual(['var(--c-6)', 'var(--c-3)']);
      expect(block.lines[0].color).toBe('var(--c-2)');
      expect(block.dualAxis).toBe(false);
    }
  });

  it('needs categories and BOTH wells', () => {
    const bars = [{ name: 'R', values: [1] }];
    const lines = [{ name: 'M', points: [2] }];
    expect(validateBlock({ type: 'combo', categories: [], bars, lines })).toBeNull();
    expect(validateBlock({ type: 'combo', categories: ['Jan'], bars: [], lines })).toBeNull();
    expect(validateBlock({ type: 'combo', categories: ['Jan'], bars, lines: [] })).toBeNull();
  });
});

/**
 * Format descriptors — the presentation channel BlockBuilder fills from a
 * widget's display.style.format or a dataset field's semantic type. This suite
 * is the frontend half of a byte-for-byte mirror: the PHP twin lives in
 * backend/tests/Unit/Widgets/BlockFormatTest.php and must agree.
 */
describe('validateBlock — format descriptors', () => {
  const bar = (format: unknown) =>
    validateBlock({ type: 'bar', data: [{ label: 'BR', value: 1 }], format });

  it('keeps a well-formed descriptor block-level', () => {
    const block = bar({ kind: 'currency', currency: 'BRL', decimals: 2, compact: true });
    expect(block?.type).toBe('bar');
    if (block?.type === 'bar') {
      expect(block.format).toEqual({ kind: 'currency', currency: 'BRL', decimals: 2, compact: true });
    }
  });

  it('drops the WHOLE descriptor when the kind is unknown or missing', () => {
    // A hint no renderer understands is worse than none.
    for (const bad of [{ kind: 'klingon-credits' }, { currency: 'BRL' }, 'currency', 42, null]) {
      const block = bar(bad);
      expect(block?.type === 'bar' && block.format).toBeFalsy();
    }
  });

  it('degrades bad options individually but keeps a usable kind', () => {
    const block = bar({ kind: 'currency', currency: 'brl', decimals: 99, compact: 'yes' });
    if (block?.type === 'bar') {
      expect(block.format).toEqual({
        kind: 'currency',
        currency: 'BRL', // normalized to upper case
        decimals: undefined,
        compact: undefined,
      });
    }
  });

  it('refuses a non-integer or out-of-range decimals', () => {
    for (const decimals of [-1, 7, 2.5, '2']) {
      const block = bar({ kind: 'number', decimals });
      expect(block?.type === 'bar' && block.format?.decimals).toBeUndefined();
    }
  });

  it('accepts the url/email link intents', () => {
    const block = validateBlock({
      type: 'table',
      columns: [
        { key: 'site', label: 'Site', format: { kind: 'url' } },
        { key: 'mail', label: 'Mail', format: { kind: 'email' } },
        { key: 'plain', label: 'Plain' },
      ],
      rows: [{ site: 'https://a.test', mail: 'a@b.test', plain: 'x' }],
    });
    expect(block?.type).toBe('table');
    if (block?.type === 'table') {
      expect(block.columns[0].format).toEqual({ kind: 'url', currency: undefined, decimals: undefined, compact: undefined });
      expect(block.columns[1].format?.kind).toBe('email');
      expect(block.columns[2].format).toBeUndefined();
    }
  });

  it('carries a descriptor per SERIES on multi-series blocks', () => {
    const block = validateBlock({
      type: 'bars',
      categories: ['Jan'],
      series: [
        { name: 'Revenue', values: [1], format: { kind: 'currency', currency: 'BRL' } },
        { name: 'Rate', values: [2], format: { kind: 'percent' } },
      ],
    });
    if (block?.type === 'bars') {
      expect(block.series[0].format?.currency).toBe('BRL');
      expect(block.series[1].format?.kind).toBe('percent');
    }
  });

  it('carries a descriptor per MEASURE on a pivot', () => {
    const block = validateBlock({
      type: 'pivot',
      rowFields: ['country'],
      colFields: [],
      rowHeaders: [['BR']],
      measures: [{ key: 'revenue', label: 'Revenue', format: { kind: 'currency', currency: 'BRL' } }],
      cells: [[10]],
    });
    if (block?.type === 'pivot') {
      expect(block.measures[0].format?.currency).toBe('BRL');
    }
  });

  it('carries a descriptor per ITEM on kpis', () => {
    const block = validateBlock({
      type: 'kpis',
      items: [{ label: 'Revenue', value: '1234.5', format: { kind: 'currency', currency: 'BRL' } }],
    });
    if (block?.type === 'kpis') {
      expect(block.items[0].format?.currency).toBe('BRL');
    }
  });
});

describe('kpi-card presentation (BlockValidator parity)', () => {
  it('trend carries info/caption/accent/variant/spark', () => {
    const b = validateBlock({
      type: 'trend',
      value: 10,
      points: [8, 10],
      info: 'Soma das vendas',
      caption: 'vs mês anterior',
      accent: 'var(--c-4)',
      variant: 'kpi',
      spark: 'area',
    }) as Extract<Block, { type: 'trend' }>;

    expect(b.info).toBe('Soma das vendas');
    expect(b.caption).toBe('vs mês anterior');
    expect(b.accent).toBe('var(--c-4)');
    expect(b.variant).toBe('kpi');
    expect(b.spark).toBe('area');
  });

  it('drops an out-of-enum variant/spark without losing the other options', () => {
    const b = validateBlock({
      type: 'trend',
      value: 10,
      points: [10],
      caption: 'kept',
      variant: 'fancy',
      spark: 'sparkles',
    }) as Extract<Block, { type: 'trend' }>;

    expect(b.variant).toBeUndefined();
    expect(b.spark).toBeUndefined();
    expect(b.caption).toBe('kept');
  });

  it.each([
    'url(javascript:alert(1))',
    'expression(alert(1))',
    'red; background: url(x)',
    '',
    'var(--c-1) /* */',
    42,
  ])('drops the unsafe accent %p', (accent) => {
    const b = validateBlock({ type: 'trend', value: 1, points: [1], accent }) as Extract<
      Block,
      { type: 'trend' }
    >;
    expect(b.accent).toBeUndefined();
  });

  it('kpis keeps a valueless item and clamps columns to 1-6', () => {
    const b = validateBlock({
      type: 'kpis',
      items: [
        { label: 'Contrato', value: '', info: 'Média', color: 'var(--c-2)' },
        { label: 'Particular', value: '475.46' },
        { label: 'Ghost' },
      ],
      variant: 'boxed',
      columns: 99,
      emptyText: 'n/d',
    }) as Extract<Block, { type: 'kpis' }>;

    expect(b.items).toHaveLength(2);
    expect(b.items[0].value).toBe('');
    expect(b.items[0].info).toBe('Média');
    expect(b.items[0].color).toBe('var(--c-2)');
    expect(b.variant).toBe('boxed');
    expect(b.columns).toBe(6);
    expect(b.emptyText).toBe('n/d');

    const low = validateBlock({
      type: 'kpis',
      items: [{ label: 'a', value: '1' }],
      columns: 0,
    }) as Extract<Block, { type: 'kpis' }>;
    expect(low.columns).toBe(1);
  });
});

describe('stages (BlockValidator parity)', () => {
  const steps = [
    { label: 'A', value: 10 },
    { label: 'B', value: 20 },
  ];

  it('drops a dangling annotation but keeps the block', () => {
    const b = validateBlock({
      type: 'stages',
      steps,
      annotations: [
        { after: 0, kind: 'ratio', value: 200, dir: 'up', tone: 'pos' },
        { after: 5, kind: 'ratio', value: 1 },
        { after: -1, kind: 'ratio', value: 1 },
        { after: 0, kind: 'sorcery', value: 1 },
        { after: 0, kind: 'delta' },
      ],
    }) as Extract<Block, { type: 'stages' }>;

    expect(b.annotations).toHaveLength(1);
    expect(b.annotations![0].after).toBe(0);
  });

  it('carries per-step tone/format/color and clamps the indent', () => {
    const b = validateBlock({
      type: 'stages',
      steps: [
        { label: 'A', value: 10, tone: 'neg', format: { kind: 'currency' }, color: 'var(--c-2)' },
        { label: 'B', value: 20 },
        { label: 'Ghost' },
      ],
      widthMode: 'value',
      indentPct: 99,
    }) as Extract<Block, { type: 'stages' }>;

    expect(b.steps).toHaveLength(2);
    expect(b.steps[0].tone).toBe('neg');
    expect(b.steps[0].format?.kind).toBe('currency');
    expect(b.steps[0].color).toBe('var(--c-2)');
    expect(b.widthMode).toBe('value');
    expect(b.indentPct).toBe(20);
  });

  it('is null with no usable step', () => {
    expect(validateBlock({ type: 'stages', steps: [{ label: 'A' }] })).toBeNull();
  });
});
