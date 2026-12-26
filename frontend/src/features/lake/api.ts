import { api, http } from '@/lib/http';
import type {
  Decision,
  Erasure,
  LakePlan,
  LakeRun,
  LakeState,
  LakeTable,
  Offer,
  Pace,
  Period,
  Trace,
  Wish,
} from './types';

const BASE = '/api/v1/lake';
const run = (table: string, ulid: string) => `${BASE}/tables/${table}/runs/${ulid}`;

export const lakeApi = {
  state: () => api.get<LakeState>(BASE),
  offer: (source: string, table: string) =>
    api.get<Offer>(`${BASE}/datasources/${source}/table?table=${encodeURIComponent(table)}`),
  pace: (source: string) => api.get<Pace>(`${BASE}/datasources/${source}/pace`),
  savePace: (source: string, pace: Pace) =>
    api.put<Pace>(`${BASE}/datasources/${source}/pace`, pace),

  tables: () => api.get<LakeTable[]>(`${BASE}/tables`),
  table: (ulid: string) => api.get<LakeTable>(`${BASE}/tables/${ulid}`),
  create: (wish: Wish & { dataSourceUlid: string; sourceTable: string }) =>
    api.post<LakeTable>(`${BASE}/tables`, wish),
  update: (ulid: string, wish: Wish) => api.put<LakeTable>(`${BASE}/tables/${ulid}`, wish),
  remove: (ulid: string) => api.delete<null>(`${BASE}/tables/${ulid}`),
  settle: (ulid: string, column: string, decision: Decision) =>
    api.post<LakeTable>(`${BASE}/tables/${ulid}/changes`, { column, decision }),

  runs: async (ulid: string, page: number) => {
    const answer = await http<LakeRun[]>(`${BASE}/tables/${ulid}/runs?page=${page}`);
    return { runs: answer.data, total: Number(answer.meta?.total ?? answer.data.length) };
  },
  start: (ulid: string, whole = false, period?: Period) =>
    api.post<LakeTable>(`${BASE}/tables/${ulid}/runs`, period ? { period } : { whole }),
  back: (ulid: string, runUlid: string) => api.post<LakeTable>(`${run(ulid, runUlid)}/back`),
  rowsIn: (ulid: string, period: Period) =>
    api.get<{ rows: number }>(
      `${BASE}/tables/${ulid}/period?${new URLSearchParams({ ...period }).toString()}`,
    ),
  decide: (ulid: string, runUlid: string, what: 'cancel' | 'publish' | 'discard') =>
    api.post<LakeTable>(`${run(ulid, runUlid)}/${what}`),

  plans: () => api.get<LakePlan[]>(`${BASE}/plans`),
  plan: (ulid: string) => api.get<LakePlan>(`${BASE}/plans/${ulid}`),
  decidePlan: (ulid: string, what: 'approve' | 'refuse', seal: string) =>
    api.post<LakePlan>(`${BASE}/plans/${ulid}/${what}`, what === 'approve' ? { seal } : undefined),

  find: (values: string[]) => api.post<Trace>(`${BASE}/people/search`, { values }),
  erasures: () => api.get<Erasure[]>(`${BASE}/erasures`),
  erase: (values: string[], places: { tableUlid: string; column: string }[]) =>
    api.post<Erasure>(`${BASE}/erasures`, { values, places }),
  eraseAgain: (ulid: string) => api.post<Erasure>(`${BASE}/erasures/${ulid}/again`),
};
