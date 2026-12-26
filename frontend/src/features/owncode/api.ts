import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/http';

const BASE = '/api/v1/organizations/current/own-code';

export interface OwnCodeState {
  enabled: boolean;
  allowed: boolean;
  /** Who let it run, and when. */
  by?: string;
  at?: string;
}

const keys = {
  all: ['own-code'] as const,
  setting: ['own-code', 'setting'] as const,
  code: (html: string) => ['own-code', 'code', html] as const,
};

export const useOwnCodeSetting = () =>
  useQuery({ queryKey: keys.setting, queryFn: () => api.get<{ enabled: boolean }>(BASE) });

export function useUpdateOwnCodeSetting() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (enabled: boolean) => api.put<{ enabled: boolean }>(BASE, { enabled }),
    onSuccess: async (saved) => {
      client.setQueryData(keys.setting, saved);
      // What each page has of code changes too.
      await client.invalidateQueries();
    },
  });
}

/** Whether a code already runs, and who let it. */
export const useOwnCode = (html: string | undefined) =>
  useQuery({
    queryKey: keys.code(html ?? ''),
    queryFn: () => api.post<OwnCodeState>(`${BASE}/asked`, { html }),
    enabled: Boolean(html?.trim()),
    staleTime: 60_000,
  });

export function useAllowOwnCode() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (html: string) => api.post<OwnCodeState>(`${BASE}/allowed`, { html }),
    onSuccess: async (state, html) => {
      client.setQueryData(keys.code(html), state);
      await client.invalidateQueries({ queryKey: ['widgets'] });
    },
  });
}
