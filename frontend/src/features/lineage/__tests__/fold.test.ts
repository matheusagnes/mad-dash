import { describe, expect, it } from 'vitest';
import { around, LOOSE, nest, seen, tidy } from '../lib/fold';
import type { LineageEdge, LineageNode } from '../types';
import { edge, node } from './fixtures';

const source = (id: string) => node({ id, type: 'datasource', layer: 'source' });
const table = (id: string) => node({ id, type: 'table', layer: 'source' });
const model = (id: string) => node({ id, type: 'dataset' });
const field = (id: string) => node({ id, type: 'field' });
const widget = (id: string) => node({ id, type: 'widget', layer: 'visual' });
const board = (id: string) => node({ id, type: 'dashboard', layer: 'visual' });
const report = (id: string) => node({ id, type: 'subscription', layer: 'distribution' });

/** Two models; an analysis on both dashboards, one on the second only, and one on none. */
const nodes: LineageNode[] = [
  ...[source('db'), table('orders'), model('sales'), field('country'), model('stock')],
  ...[
    widget('shared'),
    widget('own'),
    widget('alone'),
    board('one'),
    board('two'),
    report('weekly'),
  ],
];
const edges: LineageEdge[] = [
  edge('db', 'orders', { kind: 'defines' }),
  edge('orders', 'sales', { confidence: 'inferred' }),
  edge('db', 'stock'),
  edge('sales', 'country', { kind: 'defines' }),
  edge('sales', 'shared'),
  edge('country', 'shared', { kind: 'usesField' }),
  edge('stock', 'own'),
  edge('stock', 'alone'),
  edge('shared', 'one', { kind: 'places', origin: 'draft' }),
  edge('shared', 'one', { kind: 'places', origin: 'published' }),
  edge('shared', 'two', { kind: 'places' }),
  edge('own', 'two', { kind: 'places' }),
  edge('one', 'weekly', { kind: 'distributes' }),
];
const lineage = nest(nodes, edges);
const show = (open: string[] = [], more: { term?: string; chosen?: string } = {}) => {
  const view = seen(lineage, { open: new Set(open), ...more });
  return {
    ...view,
    ids: view.columns.map(({ rows }) => rows.map((row) => row.id)),
    drawn: view.lines.map((line) => `${line.from}>${line.to}`).sort(),
    bright: view.lines
      .filter((line) => line.onPath)
      .map((line) => `${line.from}>${line.to}`)
      .sort(),
  };
};

describe('the folded lineage', () => {
  it('opens with the models and the dashboards, and the lines of what is inside of them', () => {
    const { ids, drawn, lines } = show();
    expect(ids).toEqual([['db'], ['sales', 'stock'], ['one', 'two', LOOSE]]);
    expect(drawn).toEqual([
      ...['db>sales', 'db>stock', 'sales>one', 'sales>two', `stock>${LOOSE}`, 'stock>two'],
    ]);
    expect(lines.find((line) => line.to === 'sales')?.inferred).toBe(true);
  });

  it('shows the parts of what is open, each one once and under it', () => {
    const { columns, ids, drawn } = show(['sales', 'one', 'two']);
    expect(ids.slice(1)).toEqual([
      ['sales', 'country', 'stock'],
      ['one', 'shared', 'two', 'own', LOOSE],
      ['weekly'],
    ]);
    expect(columns[1]!.rows.map((row) => row.depth)).toEqual([0, 1, 0]);
    expect(columns[2]!.rows[0]).toMatchObject({ size: 2, isOpen: true });
    expect(drawn).toContain('country>shared');
    expect(drawn).toContain('one>weekly');
  });

  it('lights what is before and after the chosen object, and nothing beside it', () => {
    const own = show([], { chosen: 'two' });
    // An analysis of this dashboard is also on the other one, which does not depend on it.
    expect([...own.lit!].sort()).toEqual(['db', 'sales', 'stock', 'two']);
    expect(own.bright).toEqual(['db>sales', 'db>stock', 'sales>two', 'stock>two']);

    const start = show(around(lineage, 'country'), { chosen: 'country' });
    expect([...start.lit!].sort()).toEqual(['country', 'db', 'one', 'sales', 'two']);
    expect(show([], { chosen: 'alone' }).lit).toContain(LOOSE);
  });

  it('draws a line to the copy of a table, which is in the same column', () => {
    const copied = nest(
      [...nodes, source('lake'), table('copy')],
      [...edges, edge('lake', 'copy', { kind: 'defines' }), edge('orders', 'copy')],
    );
    const drawn = (open: string[]) =>
      seen(copied, { open: new Set(open) }).lines.map((line) => `${line.from}>${line.to}`);
    expect(drawn([])).toContain('db>lake');
    expect(drawn(['db', 'lake'])).toContain('orders>copy');
    expect(drawn(['db', 'lake'])).not.toContain('db>orders');
  });

  it('finds what is folded, with what it is inside of', () => {
    expect(show([], { term: 'COUNTRY' }).ids).toEqual([['sales', 'country']]);
    expect(show([], { term: 'nothing' }).ids).toEqual([]);
  });

  it('puts an object near what it comes from, with its parts', () => {
    const view = seen(lineage, { open: new Set(['two']) });
    const turned = { ...view, columns: view.columns.map((c) => ({ ...c, rows: [...c.rows] })) };
    turned.columns[1]!.rows.reverse();
    expect(
      tidy(turned)[2]!
        .rows.map((row) => row.id)
        .at(-1),
    ).toBeDefined();
    const rows = tidy(turned)[2]!.rows.map((row) => row.id);
    expect(rows.slice(rows.indexOf('two'), rows.indexOf('two') + 3)).toEqual([
      'two',
      'shared',
      'own',
    ]);
  });

  it('takes two thousand objects at once', () => {
    const many: LineageNode[] = [source('db')];
    const links: LineageEdge[] = [];
    for (let m = 0; m < 20; m++) {
      many.push(model(`m${m}`));
      links.push(edge('db', `m${m}`));
      for (let f = 0; f < 40; f++) {
        many.push(field(`m${m}f${f}`));
        links.push(edge(`m${m}`, `m${m}f${f}`, { kind: 'defines' }));
      }
    }
    for (let d = 0; d < 60; d++) {
      many.push(board(`d${d}`));
      for (let w = 0; w < 19; w++) {
        const id = `d${d}w${w}`;
        many.push(widget(id));
        links.push(edge(id, `d${d}`, { kind: 'places' }), edge(`m${d % 20}`, id));
        for (let f = 0; f < 4; f++) {
          links.push(edge(`m${d % 20}f${(w + f) % 40}`, id, { kind: 'usesField' }));
        }
      }
    }
    expect(many.length).toBeGreaterThan(2000);
    const started = performance.now();
    const big = nest(many, links);
    const closed = seen(big, { open: new Set(), chosen: 'm0' });
    tidy(closed);
    tidy(seen(big, { open: new Set(many.map(({ id }) => id)) }));
    const took = performance.now() - started;
    expect(closed.columns.map(({ rows }) => rows.length)).toEqual([1, 20, 60]);
    expect(closed.lines).toHaveLength(80);
    // A few ms on a laptop. This only catches what grows with the square of the objects.
    expect(took).toBeLessThan(1000);
    console.info(
      `lineage of ${many.length} objects and ${links.length} links: ${took.toFixed(0)} ms`,
    );
  });
});
