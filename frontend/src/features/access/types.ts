/**
 * Frontend mirror of the granular-permissions contract
 * (App\Http\Controllers\Api\V1\AccessController):
 *
 *   GET|PUT /api/v1/datasources/{ulid}/access
 *   GET|PUT /api/v1/collections/{ulid}/access
 *
 * Out: {restricted, members: [{ulid, name, email}]}
 * In:  {restricted, userIds: [ulid…]} — a full REPLACEMENT of the grant list,
 *      not a delta, because the UI edits a member multi-select.
 *
 * `restricted: false` is the default everywhere: an unrestricted subject is
 * visible to the whole organization, exactly as before the feature existed.
 */

/** The two restrictable subjects — also the API path segment. */
export const ACCESS_SUBJECTS = ['datasources', 'collections'] as const;
export type AccessSubject = (typeof ACCESS_SUBJECTS)[number];

export interface AccessMember {
  ulid: string;
  name: string;
  email: string;
}

export interface AccessState {
  restricted: boolean;
  members: AccessMember[];
}

export interface AccessPayload {
  restricted: boolean;
  userIds: string[];
}
