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

const closedKey = (widget: string) => ['closed-reports', widget] as const;

export function useClosedReports(widget: string) {
  return useQuery({ queryKey: closedKey(widget), queryFn: () => exportsApi.closed(widget) });
}

/** The file leaves the ones of the person for the ones of the widget. */
export function useCloseExport(widget: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ ulid, name }: { ulid: string; name: string }) => exportsApi.close(ulid, name),
    onSuccess: () =>
      Promise.all([
        client.invalidateQueries({ queryKey: exportsKey }),
        client.invalidateQueries({ queryKey: closedKey(widget) }),
      ]),
  });
}

export function useDeleteClosedReport(widget: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => exportsApi.deleteClosed(widget, ulid),
    onSettled: () => client.invalidateQueries({ queryKey: closedKey(widget) }),
  });
}
