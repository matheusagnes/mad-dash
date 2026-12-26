import type { QueryClient } from '@tanstack/react-query';
import { api, http } from '@/lib/http';
import {
  askedOf,
  type RecordsPage,
  type WriteField,
  type Writer,
  type WriteRecord,
  type WriteTarget,
  type Written,
} from '@/shared/writes/types';

const BASE = '/api/v1/writes';

interface Named {
  ulid: string;
  name: string;
}

export interface WriteSettings {
  subject: string;
  fields: WriteField[];
  canCreate: boolean;
  canUpdate: boolean;
  canDelete: boolean;
  /** The token of an embed may open it to people without an account. */
  embeds: boolean;
  mostRows: number;
  users: Named[];
  groups: Named[];
}

export interface ListedTarget {
  ulid: string;
  kind: 'table' | 'procedure';
  name: string;
  description: string | null;
  dataSource: Named;
  /** Only administrators get it. */
  settings?: WriteSettings;
}

export interface TargetPayload {
  dataSourceUlid?: string;
  kind?: 'table' | 'procedure';
  subject?: string;
  name: string;
  description: string | null;
  canCreate: boolean;
  canUpdate: boolean;
  canDelete: boolean;
  embeds: boolean;
  mostRows: number;
  fields: Partial<WriteField>[];
  userIds: string[];
  groupIds: string[];
}

/** The login that writes in a connection. */
export interface WriterLogin {
  username: string | null;
  hasPassword: boolean;
  unwritable?: 'engine' | 'login';
  customers?: { customer: Named; dataSource: Named; unwritable?: 'engine' | 'login' }[];
}

const login = (source: string) => `/api/v1/datasources/${source}/writing`;

export const writesApi = {
  list: () => api.get<ListedTarget[]>(BASE),
  create: (payload: TargetPayload) => api.post<ListedTarget>(BASE, payload),
  update: (ulid: string, payload: TargetPayload) =>
    api.put<ListedTarget>(`${BASE}/${ulid}`, payload),
  remove: (ulid: string) => api.delete<null>(`${BASE}/${ulid}`),
  login: (source: string) => api.get<WriterLogin>(login(source)),
  saveLogin: (source: string, payload: { username: string | null; password?: string | null }) =>
    api.put<WriterLogin>(login(source), payload),
  testLogin: (source: string) => api.post<{ ok: boolean }>(`${login(source)}/test`),
};

/** Writes as the person who is signed in. Dashboard says whose database it is, in a template. */
export function studioWriter(client: QueryClient, dashboard?: string): Writer {
  const at = (ulid: string, rest = '', more = '') => {
    const query = [dashboard ? `dashboard=${dashboard}` : '', more].filter(Boolean).join('&');
    return `${BASE}/${ulid}${rest}${query ? `?${query}` : ''}`;
  };
  return {
    target: (ulid) => api.get<WriteTarget>(at(ulid)),
    records: async (ulid, asked) => {
      const { data, meta } = await http<WriteRecord[]>(at(ulid, '/records', askedOf(asked)), {
        method: 'GET',
      });
      return { rows: data, ...(meta as unknown as Omit<RecordsPage, 'rows'>) };
    },
    change: (ulid, request, changes) =>
      api.post<Written>(at(ulid, '/changes'), { request, changes }),
    call: (ulid, request, values) => api.post<Written>(at(ulid, '/calls'), { request, values }),
    past: (ulid) => api.get<Written[]>(at(ulid, '/changes')),
    undo: (ulid, change) => api.post<Written>(at(ulid, `/changes/${change}/undo`)),
    wrote: () =>
      void client.invalidateQueries({
        predicate: ({ queryKey }) => queryKey[0] === 'widgets' && queryKey[2] === 'render',
      }),
  };
}
