/** What the pages of the server say of a card against what the screen does. */
import { cleanup, render } from '@testing-library/react';
import { afterEach, describe as group, expect, it } from 'vitest';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { setBlockLocale } from '@/shared/blocks/format';
import type { Block } from '@/shared/blocks/types';
import { type Cell, describe as describeIn, notices, type Piece } from './card';

const describe = (block: Block, room = { cells: 5000, rest: 0 }) => describeIn(block, room);

afterEach(() => {
  cleanup();
  setBlockLocale(null);
});

const EVIL = '<img src=x onerror=alert(1)>';
const brl = { kind: 'currency', currency: 'BRL' } as const;

const blocks: Record<string, Block> = {
  kpis: {
    type: 'kpis',
    items: [
      {
        label: 'Vendas',
        value: '1234.5',
        format: brl,
        delta: '8%',
        dir: 'down',
        sub: 'no mês',
        look: { tone: 'warn', label: 'Abaixo do combinado' },
        comparisons: [
          { label: 'Mês passado', value: '1340', format: brl, tone: 'neg', dir: 'down' },
          { label: '', goal: true, value: '2000', format: brl, reached: 0.617 },
        ],
      },
      { label: EVIL, value: '—' },
    ],
  },
  trend: {
    type: 'trend',
    title: 'Receita',
    label: 'dezembro',
    caption: 'até ontem',
    value: 1500,
    previousValue: 1200,
    deltaPct: 25,
    points: [1000, 1200, 1500],
    format: brl,
    look: { tone: 'pos' },
  },
  table: {
    type: 'table',
    note: 'Valores sem frete',
    columns: [
      { key: 'uf', label: 'Estado' },
      { key: 'cidade', label: 'Cidade' },
      { key: 'total', label: 'Total', align: 'right', format: brl },
      { key: 'media', label: 'Média', align: 'right', format: { kind: 'number', noSum: true } },
    ],
    rows: [
      { uf: 'SP', cidade: 'Campinas', total: 10.5, media: 2 },
      { uf: 'SP', cidade: 'Santos', total: 20, media: 4 },
      { uf: 'RJ', cidade: EVIL, total: -5, media: 6 },
    ],
    groupBy: 'uf',
    totals: ['total', 'media'],
    totalRow: { media: 3.7 },
    subtotalRows: [{ group: 'SP', values: { media: 3.1 } }],
    looks: [{ col: 'total', cells: [{ tone: 'pos', label: 'Ótimo' }, null, { tone: 'neg' }] }],
  },
  pivot: {
    type: 'pivot',
    rowFields: ['Região', 'Mês'],
    colFields: ['Canal'],
    rowHeaders: [
      ['Sul', '2026-01-01'],
      ['Sul', '2026-02-01'],
    ],
    colHeaders: [['Loja'], ['Site']],
    measures: [{ key: 'v', label: 'Vendas', format: brl }],
    cells: [
      [1, 2],
      [3, null],
    ],
    rowTotals: [[3], [3]],
    colTotals: [4, 2],
    grandTotal: [6],
    rowFormats: [null, { kind: 'date', date: 'month' }],
  },
  stages: {
    type: 'stages',
    steps: [
      { label: 'Visitas', value: 900 },
      { label: 'Compras', value: 90 },
    ],
    annotations: [{ after: 0, kind: 'pct', value: 10.257, note: 'compram' }],
  },
  map_br: {
    type: 'map_br',
    title: 'Vendas por estado',
    data: [
      { uf: 'SP', value: 1500, shade: { strength: 1 } },
      { uf: 'BA', value: 20, shade: { strength: 0 } },
    ],
  },
  gantt: {
    type: 'gantt',
    from: '2026-01-01',
    to: '2026-01-31',
    tasks: [{ label: EVIL, start: '2026-01-10' }],
  },
  progress: { type: 'progress', items: [{ label: 'Norte', value: 30, max: 120 }] },
  list: {
    type: 'list',
    items: [
      { title: 'Pedido 7', sub: 'Ana', right: 'R$ 5', badge: { label: 'Pago', tone: 'pos' } },
    ],
  },
  timeline: { type: 'timeline', items: [{ time: '10:00', title: 'Saiu', sub: 'Loja 2' }] },
  detail: { type: 'detail', items: [{ label: 'Cliente', value: EVIL }] },
  callout: { type: 'callout', title: 'Atenção', text: 'Falta conferir' },
  badges: { type: 'badges', items: [{ label: 'Novo' }] },
};

const cellTexts = (cell: Cell) => [cell.text, cell.sign?.text ?? ''];

/** Everything that a page says, with the texts of its drawings. */
const said = (pieces: Piece[]): string =>
  pieces
    .flatMap((piece) => {
      switch (piece.kind) {
        case 'image': {
          const { documentElement } = new DOMParser().parseFromString(piece.svg, 'image/svg+xml');
          expect(documentElement.querySelector('parsererror, img, script')).toBeNull();
          return [...documentElement.querySelectorAll('text')].map((text) => text.textContent);
        }
        case 'figures':
          return piece.items.flatMap((it) => [it.label, it.value, ...it.lines.map((l) => l.text)]);
        case 'table':
          return [...piece.header, ...piece.rows].flat().flatMap(cellTexts);
        case 'words':
          return [piece.words.text];
      }
    })
    .join('\n');

const plain = (text: string) => text.replace(/\s+/g, ' ').trim();

/** What a page has in another way, or not at all: the head, what only is read aloud, and buttons. */
const ELSEWHERE =
  '.block-head, .look-hidden, title, .gantt-head, .gantt-label, .trend-name, .tbl-foot-btn';

group('a page says what the screen does', () => {
  it.each(Object.entries(blocks))('%s', (_kind, block) => {
    setBlockLocale('pt-BR');
    const { container } = render(<BlockRenderer block={block} />);
    container.querySelectorAll(ELSEWHERE).forEach((element) => element.remove());
    const walker = document.createTreeWalker(container, NodeFilter.SHOW_TEXT);
    const texts: string[] = [];
    while (walker.nextNode()) texts.push(plain(walker.currentNode.textContent ?? ''));

    const page = plain(said(describe(block)));
    expect(texts.filter((text) => text && !page.includes(text))).toEqual([]);
    expect(page).not.toBe('');
  });
});

it('gives a table the colors of its rules, and only to their cells', () => {
  const [table] = describe(blocks.table);
  if (table.kind !== 'table') throw new Error(table.kind);
  const cells = table.rows.flat().filter((cell) => cell.sign);
  expect(cells.map((cell) => [cell.sign!.text, cell.text])).toEqual([
    ['✓', expect.stringContaining('10,50')],
    ['✗', expect.stringContaining('5,00')],
  ]);
  for (const cell of cells) expect(cell.fill).toMatch(/^#[0-9a-f]{6}$/);
});

it('keeps the rows and the places of a table together', () => {
  for (const kind of ['table', 'pivot']) {
    const [table] = describe(blocks[kind]);
    if (table.kind !== 'table') throw new Error(table.kind);
    const taken: number[] = [];
    for (const row of [...table.header, ...table.rows]) {
      const own = row.reduce((sum, cell) => sum + (cell.span ?? 1), 0);
      expect(own + (taken.shift() ?? 0)).toBe(table.widths.length);
      for (const cell of row) {
        for (let i = 0; i < (cell.tall ?? 1) - 1; i++) {
          taken[i] = (taken[i] ?? 0) + (cell.span ?? 1);
        }
      }
    }
  }
});

it('says what was left out', () => {
  const block = { ...blocks.map_br, notices: [{ reason: 'unknown_state', count: 2 }] } as Block;
  expect(said(notices(block))).toContain('2 linhas não são estados do Brasil');
});

it('writes the largest municipalities, which nobody can point at', () => {
  const data = [
    { uf: 'SP', code: '1', name: 'Campinas', value: 3 },
    { uf: 'SP', code: '2', name: 'Santos & <b>', value: 7 },
  ];
  const outlines = {
    view: '0 0 10 20',
    places: [
      ['1', 'Campinas', 'M0 0l1 0 0 1z'],
      ['2', 'Santos & <b>', 'M2 2l1 0 0 1z'],
      ['3', 'Itu', 'M4 4l1 0 0 1z'],
    ],
  };
  const room = { cells: 5000, rest: 0 };
  const pieces = describeIn({ type: 'map_br', region: 'SP', data }, room, outlines);
  const [map] = pieces;
  if (map.kind !== 'image') throw new Error(map.kind);
  expect([map.width, map.height, map.svg.match(/<path/g)?.length]).toEqual([10, 20, 3]);
  expect(said(pieces)).toContain('Maiores: Santos & <b> 7 · Campinas 3');
});

it('draws points, and a map of the organization', () => {
  const room = { cells: 5000, rest: 0 };
  const bad = '<script>alert(1)</script>';
  const drawing = {
    view: '0 0 100 50',
    places: [
      ['s1', bad, 'M0 0l1 0 0 1z'],
      ['s2', 'B', `"/>${bad}`],
    ],
  };
  const pins = [
    { x: 5, y: 6, label: 'Itu', value: 1 },
    { x: 7, y: 8, label: bad, value: 9 },
  ];
  const pieces = describeIn({ type: 'map_points', drawing, pins }, room);
  const [map] = pieces;
  if (map.kind !== 'image') throw new Error(map.kind);
  expect([map.width, map.height, map.svg.match(/<circle/g)?.length]).toEqual([100, 50, 2]);
  expect(map.svg).not.toContain('script');
  expect(said(pieces)).toContain(`Maiores: ${bad} 9 · Itu 1`);

  const squares = describeIn(
    { type: 'map_points', side: 10, pins: [{ x: 0, y: 10, label: '1, 2', count: 4 }] },
    room,
  );
  if (squares[0].kind !== 'image') throw new Error(squares[0].kind);
  expect(squares[0].svg.match(/<rect/g)).toHaveLength(1);

  const own = describeIn(
    { type: 'map_br', region: '01k', drawing, data: [{ code: 's1', name: bad, value: 1 }] },
    room,
  );
  if (own[0].kind !== 'image') throw new Error(own[0].kind);
  expect(own[0].svg).not.toContain('script');
});

it('takes as a color nothing that is not one', () => {
  const bad = '#fff"/><script>alert(1)</script>';
  const pieces = describe({ ...blocks.trend, accent: bad } as Block);
  expect(JSON.stringify(pieces)).not.toContain('script');
  const step = { label: 'a', value: 1, color: bad };
  expect(JSON.stringify(describe({ type: 'stages', steps: [step] }))).not.toContain('script');
});

it('paints the small chart as the author chose, and the number as the screen does', () => {
  const [figures] = describe({ ...blocks.trend, accent: '#123456' } as Block);
  if (figures.kind !== 'figures') throw new Error(figures.kind);
  expect(figures.items[0].svg).toContain('#123456');
  expect(figures.items[0].color).toBeUndefined();
});

it('says how many rows are not on the page, and keeps the total', () => {
  const rows = Array.from({ length: 300 }, (_, i) => ({ n: i, x: 'a' }));
  const columns = [
    { key: 'x', label: 'x' },
    { key: 'n', label: 'n' },
  ];
  const big: Block = { type: 'table', columns, rows, totals: ['n'] };
  const cut = (room: { cells: number; rest: number }) => {
    const [table, words] = describe(big, room);
    if (table.kind !== 'table') throw new Error(table.kind);
    expect(table.rows.at(-1)![1].text).toBe('44.850');
    return [table.rows.length - 1, words?.kind === 'words' && words.words.text];
  };
  setBlockLocale('pt-BR');
  expect(cut({ cells: 5000, rest: 0 })).toEqual([250, 'Há mais 50 linhas, que não couberam aqui']);
  expect(cut({ cells: 20, rest: 1000 })).toEqual([
    10,
    'Há mais 1.290 linhas, que não couberam aqui',
  ]);
  expect(cut({ cells: 0, rest: -1 })).toEqual([1, 'Há mais linhas, que não couberam aqui']);
  const wide = { ...big, columns: Array.from({ length: 31 }, () => columns[0]) };
  expect(describe(wide)).toEqual([
    { kind: 'words', words: { text: expect.stringContaining('31 colunas'), color: '#526176' } },
  ]);
});
