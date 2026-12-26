import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { AskedWidget } from '@/features/dashboards/api';
import { exportsApi, isUnfinished, type NewExport } from './api';

export const exportsKey = ['exports'] as const;

/** The files of this person. While one is being made, how far it is. */
export function useExports() {
  return useQuery({
    queryKey: exportsKey,
    queryFn: exportsApi.list,
    refetchInterval: ({ state }) => (state.data?.some(isUnfinished) ? 1_500 : false),
  });
}

export function useCreateExport(asked: AskedWidget) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (chosen: NewExport) => exportsApi.create(asked, chosen),
    onSuccess: () => client.invalidateQueries({ queryKey: exportsKey }),
  });
}

export function useDeleteExport() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: exportsApi.delete,
    onSettled: () => client.invalidateQueries({ queryKey: exportsKey }),
  });
}
