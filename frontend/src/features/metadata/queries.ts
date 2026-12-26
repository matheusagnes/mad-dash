/**
 * TanStack Query layer for table metadata.
 *
 * Two audiences, two shapes:
 *
 *  - the MAP (`useMetadataMap`) is what ordinary screens read to render names.
 *    It is one request per connection, cached long (metadata changes when an
 *    admin decides it does, not on its own), and it degrades to an EMPTY map on
 *    error — a browse page must never fail because a label could not be
 *    fetched.
 *  - the editor queries are admin-only and always invalidate the map after a
 *    write, because the rename an admin just made has to show up in the browser
 *    and the model builder immediately.
 */
import { useMutation, useQuery, useQueryClient, keepPreviousData } from '@tanstack/react-query';
import { datasourceKeys } from '@/features/datasources/queries';
import { metadataApi } from './api';
import type { HiddenFilter, MetadataUpdate } from './types';

export const metadataKeys = {
  all: ['metadata'] as const,
  map: (ulid: string) => [...metadataKeys.all, 'map', ulid] as const,
  tables: (ulid: string, filters: { q?: string; hidden?: HiddenFilter; page?: number }) =>
    [
      ...metadataKeys.all,
      'tables',
      ulid,
      filters.q ?? '',
      filters.hidden ?? 'all',
      filters.page ?? 1,
    ] as const,
  columns: (ulid: string, table: string) => [...metadataKeys.all, 'columns', ulid, table] as const,
  orphans: (ulid: string) => [...metadataKeys.all, 'orphans', ulid] as const,
};

/**
 * The whole connection's metadata. `enabled` is how a screen with no
 * connection selected yet avoids a pointless request.
 */
export function useMetadataMap(ulid: string | undefined, enabled = true) {
  return useQuery({
    queryKey: metadataKeys.map(ulid ?? ''),
    queryFn: () => metadataApi.map(ulid as string),
    enabled: Boolean(ulid) && enabled,
    // Labels change when an admin changes them; a write invalidates this key
    // explicitly, so polling for it would be pure waste.
    staleTime: 5 * 60_000,
    // Presentation: a screen renders physical names rather than an error.
    retry: false,
  });
}

export function useMetadataTables(
  ulid: string | undefined,
  filters: { q?: string; hidden?: HiddenFilter; page?: number },
  enabled = true,
) {
  return useQuery({
    queryKey: metadataKeys.tables(ulid ?? '', filters),
    queryFn: () => metadataApi.tables(ulid as string, filters),
    enabled: Boolean(ulid) && enabled,
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  });
}

export function useMetadataColumns(ulid: string | undefined, table: string | null, enabled = true) {
  return useQuery({
    queryKey: metadataKeys.columns(ulid ?? '', table ?? ''),
    queryFn: () => metadataApi.columns(ulid as string, table as string),
    enabled: Boolean(ulid) && Boolean(table) && enabled,
    staleTime: 30_000,
  });
}

export function useMetadataOrphans(ulid: string | undefined, enabled = true) {
  return useQuery({
    queryKey: metadataKeys.orphans(ulid ?? ''),
    queryFn: () => metadataApi.orphans(ulid as string),
    enabled: Boolean(ulid) && enabled,
    staleTime: 60_000,
  });
}

/**
 * Every write invalidates the WHOLE metadata namespace plus the browse one:
 * a rename or a hide changes the map, the editor lists, the browse table list
 * and the preview at once, and all of them are cheap enough to refetch that a
 * surgical invalidation would only be a source of stale labels. The schema
 * tree needs nothing extra — it renders names FROM the map.
 */
function useMetadataInvalidation() {
  const queryClient = useQueryClient();

  return () => {
    void queryClient.invalidateQueries({ queryKey: metadataKeys.all });
    void queryClient.invalidateQueries({ queryKey: ['browse'] });
    // How a column is read is there too.
    void queryClient.invalidateQueries({ queryKey: datasourceKeys.all });
  };
}

export function useUpdateMetadata(ulid: string | undefined) {
  const invalidate = useMetadataInvalidation();

  return useMutation({
    mutationFn: (payload: MetadataUpdate) => metadataApi.update(ulid as string, payload),
    onSuccess: invalidate,
  });
}

export function useResetMetadata(ulid: string | undefined) {
  const invalidate = useMetadataInvalidation();

  return useMutation({
    mutationFn: (payload: { table: string; column?: string }) =>
      metadataApi.reset(ulid as string, payload.table, payload.column),
    onSuccess: invalidate,
  });
}

export function usePruneOrphans(ulid: string | undefined) {
  const invalidate = useMetadataInvalidation();

  return useMutation({
    mutationFn: () => metadataApi.pruneOrphans(ulid as string),
    onSuccess: invalidate,
  });
}
