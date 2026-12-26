import { api, http } from '@/lib/http';
import type { SqlRunResult } from '@/features/widgets/types';
import type { Flow } from './flow/flow';
import type {
  BlockCounts,
  Inspection,
  Limits,
  Python,
  Schedule,
  ScheduleWish,
  Transform,
  TransformPlan,
  TransformRun,
  Trial,
  Version,
  Wish,
} from './types';

const BASE = '/api/v1/transforms';
const PLANS = '/api/v1/transform-plans';
const TIMES = '/api/v1/transform-schedules';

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
  start: (ulid: string, how: { whole?: boolean; anyway?: boolean }) =>
    api.post<Transform>(`${BASE}/${ulid}/runs`, how),
  cancel: (ulid: string, run: string) => api.post<Transform>(`${BASE}/${ulid}/runs/${run}/cancel`),
  inspect: (ulid: string) => api.get<Inspection>(`${BASE}/${ulid}/inspection`),
  versions: async (ulid: string, page: number) => {
    const answer = await http<Version[]>(`${BASE}/${ulid}/versions?page=${page}`);
    return { versions: answer.data, total: Number(answer.meta?.total ?? answer.data.length) };
  },
  restore: (ulid: string, version: number) =>
    api.post<Transform>(`${BASE}/${ulid}/versions/${version}/restore`),
  open: (ulid: string, open: boolean) => api.put<Transform>(`${BASE}/${ulid}/opening`, { open }),
  flow: (sql: string) => api.post<Flow>(`${BASE}/flow`, { sql }),
  flowSql: (flow: Flow) => api.post<{ sql: string; loose: string[] }>(`${BASE}/flow/sql`, { flow }),
  flowPreview: (dataSourceUlid: string, flow: Flow, block: string) =>
    api.post<SqlRunResult>(`${BASE}/flow/preview`, { dataSourceUlid, flow, block }),
  flowCounts: (dataSourceUlid: string, flow: Flow, block: string) =>
    api.post<BlockCounts>(`${BASE}/flow/counts`, { dataSourceUlid, flow, block }),
  plans: () => api.get<TransformPlan[]>(PLANS),
  plan: (ulid: string) => api.get<TransformPlan>(`${PLANS}/${ulid}`),
  decidePlan: (ulid: string, what: 'approve' | 'refuse', seal: string) =>
    api.post<TransformPlan>(`${PLANS}/${ulid}/${what}`, { seal }),
  convert: (wish: { datasetUlid: string; name: string; label: string }) =>
    api.post<Transform>(`${BASE}/from-model`, wish),
  readInModel: (ulid: string) => api.post<Transform>(`${BASE}/${ulid}/model`),
};

export const schedulesApi = {
  list: () => api.get<Schedule[]>(TIMES),
  create: (wish: ScheduleWish) => api.post<Schedule>(TIMES, wish),
  update: (ulid: string, wish: ScheduleWish) => api.put<Schedule>(`${TIMES}/${ulid}`, wish),
  remove: (ulid: string) => api.delete<null>(`${TIMES}/${ulid}`),
  start: (ulid: string) => api.post<Schedule>(`${TIMES}/${ulid}/runs`),
};
