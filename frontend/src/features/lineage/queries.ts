/**
 * TanStack Query layer for lineage.
 *
 * The server rebuilds the graph from the stored definitions and bumps a
 * per-organization cache version on every write, so the client can hold an
 * answer for a while without going stale in a way anyone notices. The badge
 * counts are fetched ONCE PER LIST PAGE (one request for every card on it) —
 * a per-card query would be the N+1 this feature exists to avoid.
 *
 * `enabled` is used everywhere a panel is collapsed or a dialog is closed:
 * lineage is context, not content, and it must never cost a request until
 * someone actually looks.
 */
import { useQuery } from '@tanstack/react-query';
import { lineageApi, type LineageDirection } from './api';
import type { LineageCountType } from './types';

/** Lineage moves when content moves — a minute of staleness is invisible. */
const STALE_MS = 60_000;

export const lineageKeys = {
  all: ['lineage'] as const,
  graph: (node: string, direction: LineageDirection, depth?: number) =>
    [...lineageKeys.all, 'graph', node, direction, depth ?? 'max'] as const,
  impact: (node: string) => [...lineageKeys.all, 'impact', node] as const,
  counts: (type: LineageCountType) => [...lineageKeys.all, 'counts', type] as const,
  overview: () => [...lineageKeys.all, 'overview'] as const,
  datasetUsage: (ulid: string) => [...lineageKeys.all, 'datasetUsage', ulid] as const,
};

export function useLineageGraph(node: string, direction: LineageDirection = 'both', enabled = true) {
  return useQuery({
    queryKey: lineageKeys.graph(node, direction),
    queryFn: () => lineageApi.graph(node, direction),
    staleTime: STALE_MS,
    enabled: enabled && node !== '',
  });
}

export function useLineageImpact(node: string, enabled = true) {
  return useQuery({
    queryKey: lineageKeys.impact(node),
    queryFn: () => lineageApi.impact(node),
    staleTime: STALE_MS,
    enabled: enabled && node !== '',
  });
}

export function useLineageCounts(type: LineageCountType, enabled = true) {
  return useQuery({
    queryKey: lineageKeys.counts(type),
    queryFn: () => lineageApi.counts(type),
    staleTime: STALE_MS,
    enabled,
  });
}

export function useLineageOverview(enabled = true) {
  return useQuery({
    queryKey: lineageKeys.overview(),
    queryFn: () => lineageApi.overview(),
    staleTime: STALE_MS,
    enabled,
  });
}

export function useDatasetUsage(ulid: string | undefined, enabled = true) {
  return useQuery({
    queryKey: lineageKeys.datasetUsage(ulid ?? ''),
    queryFn: () => lineageApi.datasetUsage(ulid as string),
    staleTime: STALE_MS,
    enabled: enabled && Boolean(ulid),
  });
}
