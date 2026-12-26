import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { dashboardsApi } from '@/features/dashboards/api';
import { datasetsApi } from '@/features/datasets/api';
import { alertsApi, subscriptionsApi } from '@/features/notifications/api';
import { outletsApi } from '@/features/notifications/outlets';
import { widgetsApi } from '@/features/widgets/api';
import { http } from '@/lib/http';
import { operationKeys } from '../api';

export interface Subject {
  kind: string;
  ulid: string;
  name: string;
  deleted: boolean;
}

export const PROBLEMS = ['failing', 'broken', 'duplicated'] as const;
export type Problem = (typeof PROBLEMS)[number];

export interface Finding extends Subject {
  reason?: string;
  missing?: string[];
  hint?: string;
  failures?: number;
  people?: number;
  at: string | null;
  group?: string;
  createdAt: string | null;
}

export interface FindingsMeta {
  total: number;
  days: number;
}

export interface Delivery {
  kind: 'alert' | 'outlet' | 'report';
  ulid: string;
  resource: Subject;
  enabled: boolean;
  owner: { ulid: string; name: string } | null;
  recipients: number;
  lastSentAt: string | null;
  signal: { state: string; code: string; checkedAt: string | null };
}

export const TASKS = [
  'alerts',
  'reports',
  'outlets',
  'files',
  'copies',
  'rollups',
  'warming',
  'tables',
  'goals',
] as const;
export const RUN_STATUSES = ['done', 'quiet', 'failed'] as const;

export interface BackgroundRun {
  id: number;
  task: (typeof TASKS)[number];
  subject: Subject | null;
  status: (typeof RUN_STATUSES)[number];
  reason: string | null;
  tookMs: number;
  endedAt: string;
}

export interface Planned {
  task: (typeof TASKS)[number];
  ulid: string;
  subject: Subject;
  detail: string | null;
  lastAt: string | null;
  nextAt: string;
}

export interface SecurityCheck {
  code: string;
  risk: 'open' | 'off' | 'guarded';
  count: number;
  subjects: Subject[];
}

export const PAGE_SIZE = 25;
const BASE = '/api/v1/operations';
const keys = [...operationKeys, 'center'] as const;

/** Where a person mends it, or null when it has no page. */
export function hrefOf(subject: Subject): string | null {
  if (subject.deleted) return null;
  switch (subject.kind) {
    case 'dashboard':
      return `/dashboards/${subject.ulid}`;
    case 'widget':
      return `/widgets/${subject.ulid}`;
    case 'dataset':
      return `/models/${subject.ulid}`;
    case 'datasource':
      return `/connections/${subject.ulid}`;
    case 'timeline':
      return '/timelines';
    case 'member':
      return '/settings/team';
    case 'key':
      return '/settings/api-keys';
    default:
      return null;
  }
}

export function useFindings(problem: Problem, enabled: boolean) {
  return useQuery({
    queryKey: [...keys, 'content', problem],
    queryFn: async () => {
      const answer = await http<Finding[]>(`${BASE}/content?problem=${problem}`);
      return { items: answer.data, meta: answer.meta as unknown as FindingsMeta };
    },
    enabled,
  });
}

export interface DeliveryFilters {
  kind: string;
  show: string;
  search: string;
  page: number;
}

const asked = (filters: object) =>
  new URLSearchParams(
    Object.entries(filters).flatMap(([name, value]) =>
      value === '' ? [] : [[name, String(value)]],
    ),
  ).toString();

export function useDeliveries(filters: DeliveryFilters, enabled: boolean) {
  return useQuery({
    queryKey: [...keys, 'deliveries', filters],
    queryFn: async () => {
      const answer = await http<Delivery[]>(`${BASE}/deliveries?${asked(filters)}`);
      return { items: answer.data, total: Number(answer.meta?.total ?? 0) };
    },
    placeholderData: keepPreviousData,
    enabled,
  });
}

export interface RunFilters {
  task: string;
  status: string;
  page: number;
}

export function useRuns(filters: RunFilters, enabled: boolean) {
  return useQuery({
    queryKey: [...keys, 'runs', filters],
    queryFn: async () => {
      const answer = await http<BackgroundRun[]>(`${BASE}/runs?${asked(filters)}`);
      return { items: answer.data, total: Number(answer.meta?.total ?? 0) };
    },
    placeholderData: keepPreviousData,
    refetchInterval: 30_000,
    enabled,
  });
}

export function useScheduled(enabled: boolean) {
  return useQuery({
    queryKey: [...keys, 'scheduled'],
    queryFn: async () => (await http<Planned[]>(`${BASE}/scheduled`)).data,
    enabled,
  });
}

export function useSecurityChecks(enabled: boolean) {
  return useQuery({
    queryKey: [...keys, 'security'],
    queryFn: async () => (await http<SecurityCheck[]>(`${BASE}/security`)).data,
    enabled,
  });
}

/** One at a time: each one may be refused, and the ones before it stay in the trash. */
export function useTrashFindings() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (found: Finding[]) => {
      for (const one of found) {
        if (one.kind === 'dashboard') await dashboardsApi.remove(one.ulid);
        else if (one.kind === 'widget') await widgetsApi.remove(one.ulid);
        else await datasetsApi.remove(one.ulid);
      }
    },
    onSettled: () => client.invalidateQueries({ queryKey: keys }),
  });
}

export type DeliveryChange = 'pause' | 'resume' | 'own' | 'delete';

/** Whoever saves an alert or a report becomes its owner, and it is sent with their access. */
export function useChangeDelivery() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({ of, change }: { of: Delivery; change: DeliveryChange }) => {
      const calls = { alert: alertsApi, outlet: outletsApi, report: subscriptionsApi }[of.kind];
      if (change === 'delete') await calls.remove(of.resource.ulid, of.ulid);
      else
        await calls.update(
          of.resource.ulid,
          of.ulid,
          change === 'own' ? {} : { enabled: change === 'resume' },
        );
    },
    onSettled: () => client.invalidateQueries({ queryKey: keys }),
  });
}
