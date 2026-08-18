import { api } from '@/lib/http';
import type { Collection, CollectionItemKind, CollectionPayload } from './types';

const BASE = '/api/v1/collections';

export const collectionsApi = {
  list: () => api.get<Collection[]>(BASE),

  create: (payload: CollectionPayload) => api.post<Collection>(BASE, payload),

  update: (ulid: string, payload: Partial<CollectionPayload>) =>
    api.patch<Collection>(`${BASE}/${ulid}`, payload),

  /** Items are UNCOLLECTED, never deleted, when their collection goes away. */
  remove: (ulid: string) => api.delete<null>(`${BASE}/${ulid}`),

  /**
   * Files one item. This is the item's OWN update endpoint — collections
   * carry no membership route: `collectionUlid: null` uncollects it.
   */
  assign: (kind: CollectionItemKind, ulid: string, collectionUlid: string | null) =>
    api.patch<unknown>(`/api/v1/${kind}/${ulid}`, { collectionUlid }),
};
