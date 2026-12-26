// Upload mutation + the cache fallout it causes.
//
// A successful upload changes TWO things the datasources feature caches: the
// connection list (the "Uploads" source may have just been created) and that
// source's schema (a table appeared, or was replaced with a different shape).
// Both are invalidated rather than seeded — the response describes the table,
// not the introspected schema, so only the server can produce the new answer.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { datasourceKeys } from '@/features/datasources/queries';
import { uploadsApi } from './api';
import type { CsvUploadPayload, CsvUploadResult } from './types';

export function useUploadCsv() {
  const queryClient = useQueryClient();

  return useMutation<CsvUploadResult, unknown, CsvUploadPayload>({
    mutationFn: (payload) => uploadsApi.csv(payload),
    onSuccess: (result) => {
      void queryClient.invalidateQueries({ queryKey: ['upload-history'] });
      void queryClient.invalidateQueries({ queryKey: ['sent-tables'] });
      void queryClient.invalidateQueries({ queryKey: datasourceKeys.list() });
      void queryClient.invalidateQueries({ queryKey: ['browse'] });
      void queryClient.invalidateQueries({ queryKey: ['onboarding'] });
      void queryClient.invalidateQueries({
        queryKey: datasourceKeys.schema(result.dataSource.ulid),
      });
    },
  });
}

export function useSentTables() {
  return useQuery({ queryKey: ['sent-tables'], queryFn: () => uploadsApi.tables() });
}

export function useRemoveTable() {
  const queryClient = useQueryClient();
  return useMutation<null, unknown, string>({
    mutationFn: (table) => uploadsApi.remove(table),
    // Also when it fails: somebody else may have deleted it.
    onSettled: () =>
      Promise.all(
        [['sent-tables'], ['upload-history'], ['browse'], datasourceKeys.all].map((queryKey) =>
          queryClient.invalidateQueries({ queryKey }),
        ),
      ),
  });
}
