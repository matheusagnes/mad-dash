import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { isWorking, studiesApi, type NewStudy, type Study } from './api';

const key = ['studies'] as const;
const keyOf = (ulid: string) => [...key, ulid] as const;

/** How often to look at one that is being made. */
const EVERY = 2_000;

export function useStudies() {
  return useQuery({
    queryKey: key,
    queryFn: studiesApi.list,
    refetchInterval: (query) => (query.state.data?.some(isWorking) ? EVERY * 2 : false),
  });
}

export function useStudy(ulid: string) {
  return useQuery({
    queryKey: keyOf(ulid),
    queryFn: () => studiesApi.find(ulid),
    refetchInterval: (query) => (query.state.data && isWorking(query.state.data) ? EVERY : false),
    retry: (count, error) => !(error instanceof ApiError && error.status < 500) && count < 2,
  });
}

function useChange<T>(change: (sent: T) => Promise<Study>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSuccess: (study) => {
      client.setQueryData(keyOf(study.ulid), study);
      void client.invalidateQueries({ queryKey: key, exact: true });
    },
  });
}

export const useCreateStudy = () => useChange((study: NewStudy) => studiesApi.create(study));
export const useStartStudy = (ulid: string) =>
  useChange((plan: string[]) => studiesApi.start(ulid, plan));
export const useStopStudy = (ulid: string) => useChange<void>(() => studiesApi.stop(ulid));

export function useDeleteStudy() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: studiesApi.delete,
    onSuccess: (_, ulid) => {
      client.removeQueries({ queryKey: keyOf(ulid) });
      return client.invalidateQueries({ queryKey: key, exact: true });
    },
  });
}

/** An error in the words of whoever reads it. */
export function useFailure() {
  const { t } = useTranslation('studies');
  return (error: unknown) => {
    const code = error instanceof ApiError ? error.code : String(error);
    return t([`problem.${code}`, `errors:${code}`], { defaultValue: t('problem.other') });
  };
}
