/** Each metric of the models on its own: who answers for it, and what it makes sense by. */
import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query';
import type { Verification } from '@/features/governance/types';
import type { FieldType, NamedMetric } from '@/features/datasets/types';
import { exploreApi } from '@/features/explore/api';
import { api, http } from '@/lib/http';
import { questionOf, type View } from './lib/view';

export interface MetricField {
  name: string;
  label: string;
  type: FieldType;
}

export interface Metric {
  dataset: { ulid: string; name: string };
  name: string;
  label: string;
  description: string;
  semanticType?: string;
  library: boolean;
  /** Of the metric, or else of its model. */
  owner: { ulid: string; name: string } | null;
  verification: Verification | null;
  dataSource: { ulid: string; name: string } | null;
  permissions: { canEdit: boolean };
  /** The date to see it along. Null for a model without one. */
  dateField: string | null;
  dimensions: MetricField[];
}

export interface OpenMetric extends Metric {
  /** How it is calculated. */
  metric: NamedMetric;
  fields: MetricField[];
  /** What somebody chose. The rest is what the model has. */
  chosen: { owner: boolean; dateField: boolean; dimensions: boolean };
}

export interface MetricChanges {
  ownerUlid?: string | null;
  dateField?: string | null;
  dimensions?: string[];
  library?: boolean;
}

/** The ulid of the model and the name of the metric. */
export type MetricRef = { dataset: string; name: string };

export const refOf = (metric: Metric): MetricRef => ({
  dataset: metric.dataset.ulid,
  name: metric.name,
});
export const hrefOf = ({ dataset, name }: MetricRef) =>
  `/metrics/${dataset}/${encodeURIComponent(name)}`;

const BASE = '/api/v1/datasets';
const addressOf = ({ dataset, name }: MetricRef) =>
  `${BASE}/${dataset}/metrics/${encodeURIComponent(name)}`;

export const metricKeys = {
  all: ['metrics'] as const,
  one: ({ dataset, name }: MetricRef) => ['metrics', 'one', dataset, name] as const,
};

export function useMetrics(filters: { search?: string; library?: boolean } = {}) {
  const query = new URLSearchParams({
    ...(filters.search ? { search: filters.search } : {}),
    ...(filters.library ? { library: '1' } : {}),
  }).toString();
  return useQuery({
    queryKey: [...metricKeys.all, 'list', query],
    queryFn: async () => {
      const answer = await http<Metric[]>(`${BASE}/metrics${query && `?${query}`}`, {
        method: 'GET',
      });
      return { metrics: answer.data, total: Number(answer.meta?.total ?? answer.data.length) };
    },
    placeholderData: (before) => before,
  });
}

const open = (ref: MetricRef) => ({
  queryKey: metricKeys.one(ref),
  queryFn: () => api.get<OpenMetric>(addressOf(ref)),
});

export const useMetric = (ref: MetricRef) => useQuery(open(ref));
export const useOpenMetrics = (refs: MetricRef[]) => useQueries({ queries: refs.map(open) });

export function useChangeMetric(ref: MetricRef) {
  const queries = useQueryClient();
  return useMutation({
    mutationFn: (
      change:
        { changes: MetricChanges } | { verify: true; note: string | null } | { verify: false },
    ) => {
      if ('changes' in change) return api.patch<OpenMetric>(addressOf(ref), change.changes);
      const badge = `${addressOf(ref)}/verification`;
      return change.verify
        ? api.put<OpenMetric>(badge, { note: change.note })
        : api.delete<OpenMetric>(badge);
    },
    onSuccess: (metric) => {
      queries.setQueryData(metricKeys.one(ref), metric);
      return queries.invalidateQueries({ queryKey: [...metricKeys.all, 'list'] });
    },
  });
}

/** What each metric is in the period, as a chart and as one number. */
export const useMetricValues = (metrics: Metric[], view: View, period: string, today: string) =>
  useQueries({
    queries: metrics.map((metric) => {
      const spec = questionOf(metric, view, period, today);
      return {
        queryKey: [...metricKeys.all, 'values', metric.dataset.ulid, spec],
        queryFn: ({ signal }: { signal: AbortSignal }) =>
          exploreApi.preview(
            { kind: 'model' as const, datasetUlid: metric.dataset.ulid, spec: spec! },
            signal,
          ),
        enabled: spec !== null,
        staleTime: 60_000,
      };
    }),
  });
