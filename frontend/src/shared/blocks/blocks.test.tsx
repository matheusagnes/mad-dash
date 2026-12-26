import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { BlockRenderer } from './BlockRenderer';
import { blockToRows } from './blockToRows';
import { validateBlock } from './contract/validate';
import type { Block } from './types';

// ECharts needs real layout (and a canvas/SVG surface) that jsdom does not
// provide; the option translator is covered directly in echarts/options.test.
// Here we only assert the DISPATCH: the right renderer receives the block.
vi.mock('./echarts/EChart', () => ({
  EChart: ({ block }: { block: { type: string } }) => (
    <div data-testid="echart" data-chart-type={block.type} />
  ),
}));

function renderBlock(block: Block) {
  return render(
    <div className="md-blocks">
      <BlockRenderer block={block} />
    </div>,
  );
}

describe('BlockRenderer — chart types', () => {
  it.each(['scatter', 'combo', 'gauge'] as const)('routes %s to the chart renderer', (type) => {
    const blocks: Record<string, Block> = {
      scatter: { type: 'scatter', points: [{ x: 1, y: 2 }] },
      combo: {
        type: 'combo',
        categories: ['Jan'],
        bars: [{ name: 'Revenue', color: 'var(--c-1)', values: [1] }],
        lines: [{ name: 'Margin', color: 'var(--c-2)', points: [2] }],
      },
      gauge: { type: 'gauge', value: 70, max: 100 },
    };
    renderBlock(blocks[type]);
    expect(screen.getByTestId('echart')).toHaveAttribute('data-chart-type', type);
  });

  it('renders a chart block title and unit in the head', () => {
    renderBlock({ type: 'scatter', title: 'ROI', points: [{ x: 1, y: 2 }] });
    expect(screen.getByText('ROI')).toBeInTheDocument();
  });
});

describe('BlockRenderer — progress', () => {
  it('renders one labeled bar per item, clamped to the max', () => {
    renderBlock({
      type: 'progress',
      items: [
        { label: 'Docs', value: 3, max: 8 },
        { label: 'Over', value: 20, max: 10 },
      ],
    });

    expect(screen.getByText('Docs')).toBeInTheDocument();
    const fills = document.querySelectorAll('.prog-fill');
    expect(fills).toHaveLength(2);
    expect((fills[0] as HTMLElement).style.width).toBe('37.5%');
    // A value over target fills the bar rather than overflowing it.
    expect((fills[1] as HTMLElement).style.width).toBe('100%');
  });

  it('shows the server-computed percent label when present', () => {
    renderBlock({ type: 'progress', items: [{ label: 'Docs', value: 3, max: 8, sub: '37.5%' }] });
    expect(screen.getByText('37.5%')).toBeInTheDocument();
  });
});

describe('BlockRenderer — trend', () => {
  const base = { type: 'trend' as const, value: 150, points: [100, 120, 150] };

  it('renders the big number, a positive delta and the sparkline', () => {
    renderBlock({ ...base, previousValue: 120, deltaPct: 25, unit: 'R$', label: 'This month' });

    expect(screen.getByText(/150/)).toBeInTheDocument();
    expect(screen.getByText('R$')).toBeInTheDocument();
    expect(screen.getByText('This month')).toBeInTheDocument();
    expect(screen.getByText(/\+25%/)).toBeInTheDocument();
    expect(document.querySelector('.trend')).toHaveClass('tone-pos');
    expect(document.querySelector('.trend-spark-line')).toBeInTheDocument();
  });

  it('tones a fall negative and flips it when invert is set', () => {
    const { unmount } = renderBlock({ ...base, value: 90, deltaPct: -25 });
    expect(document.querySelector('.trend')).toHaveClass('tone-neg');
    expect(screen.getByText(/-25%/)).toBeInTheDocument();
    unmount();

    // Cost/churn: going DOWN is the win.
    renderBlock({ ...base, value: 90, deltaPct: -25, invert: true });
    expect(document.querySelector('.trend')).toHaveClass('tone-pos');
  });

  it('renders an em dash and no tone when the delta is undefined', () => {
    renderBlock({ type: 'trend', value: 42, points: [42] });

    expect(screen.getByText('—')).toBeInTheDocument();
    expect(document.querySelector('.trend')).toHaveClass('tone-neutral');
    // A single bucket cannot draw a line between two points.
    expect(document.querySelector('.trend-spark')).toBeNull();
  });

  it('stays neutral on a flat delta', () => {
    renderBlock({ ...base, deltaPct: 0 });
    expect(document.querySelector('.trend')).toHaveClass('tone-neutral');
    expect(screen.getByText('0%')).toBeInTheDocument();
  });

  it('places the sparkline points oldest-left, newest-right', () => {
    renderBlock({ type: 'trend', value: 3, points: [1, 2, 3] });
    const pts = document.querySelector('.trend-spark-line')?.getAttribute('points') ?? '';
    const ys = pts.split(' ').map((p) => Number(p.split(',')[1]));
    // Rising series → descending y (SVG y grows downward).
    expect(ys[0]).toBeGreaterThan(ys[2]);
  });

  it('keeps a flat series on the vertical middle instead of dividing by zero', () => {
    renderBlock({ type: 'trend', value: 5, points: [5, 5, 5] });
    const pts = document.querySelector('.trend-spark-line')?.getAttribute('points') ?? '';
    expect(pts.split(' ').every((p) => p.endsWith(',14.00'))).toBe(true);
  });
});

describe('BlockRenderer — trend, kpi card variant', () => {
  const base = { type: 'trend' as const, value: 28119, points: [10, 14, 12, 28] };

  it('draws the executive card: uppercase name, ⓘ, delta pill and caption', () => {
    renderBlock({
      ...base,
      title: 'Vendido no período',
      info: 'Soma das vendas confirmadas',
      caption: 'vs mesmo período do mês ant.',
      deltaPct: 943.4,
      variant: 'kpi',
    });

    expect(document.querySelector('.trend')).toHaveClass('trend-kpi');
    expect(document.querySelector('.trend-name')?.textContent).toBe('Vendido no período');
    // The delta is a corner pill, not the inline foot delta.
    expect(document.querySelector('.trend-pill')).toBeInTheDocument();
    expect(document.querySelector('.trend-delta')).toBeNull();
    expect(screen.getByLabelText('Soma das vendas confirmadas')).toBeInTheDocument();
    expect(screen.getByText('vs mesmo período do mês ant.')).toBeInTheDocument();
    // The generic block head would duplicate the title the card already draws.
    expect(document.querySelector('.block-title')).toBeNull();
  });

  it('the default variant is untouched — pill and card head stay absent', () => {
    renderBlock({ ...base, title: 'Vendas', deltaPct: 12 });
    expect(document.querySelector('.trend')).not.toHaveClass('trend-kpi');
    expect(document.querySelector('.trend-pill')).toBeNull();
    expect(document.querySelector('.trend-delta')).toBeInTheDocument();
    expect(document.querySelector('.block-title')?.textContent).toBe('Vendas');
  });

  it('fills the sparkline for spark:area and hides it for spark:none', () => {
    const { unmount } = renderBlock({ ...base, spark: 'area' });
    const area = document.querySelector('.trend-spark-area');
    expect(area).toBeInTheDocument();
    // The fill closes the stroke down to the baseline, so both end at y=28.
    expect(area?.getAttribute('d')).toMatch(/L100,28 L0,28 Z$/);
    expect(document.querySelector('.trend-spark-line')).toBeInTheDocument();
    unmount();

    renderBlock({ ...base, spark: 'none' });
    expect(document.querySelector('.trend-spark')).toBeNull();
  });

  it('an accent rides in as --blk-accent and marks the block accented', () => {
    renderBlock({ ...base, accent: 'var(--c-4)', variant: 'kpi' });
    const el = document.querySelector('.trend') as HTMLElement;
    expect(el).toHaveClass('trend-accented');
    expect(el.style.getPropertyValue('--blk-accent')).toBe('var(--c-4)');
  });
});

describe('numbers that are missing', () => {
  const block = validateBlock({
    type: 'line',
    xLabels: ['jan', 'fev', 'mar'],
    series: [{ name: 'n', color: '#000', points: [1, 0, 3], missing: [1, 9] }],
  }) as Block;

  it('are no zero in the data nor in an exported file', () => {
    expect(blockToRows(block)?.rows).toEqual([
      ['jan', 1],
      ['fev', ''],
      ['mar', 3],
    ]);
  });

  it('are not the last value of a trend', () => {
    renderBlock({ type: 'trend', value: 0, points: [8, 0], missing: [1] });
    expect(document.querySelector('.trend-val')).toHaveTextContent('—');
  });
});

describe('BlockRenderer — comparisons under a number', () => {
  const change = { kind: 'percent', decimals: 1, signed: true };
  const comparisons = [
    { label: 'Ano anterior', value: '', format: { kind: 'number' } },
    { label: 'Mudou', value: '-0.125', format: change, dir: 'down', tone: 'neg' },
    { label: 'Igual', value: '0', format: change },
  ];

  it.each([
    { type: 'kpis', items: [{ label: 'Receita', value: '10', comparisons }] },
    { type: 'trend', value: 10, points: [8, 10], comparisons },
  ])('shows each one, with its sign, in $type', (block) => {
    renderBlock(block as Block);
    const rows = [...document.querySelectorAll('.cmp-row')].map((row) => row.textContent);
    expect(rows).toEqual(['Ano anterior—', 'Mudou↓ -12,5%', 'Igual0,0%']);
    expect(document.querySelector('.cmp-row.tone-neg')).toHaveTextContent('Mudou');
  });
});

describe('BlockRenderer — kpis', () => {
  const items = [
    { label: 'Ticket contrato', value: '' },
    { label: 'Ticket particular', value: '475.46', color: 'var(--c-1)' },
  ];

  it('boxed variant tints each item with its own accent', () => {
    renderBlock({ type: 'kpis', items, variant: 'boxed' });
    const boxes = document.querySelectorAll('.kpi');
    expect(boxes[0]).toHaveClass('kpi-boxed');
    expect((boxes[1] as HTMLElement).style.getPropertyValue('--blk-accent')).toBe('var(--c-1)');
  });

  it('keeps an item with no value and draws a placeholder instead of dropping it', () => {
    renderBlock({ type: 'kpis', items });
    expect(document.querySelectorAll('.kpi')).toHaveLength(2);
    expect(document.querySelector('.kpi-empty')?.textContent).toBe('—');
  });

  it('honours a custom empty placeholder and a fixed column count', () => {
    renderBlock({ type: 'kpis', items, emptyText: 'n/d', columns: 4 });
    expect(document.querySelector('.kpi-empty')?.textContent).toBe('n/d');
    const grid = document.querySelector('.kpis') as HTMLElement;
    expect(grid).toHaveClass('kpis-fixed');
    expect(grid.style.getPropertyValue('--kpi-cols')).toBe('4');
  });

  it('exposes the per-item ⓘ to assistive tech', () => {
    renderBlock({
      type: 'kpis',
      items: [{ label: 'Ticket', value: '10', info: 'Média por atendimento' }],
    });
    expect(screen.getByLabelText('Média por atendimento')).toBeInTheDocument();
  });

  it('the ⓘ has a TAP path, not only a hover tooltip', async () => {
    const user = userEvent.setup();
    renderBlock({
      type: 'kpis',
      items: [{ label: 'Ticket', value: '10', info: 'Média por atendimento' }],
    });

    const hint = screen.getByLabelText('Média por atendimento');
    // Hover-only would leave the explanation unreachable on a touch screen.
    expect(hint.tagName).toBe('BUTTON');
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument();

    await user.click(hint);
    expect(screen.getByRole('tooltip')).toHaveTextContent('Média por atendimento');

    await user.click(hint);
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument();
  });

  it('a down delta is NOT painted green (the inline style used to win)', () => {
    renderBlock({ type: 'kpis', items: [{ label: 'Churn', value: '3', delta: '2%', dir: 'down' }] });
    const delta = document.querySelector('.kpi-delta') as HTMLElement;
    expect(delta).toHaveClass('down');
    expect(delta.style.color).toBe('');
  });
});

describe('BlockRenderer — stages', () => {
  const block = (over: Record<string, unknown> = {}): Block =>
    ({
      type: 'stages',
      steps: [
        { label: 'Base histórica', value: 1923.33 },
        { label: 'Realizado', value: 28119 },
        { label: 'Saldo', value: 26196, tone: 'pos' },
      ],
      annotations: [
        { after: 0, kind: 'ratio', value: 1462, note: 'da base histórica', dir: 'up', tone: 'pos' },
      ],
      ...over,
    }) as Block;

  it('draws one bar per step and one annotation row between the right two', () => {
    renderBlock(block());

    expect(document.querySelectorAll('.stg-step')).toHaveLength(3);
    const notes = document.querySelectorAll('.stg-note');
    expect(notes).toHaveLength(1);
    expect(notes[0].textContent).toContain('da base histórica');
    expect(notes[0]).toHaveClass('tone-pos');
    // ▲ on BOTH sides, as the reference layout draws it.
    expect(notes[0].textContent?.match(/▲/g)).toHaveLength(2);
  });

  it('is NOT routed to the chart renderer (no ECharts instance)', () => {
    renderBlock(block());
    expect(screen.queryByTestId('echart')).toBeNull();
  });

  it('ladder mode narrows and indents each bar in turn', () => {
    renderBlock(block());
    const steps = [...document.querySelectorAll('.stg-step')] as HTMLElement[];

    expect(steps.map((s) => s.style.width)).toEqual(['100%', '92%', '84%']);
    expect(steps.map((s) => s.style.marginLeft)).toEqual(['0%', '8%', '16%']);
  });

  it('honours a custom indent and the value width mode', () => {
    const { unmount } = renderBlock(block({ indentPct: 4 }));
    expect((document.querySelector('.stg-step') as HTMLElement).style.marginLeft).toBe('0%');
    expect(([...document.querySelectorAll('.stg-step')][1] as HTMLElement).style.width).toBe('96%');
    unmount();

    renderBlock(block({ widthMode: 'value' }));
    const steps = [...document.querySelectorAll('.stg-step')] as HTMLElement[];
    // Proportional to the largest value; nothing is indented.
    expect(steps.map((s) => s.style.marginLeft)).toEqual(['0%', '0%', '0%']);
    expect(parseFloat(steps[1].style.width)).toBe(100);
    expect(parseFloat(steps[0].style.width)).toBeLessThan(20);
  });

  it('a per-step color overrides the shade ladder', () => {
    renderBlock(
      block({
        steps: [
          { label: 'A', value: 1, color: 'var(--c-5)' },
          { label: 'B', value: 2 },
        ],
        annotations: [],
      }),
    );
    const first = document.querySelector('.stg-step') as HTMLElement;
    expect(first.style.getPropertyValue('--stg-hue')).toBe('var(--c-5)');
    expect(first.style.getPropertyValue('--stg-i')).toBe('0');
  });
});

describe('BlockRenderer — stages annotation formatting', () => {
  it('renders a ratio as a percentage number, NOT through Intl percent style', () => {
    // The value is already x100 (the deltaPct convention). Intl's percent
    // style would turn 1462 into "146.200%".
    renderBlock({
      type: 'stages',
      steps: [
        { label: 'A', value: 1 },
        { label: 'B', value: 2 },
      ],
      annotations: [{ after: 0, kind: 'ratio', value: 1462.02, dir: 'up', tone: 'pos' }],
    } as Block);

    expect(document.querySelector('.stg-note-val')?.textContent).toBe('1.462,02%');
  });

  it('a delta keeps the block format (a real quantity, not a ratio)', () => {
    renderBlock({
      type: 'stages',
      format: { kind: 'currency', currency: 'BRL', decimals: 0 },
      steps: [
        { label: 'A', value: 1 },
        { label: 'B', value: 2 },
      ],
      annotations: [{ after: 0, kind: 'delta', value: 26196, dir: 'up', tone: 'pos' }],
    } as Block);

    expect(document.querySelector('.stg-note-val')?.textContent).toContain('26.196');
  });
});

describe('BlockRenderer — callout', () => {
  // A callout cannot flatten into `.cell-block > .block`: that rule strips the
  // border, background and shadow the callout IS. It fills its cell through
  // `block-fill` instead, and a card that loses the class silently goes back
  // to leaving dead space under itself at phone width — in all three skins,
  // since studio, embed and public draw the same component.
  it('carries the fill hook so a reflowed card still covers its cell', () => {
    renderBlock({ type: 'callout', intent: 'warn', title: 'Sem metas', text: 'Base histórica.' });

    const banner = document.querySelector('.callout') as HTMLElement;
    expect(banner).not.toBeNull();
    expect(banner).toHaveClass('block-fill');
    expect(banner).toHaveClass('warn');
  });

  it('defaults to the info intent and keeps the fill hook', () => {
    renderBlock({ type: 'callout', text: 'Sem resultados.' });

    const banner = document.querySelector('.callout') as HTMLElement;
    expect(banner).toHaveClass('info');
    expect(banner).toHaveClass('block-fill');
  });
});
