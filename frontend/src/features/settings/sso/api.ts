import { api, http } from '@/lib/http';
import type {
  ConnectionTestResult,
  ParsedIdpMetadata,
  ProvisionedMember,
  ProvisionedMembersPage,
  SamlConnection,
  SamlConnectionPayload,
  ScimToken,
  ScimTokenCreated,
  SsoOverview,
} from './types';
import type { Envelope } from '@/lib/http';

const BASE = '/api/v1/sso';

/**
 * Settings › SSO. Every endpoint is admin-only server-side, so the queries
 * that call them stay disabled until the caller's role is known — a viewer
 * must never fire a request that is guaranteed to 403.
 */
export const ssoApi = {
  overview: () => api.get<SsoOverview>(`${BASE}/connection`),

  save: (payload: SamlConnectionPayload) => api.put<SamlConnection>(`${BASE}/connection`, payload),

  /** Parses a pasted IdP metadata document. Nothing is saved until the form is. */
  parseMetadata: (metadata: string) =>
    api.post<ParsedIdpMetadata>(`${BASE}/connection/metadata`, { metadata }),

  /** Generates the SP keypair. The private half never comes back. */
  generateKeypair: () => api.post<SamlConnection>(`${BASE}/connection/keypair`),

  /**
   * Static checks, plus — when the admin pastes a real SAMLResponse captured
   * from their browser — the actual validator's verdict on it.
   */
  test: (samlResponse?: string) =>
    api.post<ConnectionTestResult>(`${BASE}/connection/test`, { samlResponse: samlResponse ?? null }),

  tokens: () => api.get<ScimToken[]>(`${BASE}/scim/tokens`),

  /** The response carries the plaintext secret exactly once. */
  mintToken: (name: string) => api.post<ScimTokenCreated>(`${BASE}/scim/tokens`, { name }),

  revokeToken: (id: number) => api.delete<void>(`${BASE}/scim/tokens/${id}`),

  /**
   * Paginated, so a directory-backed organization — the one place this list
   * gets long — never ships thousands of rows into the settings screen.
   * Goes through `http` rather than `api.get` because the page counters live
   * in the envelope's `meta`, which the convenience verbs drop.
   */
  members: async (page: number, perPage = 25): Promise<ProvisionedMembersPage> => {
    const envelope: Envelope<ProvisionedMember[]> = await http<ProvisionedMember[]>(
      `${BASE}/members?page=${page}&perPage=${perPage}`,
      { method: 'GET' },
    );

    return {
      members: envelope.data,
      total: Number(envelope.meta?.total ?? envelope.data.length),
      page: Number(envelope.meta?.page ?? page),
      perPage: Number(envelope.meta?.perPage ?? perPage),
    };
  },
};
