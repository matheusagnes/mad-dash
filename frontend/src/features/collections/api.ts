import { api } from '@/lib/http';
import type { Collection, CollectionPayload, FiledItem, Unused } from './types';

const BASE = '/api/v1/collections';

export const collectionsApi = {
  list: () => api.get<Collection[]>(BASE),

  create: (payload: CollectionPayload) => api.post<Collection>(BASE, payload),

  update: (ulid: string, payload: Partial<CollectionPayload>) =>
    api.patch<Collection>(`${BASE}/${ulid}`, payload),

  /** What is in it goes to the folder around it. */
  remove: (ulid: string) => api.delete<null>(`${BASE}/${ulid}`),

  /** The folder of who asks. The first time makes it. */
  mine: () => api.post<Collection>(`${BASE}/mine`),

  /** All of them, or none. */
  move: (items: FiledItem[], collectionUlid: string | null, confirmAccess: boolean) =>
    api.post<{ count: number }>(`${BASE}/move`, {
      items: refs(items),
      collectionUlid,
      ...(confirmAccess ? { confirmAccess } : {}),
    }),

  trash: (items: FiledItem[]) =>
    api.post<{ count: number }>(`${BASE}/trash`, { items: refs(items) }),

  unused: (days: number) => api.get<Unused>(`${BASE}/unused?days=${days}`),
};

const refs = (items: FiledItem[]) => items.map(({ type, ulid }) => ({ type, ulid }));
