import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { type TargetPayload, writesApi } from './api';

const keys = {
  list: ['writes'] as const,
  login: (source: string) => ['writes', 'login', source] as const,
};

export const useWriteTargets = (enabled = true) =>
  useQuery({ queryKey: keys.list, queryFn: writesApi.list, enabled });

export const useWriterLogin = (source: string) =>
  useQuery({ queryKey: keys.login(source), queryFn: () => writesApi.login(source) });

export function useSaveWriterLogin(source: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (payload: { username: string | null; password?: string | null }) =>
      writesApi.saveLogin(source, payload),
    onSuccess: (saved) => client.setQueryData(keys.login(source), saved),
  });
}

export const useTestWriterLogin = (source: string) =>
  useMutation({ mutationFn: () => writesApi.testLogin(source) });

export function useSaveWriteTarget(ulid?: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (payload: TargetPayload) =>
      ulid ? writesApi.update(ulid, payload) : writesApi.create(payload),
    onSuccess: () => client.invalidateQueries({ queryKey: keys.list, exact: true }),
  });
}

export function useRemoveWriteTarget() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: writesApi.remove,
    onSuccess: () => client.invalidateQueries({ queryKey: keys.list, exact: true }),
  });
}
