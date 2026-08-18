/**
 * Pure fixtures for the lineage tests — NO DOM, no React. Kept apart from
 * test-utils.tsx so the node-environment unit tests (lib/graph) can import
 * them without dragging jsdom stubs in.
 */
import type { LineageEdge, LineageGraph, LineageNode } from '../types';

export const DATASET_ULID = '01J0000000000000000000DST1';
export const WIDGET_ULID = '01J0000000000000000000WID1';
export const DASH_ULID = '01J0000000000000000000DSH1';
export const SOURCE_ULID = '01J0000000000000000000SRC1';

export function node(overrides: Partial<LineageNode> & Pick<LineageNode, 'id' | 'type'>): LineageNode {
  return {
    ulid: null,
    name: overrides.id,
    layer: 'model',
    href: null,
    meta: {},
    ...overrides,
  } as LineageNode;
}

export function edge(
  from: string,
  to: string,
  overrides: Partial<LineageEdge> = {},
): LineageEdge {
  return { from, to, kind: 'reads', confidence: 'certain', origin: null, ...overrides };
}

/**
 * A small but complete workspace: connection → model → (field, metric) →
 * widget → dashboard → subscription, plus one inferred table edge.
 */
export function makeGraph(overrides: Partial<LineageGraph> = {}): LineageGraph {
  const nodes: LineageNode[] = [
    node({
      id: `datasource:${SOURCE_ULID}`,
      type: 'datasource',
      ulid: SOURCE_ULID,
      name: 'Warehouse',
      layer: 'source',
      href: `/connections/${SOURCE_ULID}`,
    }),
    node({
      id: `table:${SOURCE_ULID}:public.orders`,
      type: 'table',
      name: 'public.orders',
      layer: 'source',
    }),
    node({
      id: `dataset:${DATASET_ULID}`,
      type: 'dataset',
      ulid: DATASET_ULID,
      name: 'Vendas',
      href: `/models/${DATASET_ULID}`,
    }),
    node({ id: `field:${DATASET_ULID}:country`, type: 'field', name: 'País' }),
    node({
      id: `widget:${WIDGET_ULID}`,
      type: 'widget',
      ulid: WIDGET_ULID,
      name: 'Receita por país',
      layer: 'visual',
      href: `/widgets/${WIDGET_ULID}/edit`,
    }),
    node({
      id: `dashboard:${DASH_ULID}`,
      type: 'dashboard',
      ulid: DASH_ULID,
      name: 'Visão executiva',
      layer: 'visual',
      href: `/dashboards/${DASH_ULID}`,
    }),
    node({
      id: 'subscription:01J0000000000000000000SUB1',
      type: 'subscription',
      ulid: '01J0000000000000000000SUB1',
      name: 'weekly',
      layer: 'distribution',
      href: `/dashboards/${DASH_ULID}`,
    }),
  ];

  const edges: LineageEdge[] = [
    edge(`datasource:${SOURCE_ULID}`, `table:${SOURCE_ULID}:public.orders`, { kind: 'defines' }),
    edge(`table:${SOURCE_ULID}:public.orders`, `dataset:${DATASET_ULID}`, {
      confidence: 'inferred',
    }),
    edge(`datasource:${SOURCE_ULID}`, `dataset:${DATASET_ULID}`),
    edge(`dataset:${DATASET_ULID}`, `field:${DATASET_ULID}:country`, { kind: 'defines' }),
    edge(`field:${DATASET_ULID}:country`, `widget:${WIDGET_ULID}`, { kind: 'usesField' }),
    edge(`dataset:${DATASET_ULID}`, `widget:${WIDGET_ULID}`),
    edge(`widget:${WIDGET_ULID}`, `dashboard:${DASH_ULID}`, {
      kind: 'places',
      origin: 'published',
    }),
    edge(`dashboard:${DASH_ULID}`, 'subscription:01J0000000000000000000SUB1', {
      kind: 'distributes',
    }),
  ];

  return {
    root: {
      id: `dataset:${DATASET_ULID}`,
      type: 'dataset',
      ulid: DATASET_ULID,
      name: 'Vendas',
      href: `/models/${DATASET_ULID}`,
      meta: {},
    },
    nodes,
    edges,
    truncated: false,
    depth: 8,
    counts: { upstream: 3, downstream: 4 },
    ...overrides,
  };
}
