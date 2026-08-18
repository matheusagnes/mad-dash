import { api } from '@/lib/http';
import type {
  GovernanceCard,
  GovernanceHome,
  GovernanceSubject,
  VerificationDetail,
} from './types';

const BASE = '/api/v1/governance';

/**
 * PUT / DELETE state the DESIRED state instead of toggling: the star is fired
 * optimistically while the user keeps navigating, so a retried request must be
 * a no-op, never an undo.
 */
export const governanceApi = {
  home: (collection?: string) =>
    api.get<GovernanceHome>(
      `${BASE}/home${collection ? `?collection=${encodeURIComponent(collection)}` : ''}`,
    ),

  favorites: (type?: GovernanceSubject) =>
    api.get<GovernanceCard[]>(`${BASE}/favorites${type ? `?type=${type}` : ''}`),

  recents: () => api.get<GovernanceCard[]>(`${BASE}/recents`),

  star: (type: GovernanceSubject, ulid: string) =>
    api.put<GovernanceCard>(`${BASE}/favorites/${type}/${ulid}`, {}),

  unstar: (type: GovernanceSubject, ulid: string) =>
    api.delete<GovernanceCard>(`${BASE}/favorites/${type}/${ulid}`),

  pins: (collection?: string) =>
    api.get<GovernanceCard[]>(
      `${BASE}/pins${collection ? `?collection=${encodeURIComponent(collection)}` : ''}`,
    ),

  pin: (type: GovernanceSubject, ulid: string, collectionUlid?: string | null) =>
    api.put<GovernanceCard>(`${BASE}/pins/${type}/${ulid}`, {
      collectionUlid: collectionUlid ?? null,
    }),

  unpin: (type: GovernanceSubject, ulid: string) =>
    api.delete<GovernanceCard>(`${BASE}/pins/${type}/${ulid}`),

  reorderPins: (
    items: { type: GovernanceSubject; ulid: string }[],
    collectionUlid?: string | null,
  ) =>
    api.post<GovernanceCard[]>(`${BASE}/pins/order`, {
      items,
      collectionUlid: collectionUlid ?? null,
    }),

  verification: (type: GovernanceSubject, ulid: string) =>
    api.get<VerificationDetail>(`${BASE}/verifications/${type}/${ulid}`),

  verify: (type: GovernanceSubject, ulid: string, note?: string | null) =>
    api.put<GovernanceCard>(`${BASE}/verifications/${type}/${ulid}`, { note: note ?? null }),

  unverify: (type: GovernanceSubject, ulid: string) =>
    api.delete<GovernanceCard>(`${BASE}/verifications/${type}/${ulid}`),
};
