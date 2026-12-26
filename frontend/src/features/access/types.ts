import type { Ability } from '@/features/organizations/types';
/**
 * Frontend mirror of the granular-permissions contract:
 *
 *   GET|PUT /api/v1/datasources/{ulid}/access
 *   GET|PUT /api/v1/collections/{ulid}/access
 *
 * Out: {restricted, members: [{ulid, name, email}], groups: [{ulid, name}]}
 * In:  {restricted, userIds: [ulid…]} — a full REPLACEMENT of the grant list,
 *      not a delta. Optional groupIds replaces group grants when supplied;
 *      omission preserves them for older clients.
 *
 * `restricted: false` is the default everywhere: an unrestricted subject is
 * visible to the whole organization, exactly as before the feature existed.
 */

/** The two restrictable subjects — also the API path segment. */
export const ACCESS_SUBJECTS = ['datasources', 'collections'] as const;
export type AccessSubject = (typeof ACCESS_SUBJECTS)[number];

export type AccessPermission = 'view' | 'edit' | 'manage';

/** What somebody may ask a connection by themselves. */
export type AccessQueries = 'none' | 'builder' | 'sql';

export interface AccessMember {
  permission?: AccessPermission;
  queries?: AccessQueries;
  ulid: string;
  name: string;
  email: string;
}

export interface AccessState {
  restricted: boolean;
  /** Of a customer: its team and its people have it whatever is chosen here. */
  ofCustomer?: boolean;
  members: AccessMember[];
  groups?: (Pick<AccessGroup, 'ulid' | 'name'> & {
    permission?: AccessPermission;
    queries?: AccessQueries;
  })[];
  availableGroups?: AccessGroup[];
}

export interface AccessPayload {
  restricted: boolean;
  userIds: string[];
  groupIds?: string[];
  userPermissions?: Record<string, AccessPermission>;
  groupPermissions?: Record<string, AccessPermission>;
  userQueries?: Record<string, AccessQueries>;
  groupQueries?: Record<string, AccessQueries>;
  /** Somebody saw what the people of a customer would read of a shared connection. */
  confirmShared?: boolean;
}

export interface AccessGroup {
  ulid: string;
  name: string;
  description: string | null;
  downloads?: boolean;
  /** What it lends to its editors of the work of an administrator. */
  abilities?: Ability[];
  /** Questions to the assistant for each person in a month, or null when the group does not say. */
  assistantMonthly?: number | null;
  /** The tools that programs of its people may use, or null when the group does not say. */
  agentTools?: string[] | null;
  /** In the groups of a customer, which change with it. */
  part?: 'team' | 'people';
  members: (AccessMember & { manages?: boolean })[];
}

export interface GroupPayload {
  name: string;
  description: string | null;
  downloads: boolean;
  abilities: Ability[];
  managerIds: string[];
  assistantMonthly: number | null;
  agentTools: string[] | null;
  userIds: string[];
}
