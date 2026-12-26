import { api, http } from '@/lib/http';
import type { Limits, Python, Transform, TransformRun, Trial, Wish } from './types';

const BASE = '/api/v1/transforms';

const PYTHON = '/api/v1/organizations/current/python';

export const transformsApi = {
  python: () => api.get<Python>(PYTHON),
  turnPython: (enabled: boolean) => api.put<Python>(PYTHON, { enabled }),
  try: (body: { dataSourceUlid: string; code: string; reads: string[] }) =>
    api.post<Trial>(`${BASE}/try`, body),
  limits: () => api.get<Limits>(`${BASE}/limits`),
  list: () => api.get<Transform[]>(BASE),
  get: (ulid: string) => api.get<Transform>(`${BASE}/${ulid}`),
  create: (wish: Wish & { dataSourceUlid: string; name: string }) =>
    api.post<Transform>(BASE, wish),
  update: (ulid: string, wish: Wish) => api.put<Transform>(`${BASE}/${ulid}`, wish),
  remove: (ulid: string) => api.delete<null>(`${BASE}/${ulid}`),
  runs: async (ulid: string, page: number) => {
    const answer = await http<TransformRun[]>(`${BASE}/${ulid}/runs?page=${page}`);
    return { runs: answer.data, total: Number(answer.meta?.total ?? answer.data.length) };
  },
  start: (ulid: string, whole: boolean) => api.post<Transform>(`${BASE}/${ulid}/runs`, { whole }),
  cancel: (ulid: string, run: string) => api.post<Transform>(`${BASE}/${ulid}/runs/${run}/cancel`),
};
