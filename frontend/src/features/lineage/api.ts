import { api } from '@/lib/http';
import type {
  LineageCountType,
  LineageCounts,
  LineageDatasetUsage,
  LineageGraph,
  LineageImpact,
  LineageOverview,
} from './types';

/** Direction of a graph walk; `both` is what a detail panel wants. */
export type LineageDirection = 'upstream' | 'downstream' | 'both';

export const lineageApi = {
  graph: (node: string, direction: LineageDirection = 'both', depth?: number) => {
    const params = new URLSearchParams({ node, direction });
    if (depth !== undefined) params.set('depth', String(depth));
    return api.get<LineageGraph>(`/api/v1/lineage/graph?${params.toString()}`);
  },

  impact: (node: string) =>
    api.get<LineageImpact>(`/api/v1/lineage/impact?node=${encodeURIComponent(node)}`),

  counts: (type: LineageCountType) => api.get<LineageCounts>(`/api/v1/lineage/counts?type=${type}`),

  overview: () => api.get<LineageOverview>('/api/v1/lineage/overview'),

  datasetUsage: (ulid: string) =>
    api.get<LineageDatasetUsage>(`/api/v1/lineage/datasets/${ulid}/usage`),
};
