import { api, getBlob } from '@/lib/http';

export interface SolutionInfo {
  key: string;
  name: string;
  sources: { key: string; name: string; engine: string }[];
  counts: { models: number; widgets: number; dashboards: number };
}
export interface SolutionPlan {
  key: string;
  name: string;
  canApply: boolean;
  reviewToken: string;
  entries: {
    kind: 'maps' | 'models' | 'widgets' | 'dashboards';
    key: string;
    name: string;
    status: 'created' | 'updated' | 'unchanged' | 'conflict' | 'unmanaged';
    reason: string | null;
    errorCode: string | null;
    changes: string[];
  }[];
}
export interface SolutionResult extends SolutionPlan {
  applied: boolean;
  dashboards: { ulid: string; name: string }[];
}

export function solutionUpload(file: File, mapping = {}, installationKey = '', reviewToken = '') {
  const body = new FormData();
  body.set('file', file);
  body.set('mapping', JSON.stringify(mapping));
  body.set('installationKey', installationKey);
  if (reviewToken) body.set('reviewToken', reviewToken);
  return body;
}

const root = '/api/v1/solution-packages';
export const solutionsApi = {
  export: (dashboard: string) =>
    getBlob(`${root}/export?dashboard=${encodeURIComponent(dashboard)}`),
  inspect: (file: File) => api.post<SolutionInfo>(`${root}/inspect`, solutionUpload(file)),
  plan: (body: FormData) => api.post<SolutionPlan>(`${root}/plan`, body),
  apply: (body: FormData) => api.post<SolutionResult>(`${root}/apply`, body),
};
