/**
 * The pure half of the feature: direction splitting, impact grouping and the
 * layered layout. These run without React because every visual decision the
 * panel and the graph make is derived from them — if they are right, the
 * components only have to render.
 */
import { describe, expect, it } from 'vitest';
import { edgePath, groupForImpact, layout, matches, NODE_WIDTH, reachable } from '../lib/graph';
import type { LineageNode } from '../types';
import { DASH_ULID, DATASET_ULID, edge, makeGraph, node, SOURCE_ULID, WIDGET_ULID } from './fixtures';

describe('reachable', () => {
  const graph = makeGraph();
  const root = `dataset:${DATASET_ULID}`;

  it('walks downstream through fields to widgets, dashboards and subscriptions', () => {
    const found = reachable(graph, root, 'downstream');

    expect(found).toContain(`widget:${WIDGET_ULID}`);
    expect(found).toContain(`dashboard:${DASH_ULID}`);
    expect(found).toContain('subscription:01J0000000000000000000SUB1');
    expect(found).not.toContain(`datasource:${SOURCE_ULID}`);
  });

  it('walks upstream to the tables and the connection', () => {
    const found = reachable(graph, root, 'upstream');

    expect(found).toContain(`datasource:${SOURCE_ULID}`);
    expect(found).toContain(`table:${SOURCE_ULID}:public.orders`);
    expect(found).not.toContain(`widget:${WIDGET_ULID}`);
  });

  it('never returns the root itself', () => {
    expect(reachable(graph, root, 'downstream')).not.toContain(root);
  });

  it('terminates on a cycle', () => {
    const cyclic = { edges: [edge('a', 'b'), edge('b', 'c'), edge('c', 'a')] };

    expect([...reachable(cyclic, 'a', 'downstream')].sort()).toEqual(['b', 'c']);
  });

  it('is empty for an unknown root', () => {
    expect(reachable(makeGraph(), 'dataset:nope', 'downstream').size).toBe(0);
  });
});

describe('groupForImpact', () => {
  it('drops structural types and orders the rest', () => {
    const groups = groupForImpact([
      node({ id: 'field:x', type: 'field' }),
      node({ id: 'table:x', type: 'table' }),
      node({ id: 'metric:x', type: 'metric' }),
      node({ id: 'dashboard:x', type: 'dashboard' }),
      node({ id: 'widget:x', type: 'widget' }),
      node({ id: 'subscription:x', type: 'subscription' }),
    ]);

    expect(groups.map((group) => group.type)).toEqual(['widget', 'dashboard', 'subscription']);
  });

  it('keeps a type the order does not name rather than hiding it', () => {
    const groups = groupForImpact([
      node({ id: 'widget:x', type: 'widget' }),
      node({ id: 'newthing:x', type: 'newthing' as never }),
    ]);

    expect(groups.map((group) => group.type)).toEqual(['widget', 'newthing']);
  });

  it('keeps tables and fields when they are asked for (the upstream section)', () => {
    const groups = groupForImpact(
      [node({ id: 'table:x', type: 'table' }), node({ id: 'datasource:x', type: 'datasource' })],
      { structural: true },
    );

    expect(groups.map((group) => group.type)).toEqual(['datasource', 'table']);
  });
});

describe('layout', () => {
  it('puts each layer in its own column, left to right', () => {
    const nodes: LineageNode[] = [
      node({ id: 'a', type: 'datasource', layer: 'source' }),
      node({ id: 'b', type: 'dataset', layer: 'model' }),
      node({ id: 'c', type: 'widget', layer: 'visual' }),
      node({ id: 'd', type: 'subscription', layer: 'distribution' }),
    ];

    const placement = layout(nodes);

    expect(placement.columns.map((column) => column.layer)).toEqual([
      'source',
      'model',
      'visual',
      'distribution',
    ]);
    const xs = placement.columns.map((column) => column.x);
    expect([...xs].sort((first, second) => first - second)).toEqual(xs);
  });

  it('skips empty layers instead of leaving a gap', () => {
    const placement = layout([
      node({ id: 'a', type: 'datasource', layer: 'source' }),
      node({ id: 'c', type: 'widget', layer: 'visual' }),
    ]);

    expect(placement.columns).toHaveLength(2);
    expect(placement.columns[0].x).toBeLessThan(placement.columns[1].x);
  });

  it('stacks nodes of one layer without overlapping', () => {
    const placement = layout([
      node({ id: 'a', type: 'dataset', layer: 'model' }),
      node({ id: 'b', type: 'dataset', layer: 'model' }),
    ]);

    const [first, second] = placement.columns[0].nodes;
    expect(second.y).toBeGreaterThan(first.y);
    expect(placement.height).toBeGreaterThan(second.y);
  });

  it('has a usable size even when it is empty', () => {
    const placement = layout([]);

    expect(placement.width).toBeGreaterThan(0);
    expect(placement.height).toBeGreaterThan(0);
    expect(placement.columns).toEqual([]);
  });
});

describe('edgePath', () => {
  it('leaves the right edge of the source and lands on the left edge of the target', () => {
    const from = { node: node({ id: 'a', type: 'dataset' }), x: 0, y: 0 };
    const to = { node: node({ id: 'b', type: 'widget' }), x: 300, y: 60 };

    const path = edgePath(from, to);

    expect(path.startsWith(`M ${NODE_WIDTH} `)).toBe(true);
    expect(path).toContain('300');
  });
});

describe('matches', () => {
  const target = node({ id: 'a', type: 'dataset', name: 'Análise de Vendas' });

  it('is accent- and case-insensitive', () => {
    expect(matches(target, 'analise')).toBe(true);
    expect(matches(target, 'VENDAS')).toBe(true);
  });

  it('matches everything on an empty term', () => {
    expect(matches(target, '')).toBe(true);
  });

  it('rejects a miss', () => {
    expect(matches(target, 'pedidos')).toBe(false);
  });
});
