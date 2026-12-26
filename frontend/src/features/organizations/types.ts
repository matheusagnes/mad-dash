/**
 * Frontend mirror of the organization membership contract:
 * - OrganizationMember  = a row of the members
 * - OrganizationSummary = one entry of `organizations` in /auth/me
 *
 * `role` drives admin-only affordances in the studio. It is NEVER a security
 * boundary — every gated route is enforced server-side by the `org.role`
 * middleware; hiding a control just spares members a guaranteed 403.
 */

import type { Brand } from '@/shared/look';

export const ORGANIZATION_ROLES = ['viewer', 'editor', 'admin', 'owner'] as const;
export type OrganizationRole = (typeof ORGANIZATION_ROLES)[number];

/** Roles that manage access grants (permissions). */
export const ADMIN_ROLES: readonly OrganizationRole[] = ['admin', 'owner'];

/** Parts of the work of an administrator that a group lends to its editors. */
export const ABILITIES = ['settings', 'monitoring', 'deliveries', 'data', 'transforms'] as const;
export type Ability = (typeof ABILITIES)[number];

export interface OrganizationMember {
  ulid: string;
  name: string;
  email: string;
  locale?: string | null;
  role: OrganizationRole;
  joinedAt?: string | null;
  /** Somebody of a customer, who is not of the organization. */
  external?: boolean;
}

/** What a session in the page of another system may be given, besides opening a dashboard. */
export const INSIDE_ABILITIES = ['browse', 'downloads', 'notices', 'ask', 'edit'] as const;
export type InsideAbility = (typeof INSIDE_ABILITIES)[number];

/** One of the customers of the person, with the brand that they see. */
export interface OpenCustomer {
  ulid: string;
  name: string;
  brand?: Brand;
}

export interface OrganizationSummary {
  ulid: string;
  name: string;
  slug: string;
  planCode?: string | null;
  createdAt?: string | null;
  role: OrganizationRole;
  current: boolean;
  /** What their groups lend them. Administrators have them all. */
  abilities?: Ability[];
  /** False when a group of theirs keeps results from leaving in a file. */
  downloads?: boolean;
  /** What the page of another system was given, when the session is in one. Null in the studio. */
  can?: InsideAbility[] | null;
  /** Nothing in it opens until the person turns on a second factor. */
  secondFactorMissing?: boolean;
  /** They are of the customers below, and see nothing else of the organization. */
  external?: boolean;
  customers?: OpenCustomer[];
  /** The organization that this one is a space of. */
  spaceOf?: string;
  /** Another rule that keeps the person out now. */
  refusedBy?: 'auth.network_refused' | 'auth.outside_hours' | 'auth.sso_required';
}

/** GET /auth/me — the signed-in user plus every organization they belong to. */
export interface Membership {
  user: import('@/features/auth/session-store').SessionUser;
  organizations: OrganizationSummary[];
}
