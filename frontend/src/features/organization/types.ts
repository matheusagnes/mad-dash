// Wire types for organization membership. camelCase on the wire, snake_case
// in the database — mirrors the backend payloads exactly.

/** `owner` exists but is never assignable: it is created by registration. */
export type MemberRole = 'owner' | 'admin' | 'editor' | 'viewer';

/** The roles an invitation (or a role change) may grant. */
export type AssignableRole = 'admin' | 'editor' | 'viewer';

export const ASSIGNABLE_ROLES: AssignableRole[] = ['admin', 'editor', 'viewer'];

export interface OrganizationMember {
  operationalMonitoring?: boolean;
  ulid: string;
  name: string;
  email: string;
  locale?: string;
  role: MemberRole;
  /** Somebody of a customer, who only reads. */
  external?: boolean;
  joinedAt: string | null;
}

export interface Invitation {
  ulid: string;
  email: string;
  role: AssignableRole;
  /** ISO 8601. The link stops working after this instant. */
  expiresAt: string | null;
  acceptedAt: string | null;
  /** Display name of the admin who sent it, when the API loaded it. */
  invitedBy: string | null;
  /** The customer that the person is of. */
  customer?: { ulid: string; name: string } | null;
  createdAt: string | null;
}

export interface InvitationPayload {
  email: string;
  role: AssignableRole;
}

/**
 * What the PUBLIC /invitations/{token} page gets before anyone signs in.
 * `expired` folds "past its expiry" and "already accepted" into one dead end;
 * `hasAccount` decides between the create-account form and "sign in to
 * accept".
 */
export interface InvitationPreview {
  organizationName: string;
  email: string;
  role: AssignableRole;
  expired: boolean;
  alreadyMember: boolean;
  hasAccount: boolean;
}

export interface AcceptAsNewUserPayload {
  name: string;
  password: string;
  locale?: string;
}

/** New-user accept: a full session, exactly like registering. */
export interface AcceptedSession {
  token: string;
  tokenType: string;
  user: { ulid: string; name: string; email: string; locale?: string };
  organization: { ulid: string; name: string; slug: string } | null;
  role: AssignableRole;
}

/** Signed-in accept: no token, the caller already has one. */
export interface AcceptedMembership {
  user: { ulid: string; name: string; email: string; locale?: string };
  organization: { ulid: string; name: string; slug: string } | null;
  role: AssignableRole;
}
