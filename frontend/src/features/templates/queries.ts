import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { type CopyOrder, templatesApi } from './api';

export const templateKeys = {
  all: ['templates'] as const,
  list: () => [...templateKeys.all, 'list'] as const,
  detail: (ulid: string) => [...templateKeys.all, 'detail', ulid] as const,
  plan: (ulid: string, orders: CopyOrder[]) => ['template-plan', ulid, orders] as const,
};

export const useTemplates = () =>
  useQuery({ queryKey: templateKeys.list(), queryFn: () => templatesApi.list() });

export const useTemplate = (ulid: string) =>
  useQuery({ queryKey: templateKeys.detail(ulid), queryFn: () => templatesApi.show(ulid) });

/** Makes a template of a dashboard, or an ordinary one again. */
export function useChooseTemplate(ulid: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (template: boolean) => templatesApi.choose(ulid, template),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: templateKeys.all });
      void client.invalidateQueries({ queryKey: ['dashboards'] });
    },
  });
}

export function useMakeCopies(ulid: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ orders, publish }: { orders: CopyOrder[]; publish: boolean }) =>
      templatesApi.apply(ulid, orders, publish),
    // Also after a failure, because some may have been made. They are in every list. The plan is over.
    onSettled: () =>
      client.invalidateQueries({ predicate: ({ queryKey }) => queryKey[0] !== 'template-plan' }),
  });
}
