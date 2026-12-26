/**
 * TanStack Query layer for organization membership.
 *
 * Both queries are long-lived on purpose: a member list and the caller's own
 * role change rarely, and several screens ask for them at once (every access
 * section on the page). A generous staleTime keeps that to one request.
 */
import { useQuery } from '@tanstack/react-query';
import { organizationsApi } from './api';
import { type Ability, ADMIN_ROLES, type InsideAbility, type OrganizationRole } from './types';

const STALE_MS = 5 * 60_000;

/**
 * Exported because the SESSION STORE shares this exact query: `/auth/me` is
 * both "who am I" and "what is my role", and the two consumers must not each
 * fire their own request. See `fetchMe` in features/auth/session-store.
 */
export const MEMBERSHIP_STALE_MS = STALE_MS;

export const organizationKeys = {
  all: ['organizations'] as const,
  members: () => [...organizationKeys.all, 'members'] as const,
  membership: () => [...organizationKeys.all, 'membership'] as const,
};

export function useOrganizationMembers(enabled = true) {
  return useQuery({
    queryKey: organizationKeys.members(),
    queryFn: () => organizationsApi.members(),
    staleTime: STALE_MS,
    enabled,
  });
}

/**
 * The caller's role in the organization they are currently working in.
 * `isAdmin` covers admin AND owner — the two roles that manage access grants.
 * While the query is in flight the answer is "not admin", so an admin-only
 * control fades in rather than flashing for everyone.
 */
export function useCurrentRole(): {
  role: OrganizationRole | null;
  isAdmin: boolean;
  /** Whether they do this part of administration, by role or by a group. */
  can: (ability: Ability) => boolean;
  isPending: boolean;
} {
  const query = useQuery({
    queryKey: organizationKeys.membership(),
    queryFn: () => organizationsApi.membership(),
    staleTime: STALE_MS,
  });

  const current = query.data?.organizations.find((organization) => organization.current);
  const role = current?.role ?? null;
  const isAdmin = role !== null && ADMIN_ROLES.includes(role);

  return {
    role,
    isAdmin,
    can: (ability) => isAdmin || (current?.abilities?.includes(ability) ?? false),
    isPending: query.isPending,
  };
}

/**
 * People of a customer, and whoever is in the page of another system, have a closed list of
 * routes. The assistant, the questions of their own and the events are not in it.
 */
export function useReach(): { inside: InsideAbility[] | null; isClosed: boolean } {
  const query = useQuery({
    queryKey: organizationKeys.membership(),
    queryFn: () => organizationsApi.membership(),
    staleTime: STALE_MS,
  });
  const current = query.data?.organizations.find((organization) => organization.current);
  const inside = current?.can ?? null;
  return { inside, isClosed: inside !== null || current?.external === true };
}

/** Whether the current organization is a space of another one. */
export function useSpaceOf(): { isSpace: boolean; isPending: boolean } {
  const query = useQuery({
    queryKey: organizationKeys.membership(),
    queryFn: () => organizationsApi.membership(),
    staleTime: STALE_MS,
  });
  const current = query.data?.organizations.find((organization) => organization.current);
  return { isSpace: current?.spaceOf !== undefined, isPending: query.isPending };
}
