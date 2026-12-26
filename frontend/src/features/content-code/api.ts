import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, getBlob } from '@/lib/http';
import { downloadBlob } from '@/lib/download';

export type PlanStatus = 'created' | 'updated' | 'unchanged' | 'removed' | 'unmanaged' | 'conflict';

export interface PlanNotice {
  code: string;
  message: string;
  details?: { reason?: string; field?: string; value?: string; file?: string } | null;
}

export interface PlanEntry {
  kind: string;
  key: string;
  name: string;
  status: PlanStatus;
  file?: string;
  /** The parts that change, and never what they say. */
  changes: string[] | null;
  error?: PlanNotice;
}

export interface ContentPlan {
  entries: PlanEntry[];
  warnings: PlanNotice[] | null;
  counts: Record<PlanStatus, number>;
  canApply: boolean;
  published: number;
  /** Another one when the files or what they would change are not the same. */
  review: string;
  /** Of the repository, when the files came from it. */
  commit?: string;
}

export interface Repository {
  url: string;
  branch: string;
  folder: string;
  username: string;
  hasToken: boolean;
  appliedCommit: string | null;
  appliedAt: string | null;
}

export interface RepositoryPayload {
  url: string;
  branch: string;
  folder: string;
  username: string;
  /** Without it, the one that is kept stays. */
  token?: string;
}

export interface Choices {
  prune: boolean;
  publish: boolean;
}

const path = '/api/v1/content-code';
const repositoryKey = ['content-code', 'repository'] as const;

export function useDownloadContent() {
  return useMutation({
    mutationFn: async (slug: string) =>
      downloadBlob(await getBlob(`${path}/archive`), `mad-dash-${slug}.zip`),
  });
}

/** Where the files come from: a .zip of the person, or the repository. */
export type Origin = File | 'repository';

function form(file: File, fields: Record<string, string | boolean>): FormData {
  const data = new FormData();
  data.append('file', file);
  for (const [name, value] of Object.entries(fields)) {
    data.append(name, typeof value === 'boolean' ? (value ? '1' : '0') : value);
  }
  return data;
}

export function usePlanContent() {
  return useMutation({
    mutationFn: ({ origin, prune }: { origin: Origin; prune: boolean }) =>
      origin === 'repository'
        ? api.post<ContentPlan>(`${path}/repository/plan`, { prune })
        : api.post<ContentPlan>(`${path}/plan`, form(origin, { prune })),
  });
}

/** Applies what was reviewed, or nothing: the server compares both. */
export function useApplyContent() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ origin, plan, ...choices }: { origin: Origin; plan: ContentPlan } & Choices) =>
      origin === 'repository'
        ? api.post<ContentPlan>(`${path}/repository/import`, {
            ...choices,
            review: plan.review,
            commit: plan.commit,
          })
        : api.post<ContentPlan>(
            `${path}/import`,
            form(origin, { ...choices, review: plan.review }),
          ),
    // It may have changed anything.
    onSuccess: () => client.invalidateQueries(),
  });
}

export function useRepository() {
  return useQuery({
    queryKey: repositoryKey,
    queryFn: () => api.get<Repository | null>(`${path}/repository`),
  });
}

export function useSaveRepository() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (payload: RepositoryPayload) => api.put<Repository>(`${path}/repository`, payload),
    gcTime: 0,
    onSuccess: (saved) => client.setQueryData(repositoryKey, saved),
  });
}

export function useForgetRepository() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => api.delete<null>(`${path}/repository`),
    onSuccess: () => client.setQueryData(repositoryKey, null),
  });
}

export function useProposeContent() {
  return useMutation({
    mutationFn: (message: string) =>
      api.post<{ branch: string; commit: string; files: number }>(`${path}/repository/propose`, {
        message,
      }),
  });
}
