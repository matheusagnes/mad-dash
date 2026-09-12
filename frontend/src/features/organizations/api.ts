import { api } from '@/lib/http';
import type { Membership, OrganizationMember } from './types';

export const organizationsApi = {
  /** Every member of the CURRENT organization, with their role. */
  members: () => api.get<OrganizationMember[]>('/api/v1/organizations/members'),

  /**
   * The signed-in user's memberships. This is the only endpoint that reports
   * the caller's ROLE in the current organization, which is why the
   * organizations module — not the auth module — owns the call.
   */
  membership: () => api.get<Membership>('/api/v1/auth/me'),
  membershipIn: (ulid: string) =>
    api.get<Membership>('/api/v1/auth/me', { headers: { 'X-Organization': ulid } }),
};
