import type { Membership, OrganizationRole } from '@/features/organizations/types';

/** A complete auth/me response for tests that exercise role-aware navigation. */
export function membership(role: OrganizationRole = 'editor'): Membership {
  return {
    user: { ulid: 'user-1', name: 'Test member', email: 'member@example.test' },
    organizations: [{ ulid: 'org-1', name: 'Test workspace', slug: 'test', role, current: true }],
  };
}
