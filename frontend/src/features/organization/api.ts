// REST client for members and email invitations.
//
// Two audiences in one file on purpose: `membersApi` / `invitationsApi` are
// the ADMIN endpoints (bearer token + admin role), while `invitationLinkApi`
// is the PUBLIC pair behind /invitations/{token} — no session required, the token
// in the path is the credential.
import { api } from '@/lib/http';
import type {
  AcceptAsNewUserPayload,
  AcceptedMembership,
  AcceptedSession,
  AssignableRole,
  Invitation,
  InvitationPayload,
  InvitationPreview,
  OrganizationMember,
} from './types';

const INVITATIONS = '/api/v1/organizations/current/invitations';

export const membersApi = {
  monitoring: (ulid: string, enabled: boolean) =>
    api.put<{ ulid: string; operationalMonitoring: boolean }>(
      `/api/v1/organizations/members/${ulid}/operational-monitoring`,
      { enabled },
    ),
  list: () => api.get<OrganizationMember[]>('/api/v1/organizations/members'),

  updateRole: (ulid: string, role: AssignableRole) =>
    api.patch<OrganizationMember>(`/api/v1/organizations/members/${ulid}`, { role }),

  remove: (ulid: string) => api.delete<null>(`/api/v1/organizations/members/${ulid}`),
};

export const invitationsApi = {
  list: () => api.get<Invitation[]>(INVITATIONS),

  create: (payload: InvitationPayload) => api.post<Invitation>(INVITATIONS, payload),

  revoke: (ulid: string) => api.delete<null>(`${INVITATIONS}/${ulid}`),

  resend: (ulid: string) => api.post<Invitation>(`${INVITATIONS}/${ulid}/resend`),
};

export const invitationLinkApi = {
  show: (token: string) => api.get<InvitationPreview>(`/api/v1/invitations/${token}`),

  /** Signed out: creates the account bound to the INVITED address. */
  acceptAsNewUser: (token: string, payload: AcceptAsNewUserPayload) =>
    api.post<AcceptedSession>(`/api/v1/invitations/${token}/accept`, payload),

  /** Signed in: an empty body, the bearer identifies the accepting user. */
  acceptAsCurrentUser: (token: string) =>
    api.post<AcceptedMembership>(`/api/v1/invitations/${token}/accept`),
};
