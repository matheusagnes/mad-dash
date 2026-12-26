/** What a model or a widget was, each time somebody saved it. */
import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { datasetKeys } from '@/features/datasets/queries';
import { widgetKeys } from '@/features/widgets/queries';
import { api, http } from '@/lib/http';

export type HistoryOf = 'datasets' | 'widgets';

export interface VersionChange {
  section: string;
  added?: string[];
  removed?: string[];
  changed?: string[];
}

export interface ContentVersion {
  version: number;
  name: string;
  description: string | null;
  changes: VersionChange[];
  restoredFrom: number | null;
  createdBy: { ulid: string; name: string } | null;
  createdAt: string | null;
  current: boolean;
}

const PER_PAGE = 25;
const keysOf = { datasets: datasetKeys, widgets: widgetKeys };

/** With a name, only the versions that changed the metric, field or segment that has it. */
export function useVersions(of: HistoryOf, ulid: string, name: string) {
  return useInfiniteQuery({
    queryKey: ['history', of, ulid, name],
    initialPageParam: 1,
    queryFn: ({ pageParam }) =>
      http<ContentVersion[]>(
        `/api/v1/${of}/${ulid}/versions?${new URLSearchParams({
          page: String(pageParam),
          perPage: String(PER_PAGE),
          ...(name ? { name } : {}),
        })}`,
      ),
    getNextPageParam: (last, pages) =>
      pages.length * PER_PAGE < Number(last.meta?.total ?? 0) ? pages.length + 1 : undefined,
  });
}

export function useRestoreVersion(of: HistoryOf, ulid: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ version, ...body }: { version: number; name?: string; anyway?: boolean }) =>
      api.post<ContentVersion>(`/api/v1/${of}/${ulid}/versions/${version}/restore`, body),
    onSuccess: () => {
      // The editor starts again from what is stored now.
      client.removeQueries({ queryKey: keysOf[of].detail(ulid) });
      void client.invalidateQueries({ queryKey: ['history', of, ulid] });
      void client.invalidateQueries({ queryKey: keysOf[of].all });
    },
  });
}
