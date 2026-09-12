/**
 * Dataset materialization — contract + data layer, kept in one module so the
 * feature is a single self-contained addition to the models screen.
 *
 * Mirrors App\Services\Materialization\DatasetMaterialization:
 *
 *   GET  /datasets/{ulid}/materialization
 *   PUT  /datasets/{ulid}/materialization   {mode, schedule?}
 *   POST /datasets/{ulid}/materialize
 *
 * `fresh` is computed SERVER-SIDE. Staleness is a server policy
 * (`MD_MATERIALIZE_MAX_AGE_S`) and it decides whether queries route to the
 * stored table at all — a client that guessed at it would eventually disagree
 * with the router about where the numbers on screen came from.
 */
import { api } from '@/lib/http';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

export const MATERIALIZATION_MODES = ['off', 'table'] as const;
export type MaterializationMode = (typeof MATERIALIZATION_MODES)[number];

export const MATERIALIZATION_SCHEDULE_KINDS = ['daily', 'weekly', 'monthly'] as const;
export type MaterializationScheduleKind = (typeof MATERIALIZATION_SCHEDULE_KINDS)[number];

export type MaterializationStatus = 'idle' | 'ok' | 'error';

export interface MaterializationSchedule {
  kind: MaterializationScheduleKind;
  hour: number;
  weekday: number | null;
  monthday: number | null;
  timezone: string;
}

export interface MaterializationState {
  detailsRestricted?: boolean;
  mode: MaterializationMode;
  schedule: MaterializationSchedule | null;
  lastRunAt: string | null;
  lastRowCount: number | null;
  status: MaterializationStatus;
  error: string | null;
  /** Young enough to actually be queried — see the module docblock. */
  fresh: boolean;
  /** Staleness limit in seconds; 0 means the schedule alone governs it. */
  maxAgeS: number;
}

export interface MaterializationPayload {
  mode: MaterializationMode;
  schedule?: MaterializationSchedule | null;
}

const BASE = '/api/v1/datasets';

export const materializationApi = {
  show: (ulid: string) => api.get<MaterializationState>(`${BASE}/${ulid}/materialization`),
  update: (ulid: string, payload: MaterializationPayload) =>
    api.put<MaterializationState>(`${BASE}/${ulid}/materialization`, payload),
  /** Runs the refresh inline and answers with the new state. */
  refresh: (ulid: string) => api.post<MaterializationState>(`${BASE}/${ulid}/materialize`),
};

export const materializationKeys = {
  all: ['materialization'] as const,
  detail: (ulid: string) => [...materializationKeys.all, ulid] as const,
};

export function useMaterialization(ulid: string, enabled = true) {
  return useQuery({
    queryKey: materializationKeys.detail(ulid),
    queryFn: () => materializationApi.show(ulid),
    // Freshness is the whole point of the badge: a minute of staleness on the
    // STATE would show a "Dados de 14:03" that is two refreshes old.
    staleTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    enabled: enabled && ulid !== '',
  });
}

export function useUpdateMaterialization(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: MaterializationPayload) => materializationApi.update(ulid, payload),
    onSuccess: (state) => queryClient.setQueryData(materializationKeys.detail(ulid), state),
  });
}

export function useRefreshMaterialization(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => materializationApi.refresh(ulid),
    onSuccess: (state) => queryClient.setQueryData(materializationKeys.detail(ulid), state),
  });
}
