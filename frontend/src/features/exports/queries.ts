import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { AskedWidget } from '@/features/dashboards/api';
import { exportsApi, isUnfinished, type NewExport, type NewTemplate } from './api';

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

const templatesKey = (widget: string) => ['document-templates', widget] as const;

export function useTemplates(widget: string) {
  return useQuery({ queryKey: templatesKey(widget), queryFn: () => exportsApi.templates(widget) });
}

/** The names that a template may use. It reads the table, so it waits until somebody writes one. */
export function useTemplateFields(widget: string) {
  return useQuery({
    queryKey: [...templatesKey(widget), 'fields'],
    queryFn: () => exportsApi.templateFields(widget),
    staleTime: 60_000,
  });
}

export function useSaveTemplate(widget: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (template: NewTemplate) => exportsApi.saveTemplate(widget, template),
    onSuccess: () => client.invalidateQueries({ queryKey: templatesKey(widget) }),
  });
}

export function useDeleteTemplate(widget: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => exportsApi.deleteTemplate(widget, ulid),
    onSettled: () => client.invalidateQueries({ queryKey: templatesKey(widget) }),
  });
}
