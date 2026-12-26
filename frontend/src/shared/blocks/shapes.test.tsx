import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { BlockRenderer } from './BlockRenderer';
import { blockToRows } from './blockToRows';
import { validateBlock } from './contract/validate';
import { chartHit } from './drill';
import { contrast, inkOn, mix } from './color';
import { echarts } from './echarts/core';
import { blockToOption, isEChartable, type EChartableBlock } from './echarts/options';
import { setBlockLocale } from './format';
import { MOST_COLOR } from './look-props';
import type { Block } from './types';

afterEach(() => {
  cleanup();
  setBlockLocale('pt-BR');
});

function valid(raw: unknown): Block {
  const block = validateBlock(raw);
  expect(block).not.toBeNull();
  return block!;
}

/** What the reader sees. A chart that is not registered would be empty. */
function drawn(raw: unknown): string {
  const block = valid(raw);
  if (!isEChartable(block)) throw new Error(`${block.type} is not of ECharts`);
  const chart = echarts.init(null, undefined, {
    renderer: 'svg',
    ssr: true,
    width: 640,
    height: 360,
  });
  chart.setOption({ ...blockToOption(block), animation: false });
  const svg = chart.renderToSVGString();
  chart.dispose();
  return svg;
}

const months = ['2026-01-01', '2026-02-01'];
const month = { kind: 'date', date: 'month' };
const shade = { strength: 1 };

describe('the shapes of the charts', () => {
  const shapes: Record<string, [unknown, string[]]> = {
    waterfall: [
      {
        type: 'waterfall',
        total: -20,
        steps: [
          { label: 'Vendas', value: 100, from: 0, to: 100, tone: 'pos' },
          { label: 'Custos', value: -120, from: 100, to: -20, tone: 'neg' },
        ],
      },
      ['Vendas', '+100', '-120', '-20', 'Total'],
    ],
    heatmap: [
      {
        type: 'heatmap',
        labelFormat: month,
        xLabels: months,
        yLabels: ['SP'],
        values: [[7, null]],
        shades: [[shade, null]],
      },
      ['jan 2026', 'fev 2026', 'SP', '>7<'],
    ],
    calendar: [
      {
        type: 'calendar',
        days: [
          { date: '2026-01-05', value: 3, shade },
          { date: '2026-02-10', value: 4, shade },
        ],
      },
      ['jan', 'fev'],
    ],
    radar: [
      {
        type: 'radar',
        max: 10,
        categories: ['Preço', 'Prazo', 'Marca'],
        series: [{ name: 'Nós', values: [1, 2, 3] }],
      },
      ['Preço', 'Prazo', 'Nós'],
    ],
    treemap: [
      {
        type: 'treemap',
        nodes: [{ label: 'Sul', value: 3, children: [{ label: 'PR', value: 3 }] }],
      },
      ['Sul', 'PR'],
    ],
    sunburst: [
      {
        type: 'sunburst',
        nodes: [{ label: 'Sul', value: 3, children: [{ label: 'PR', value: 3 }] }],
      },
      ['Sul', 'PR'],
    ],
    sankey: [
      { type: 'sankey', links: [{ from: 'Busca', to: 'Site', value: 5 }] },
      ['Busca', 'Site'],
    ],
    boxplot: [
      {
        type: 'boxplot',
        axes: { y: 'Prazo' },
        boxes: [
          { label: 'Sul', count: 3, low: 1, q1: 2, median: 3, q3: 4, high: 5, outliers: [9] },
        ],
      },
      ['Sul', 'Prazo'],
    ],
    pie: [
      {
        type: 'pie',
        showValues: true,
        legend: 'off',
        data: [
          { label: 'A', value: 5 },
          { label: 'B', value: 3 },
        ],
      },
      ['A', 'B', '>5<'],
    ],
  };
  it.each(Object.entries(shapes))('draws a %s', (_, [raw, texts]) => {
    const svg = drawn(raw);
    for (const text of texts) expect(svg).toContain(text);
  });

  it('draws the names that the numbers stand for, and clicks with the numbers', () => {
    const labelFormat = { kind: 'weekday' };
    setBlockLocale('en');
    const heatmap = {
      type: 'heatmap',
      labelFormat: { kind: 'hour' },
      yFormat: labelFormat,
      xLabels: ['9'],
      yLabels: ['1'],
      yKey: 'day',
      values: [[5]],
      shades: [[shade]],
    };
    const series = [{ name: 'n', values: [1, 2, 3], points: [1, 2, 3] }];
    const days = ['1', '2', '3'];
    const numbers = days.map((label) => ({ label, value: 5 }));
    const nodes = [{ label: 'x', value: 5, children: [{ label: '1', value: 5 }] }];
    const drawings = [
      heatmap,
      { type: 'line', labelFormat, xLabels: days, series },
      { type: 'bars', labelFormat, categories: days, series },
      { type: 'combo', labelFormat, categories: days, bars: series, lines: series },
      { type: 'bar', labelFormat, data: numbers },
      { type: 'pie', labelFormat, showValues: true, data: numbers },
      { type: 'donut', labelFormat, data: numbers },
      { type: 'funnel', labelFormat, steps: numbers },
      { type: 'waterfall', labelFormat, total: 5, steps: [{ ...numbers[0], from: 0, to: 5 }] },
      { type: 'radar', labelFormat, max: 9, categories: days, series },
      { type: 'treemap', levelFormats: [labelFormat], nodes },
      { type: 'sankey', toFormat: labelFormat, links: [{ from: 'x', to: '1', value: 5 }] },
      {
        type: 'boxplot',
        labelFormat,
        boxes: [{ label: '1', count: 3, low: 1, q1: 2, median: 3, q3: 4, high: 5 }],
      },
    ];
    for (const raw of drawings) expect(drawn(raw), raw.type).toContain('Monday');
    expect(drawn(heatmap)).toContain('09:00');

    const option = blockToOption(valid(heatmap) as EChartableBlock);
    expect(JSON.stringify(option.series)).toContain('"k":{"day":"1"}');
  });

  it('gives the least number the least color', () => {
    const colorsOf = (raw: unknown) => {
      const { series } = blockToOption(valid(raw) as EChartableBlock) as {
        series: Array<{ data: Array<{ itemStyle: { color: string } }> }>;
      };
      return series[0]!.data.map((cell) => cell.itemStyle.color);
    };
    const [least, half, most] = colorsOf({
      type: 'heatmap',
      xLabels: ['a', 'b', 'c'],
      yLabels: ['y'],
      values: [[1, 2, 3]],
      shades: [[null, { strength: 0.5 }, shade]],
    });
    expect(new Set([least, half, most]).size).toBe(3);
    const days = colorsOf({
      type: 'calendar',
      days: [
        { date: '2026-01-01', value: 1 },
        { date: '2026-01-02', value: 3, shade },
      ],
    });
    expect(days).toEqual([least, most]);

    const { container } = render(
      <BlockRenderer block={valid({ type: 'map_br', data: [{ uf: 'SP', value: 1 }] })} />,
    );
    expect(container.querySelector('.brazil-state[style]')?.getAttribute('style')).toContain('12%');
  });

  it('draws a goal, a trend line and the titles of the axes', () => {
    const svg = drawn({
      type: 'bar',
      labelFormat: month,
      data: months.map((label, i) => ({ label, value: 10 + i })),
      goals: [{ label: 'Alvo', value: 500 }],
      trendLines: [{ name: '', points: [10, 11] }],
      axes: { x: 'Mês', y: 'Pedidos' },
    });
    for (const text of ['Alvo: 500', 'Mês', 'Pedidos', 'stroke-dasharray'])
      expect(svg).toContain(text);
    // The axis goes up to the goal, far above the bars.
    expect(svg).toMatch(/>(500|600)</);
  });

  it('writes the share of each number, and the number behind it', () => {
    const block = valid({
      type: 'bars',
      percent: true,
      categories: ['a'],
      series: [
        { name: 'x', values: [30], shares: [0.75] },
        { name: 'y', values: [10], shares: [0.25] },
      ],
    });
    const option = blockToOption(block as never) as {
      series: Array<{
        data: number[];
        tooltip: { valueFormatter: (v: number, i: number) => string };
      }>;
    };
    expect(option.series.map((s) => s.data[0])).toEqual([0.75, 0.25]);
    expect(option.series[0]!.tooltip.valueFormatter(0.75, 0)).toBe('75,0% (30)');
  });
});

describe('the map of Brazil and the plan', () => {
  const map = {
    type: 'map_br',
    data: [{ uf: 'SP', value: 0, shade: { strength: 0 }, k: { uf: 'São Paulo' } }],
    notices: [{ reason: 'unknown_state', count: 3, examples: ['Lisboa', 'XX'] }],
  };
  it('tells no data from zero, and counts what it did not find', () => {
    render(<BlockRenderer block={valid(map)} />);
    expect(screen.getByLabelText('SP: 0')).toBeTruthy();
    expect(screen.getByLabelText('BA: Sem dados')).toBeTruthy();
    expect(
      screen.getByText(/3 linhas não são estados do Brasil e ficaram fora: Lisboa, XX…/),
    ).toBeTruthy();
  });
  it('draws the municipalities of a state, and offers to load them again', async () => {
    const answer = vi
      .fn()
      .mockResolvedValueOnce({ ok: false, status: 503 })
      .mockResolvedValue({
        ok: true,
        json: async () => ({
          view: '0 0 10 10',
          places: [
            ['3509502', 'Campinas', 'M0 0l1 0 0 1z'],
            ['3548500', 'Santos', 'M2 2l1 0 0 1z'],
            ['3500000', '<img src=x>', ''],
          ],
        }),
      });
    vi.stubGlobal('fetch', answer);
    const city = (code: string, name: string, value: number) => ({ uf: 'SP', code, name, value });
    const { container } = render(
      <BlockRenderer
        block={valid({
          type: 'map_br',
          region: 'SP',
          data: [city('3509502', 'Campinas', 3), city('3500000', '<img src=x>', 7)],
        })}
      />,
    );
    fireEvent.click(await screen.findByRole('button', { name: 'Tentar novamente' }));
    expect(await screen.findByLabelText('Campinas: 3')).toBeTruthy();
    expect(answer.mock.calls[1]![0]).toBe('/api/public/v1/places/SP');
    expect(container.querySelector('[aria-hidden="true"] title')?.textContent).toBe(
      'Santos: Sem dados',
    );
    expect(screen.getByText('Ainda sem lugar no desenho: <img src=x> 7')).toBeTruthy();
    vi.unstubAllGlobals();
  });
  it('draws countries in the language of the reader, and comes closer', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({
        ok: true,
        json: async () => ({
          view: '0 0 2000 972',
          places: [['BR', 'Brasil', 'M0 0l1 0 0 1z', 'Brazil', 'Brasil', 'BRA']],
        }),
      }),
    );
    const { container } = render(
      <BlockRenderer
        block={valid({
          type: 'map_br',
          region: 'world',
          data: [{ code: 'BR', name: 'BRA', value: 3 }],
        })}
      />,
    );
    expect(await screen.findByLabelText('Brasil: 3')).toBeTruthy();
    const box = () => container.querySelector('svg')!.getAttribute('viewBox');
    expect(box()).toBe('0 0 2000 972');
    fireEvent.click(screen.getByRole('button', { name: 'Aproximar' }));
    expect(box()).toBe('375 182.25 1250 607.5');
    fireEvent.keyDown(container.querySelector('svg')!, { key: 'ArrowLeft' });
    expect(box()).toBe('125 182.25 1250 607.5');
    fireEvent.click(screen.getByRole('button', { name: 'Mapa inteiro' }));
    expect(box()).toBe('0 0 2000 972');
    vi.unstubAllGlobals();
  });
  it('draws the map of the organization that came with the answer, and nothing else that is in it', () => {
    const { container } = render(
      <BlockRenderer
        block={valid({
          type: 'map_br',
          region: '01kabc',
          drawing: {
            view: '0 0 10 10" onload="alert(1)',
            places: [
              ['s1', '<img src=x onerror=alert(1)>', 'M0 0l1 0 0 1z'],
              ['s2', 'B', '"/><script>alert(1)</script>'],
            ],
          },
          data: [
            { code: 's1', name: '<img src=x onerror=alert(1)>', value: 3 },
            { code: 's2', name: 'B', value: 4 },
          ],
        })}
      />,
    );
    expect(screen.getByLabelText('<img src=x onerror=alert(1)>: 3')).toBeTruthy();
    expect(container.querySelector('img, script')).toBeNull();
    expect(container.querySelector('svg')!.getAttribute('viewBox')).toBe('0 0 600 630');
    expect(container.querySelectorAll('path')).toHaveLength(1);
  });
  it('has a pin for each point, larger with its number, and squares for the ones that are close', () => {
    const onClick = vi.fn();
    const pins = [
      { x: 10, y: 20, label: 'Rio', value: 4, k: { cidade: 'Rio' } },
      { x: 30, y: 40, label: 'Itu', value: 1 },
    ];
    const block = valid({ type: 'map_points', pins });
    const { container, rerender } = render(<BlockRenderer block={block} onDataClick={onClick} />);
    const [large, small] = [...container.querySelectorAll('circle')].map((c) =>
      Number(c.getAttribute('r')),
    );
    expect(large).toBeGreaterThan(small!);
    fireEvent.keyDown(screen.getByRole('button', { name: /Rio: 4/ }), { key: 'Enter' });
    expect(chartHit(block, onClick.mock.calls[0]![0])).toEqual({ cidade: 'Rio' });
    expect(screen.getByLabelText('Itu: 1')).toBeTruthy();
    rerender(
      <BlockRenderer
        block={valid({
          type: 'map_points',
          side: 20,
          pins: [{ x: 0, y: 20, label: '-23, -46', count: 7, shade: { strength: 1 } }],
        })}
      />,
    );
    expect(screen.getByLabelText('-23, -46: 7 pontos')).toBeTruthy();
    expect(container.querySelectorAll('rect')).toHaveLength(1);
  });
  it('says why there is no point at all', () => {
    render(
      <BlockRenderer
        block={valid({
          type: 'map_points',
          pins: [],
          notices: [{ reason: 'no_postal_codes', count: 2 }],
        })}
      />,
    );
    expect(screen.getByText(/2 linhas só têm CEP/)).toBeTruthy();
  });
  it('filters by a state with the keyboard', () => {
    const block = valid(map);
    const onClick = vi.fn();
    render(<BlockRenderer block={block} onDataClick={onClick} />);
    fireEvent.keyDown(screen.getByRole('button'), { key: 'Enter' });
    expect(chartHit(block, onClick.mock.calls[0]![0])).toEqual({ uf: 'São Paulo' });
  });
  it('writes when a task begins, and that it has no end', () => {
    render(
      <BlockRenderer
        block={valid({
          type: 'gantt',
          from: '2026-01-05',
          to: '2026-03-01',
          tasks: [{ label: 'Obra', start: '2026-01-05' }],
        })}
      />,
    );
    expect(screen.getByLabelText('5 jan 2026 – em andamento')).toBeTruthy();
  });
});

describe('looks', () => {
  const low = { tone: 'neg', label: 'Abaixo' };
  it.each([
    {
      type: 'table',
      columns: [{ key: 'n', label: 'N' }],
      rows: [{ n: 1 }, { n: 2 }],
      looks: [{ col: 'n', cells: [low, null] }],
    },
    {
      type: 'pivot',
      rowFields: ['r'],
      colFields: [],
      rowHeaders: [['a'], ['b']],
      colHeaders: [],
      measures: [{ key: 'n' }],
      cells: [[1], [2]],
      looks: [[low], [null]],
    },
    {
      type: 'kpis',
      items: [
        { label: 'x', value: '1', look: low },
        { label: 'y', value: '2' },
      ],
    },
  ])('says in $type what a color means', (raw) => {
    const { container } = render(<BlockRenderer block={valid(raw)} />);
    expect(container.querySelectorAll('.look-neg')).toHaveLength(1);
    expect(container.querySelector('.look-neg')!.textContent).toContain('Abaixo');
  });

  it('drops the colors that do not match the cells', () => {
    const block = valid({
      type: 'pivot',
      rowFields: ['r'],
      colFields: [],
      rowHeaders: [['a'], ['b']],
      colHeaders: [],
      measures: [{ key: 'n' }],
      cells: [[1], [2]],
      looks: [[low]],
    });
    expect(block).toMatchObject({ looks: undefined });
  });

  it('leaves the text readable over any palette', () => {
    const themes = [
      [
        '#ffffff',
        '#1c2433',
        ['#166534', '#92400e', '#b91c1c', '#000000', '#ffffff', '#ffff00', '#0000ff'],
      ],
      [
        '#151b28',
        '#e6eaf2',
        ['#4ade80', '#fbbf24', '#f87171', '#000000', '#ffffff', '#ffff00', '#0000ff'],
      ],
    ] as const;
    for (const [surface, ink, colors] of themes) {
      for (const color of colors) {
        expect(
          contrast(mix(color, surface, MOST_COLOR / 100), ink),
          `${color} on ${surface}`,
        ).toBeGreaterThanOrEqual(4.5);
        expect(contrast(color, inkOn(color)), `label on ${color}`).toBeGreaterThanOrEqual(4.5);
      }
    }
  });
});

it('exports every shape as rows', () => {
  expect(
    blockToRows(
      valid({
        type: 'treemap',
        nodes: [
          {
            label: 'Sul',
            value: 3,
            children: [
              { label: 'PR', value: 2 },
              { label: 'SC', value: 1 },
            ],
          },
        ],
      }),
    ),
  ).toEqual({
    headers: ['', '', ''],
    rows: [
      ['Sul', 'PR', 2],
      ['Sul', 'SC', 1],
    ],
  });
  expect(
    blockToRows(
      valid({ type: 'heatmap', xLabels: ['x'], yLabels: ['a', 'b'], values: [[0], [null]] }),
    )!.rows,
  ).toEqual([
    ['a', 0],
    ['b', ''],
  ]);
});

describe('the ladder', () => {
  const steps = Array.from({ length: 8 }, (_, i) => ({ label: `Step ${i}`, value: 1000 + i }));
  const read = (container: HTMLElement) =>
    [...container.querySelectorAll<HTMLElement>('.stg-bar')].map((bar) => {
      const { backgroundColor, color } = getComputedStyle(bar);
      return contrast(backgroundColor, color);
    });

  afterEach(() => document.documentElement.removeAttribute('style'));

  it.each([
    ['#ffffff', '#1e55e8'],
    ['#151b28', '#7aa2ff'],
    ['#fff8e1', '#e8930c'],
  ])('has texts that are read over every step, on %s with %s', (surface, accent) => {
    document.documentElement.style.setProperty('--surface', surface);
    document.documentElement.style.setProperty('--c-1', accent);
    const { container } = render(<BlockRenderer block={{ type: 'stages', steps }} />);
    const found = read(container);
    expect(found).toHaveLength(8);
    for (const ratio of found) expect(ratio).toBeGreaterThanOrEqual(4.5);
  });

  it('follows a color of the author, and the theme when it changes', async () => {
    const { container } = render(
      <BlockRenderer block={{ type: 'stages', steps: [{ ...steps[0], color: 'var(--c-3)' }] }} />,
    );
    const bar = container.querySelector<HTMLElement>('.stg-bar')!;
    expect(bar.style.color).toBe('rgb(17, 24, 39)');
    document.documentElement.style.setProperty('--c-3', '#101080');
    await waitFor(() => expect(bar.style.color).toBe('rgb(255, 255, 255)'));
  });
});

it('finds a text for every color', () => {
  for (let red = 0; red < 256; red += 15)
    for (let green = 0; green < 256; green += 15)
      for (let blue = 0; blue < 256; blue += 15) {
        const color = mix(`rgb(${red}, ${green}, ${blue})`, '#ffffff', 1);
        expect(contrast(color, inkOn(color)), color).toBeGreaterThanOrEqual(4.5);
      }
});
