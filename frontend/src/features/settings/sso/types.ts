/**
 * Settings › SSO — the shapes the SAML + SCIM panel talks in.
 *
 * They mirror backend/handlers/sso exactly.
 * Nothing here ever carries a secret: the SP private key never leaves the
 * server, and a SCIM token's plaintext exists only in the one response that
 * mints it (`ScimTokenCreated`), never in the list.
 */

/** One trusted IdP signing certificate, described rather than shipped whole. */
export interface CertificateSummary {
  fingerprint: string;
  notAfter: string | null;
  subject: string | null;
}

export type SsoRole = 'admin' | 'editor' | 'viewer';

export type RequestBinding = 'redirect' | 'post';

export interface AttributeMap {
  email: string;
  name: string;
  groups: string;
  /** Attributes of the person that the rules may use: the name here, and the provider's. */
  others?: Record<string, string>;
}

export interface SamlConnection {
  ulid: string;
  enabled: boolean;
  /**
   * What `/login` will actually do with this row: enabled AND carrying the
   * three things without which an assertion cannot be validated (entity id,
   * SSO URL, at least one certificate). `enabled` on its own is a switch
   * position — the server filters the provider list on THIS.
   */
  usable: boolean;
  idpEntityId: string | null;
  idpSsoUrl: string | null;
  idpSloUrl: string | null;
  certificates: CertificateSummary[];
  nameIdFormat: string;
  requestBinding: RequestBinding;
  wantAssertionsSigned: boolean;
  wantResponseSigned: boolean;
  signAuthnRequests: boolean;
  hasSpKeypair: boolean;
  allowIdpInitiated: boolean;
  clockSkewS: number;
  jitProvisioning: boolean;
  attributeMap: AttributeMap;
  groupRoleMap: Record<string, SsoRole>;
  defaultRole: SsoRole;
  lastLoginAt: string | null;
  /** The values an IdP admin pastes into their console. */
  sp: {
    entityId: string;
    acsUrl: string;
    metadataUrl: string;
    loginUrl: string;
    logoutUrl: string;
    certificate: string | null;
  };
  scim: { baseUrl: string };
}

export interface SsoOverview {
  connection: SamlConnection | null;
  urls: { scimBaseUrl: string; appUrl: string };
  oidc: { enabled: boolean };
}

/** PUT payload — every field optional, so the form can save one section. */
export interface SamlConnectionPayload {
  enabled?: boolean;
  idpEntityId?: string;
  idpSsoUrl?: string;
  idpSloUrl?: string | null;
  certificates?: string[];
  nameIdFormat?: string;
  requestBinding?: RequestBinding;
  wantAssertionsSigned?: boolean;
  wantResponseSigned?: boolean;
  signAuthnRequests?: boolean;
  allowIdpInitiated?: boolean;
  clockSkewS?: number;
  jitProvisioning?: boolean;
  attributeMap?: Partial<AttributeMap>;
  groupRoleMap?: Record<string, SsoRole>;
  defaultRole?: SsoRole;
}

/** What parsing an IdP metadata document prefills. */
export interface ParsedIdpMetadata {
  idpEntityId: string | null;
  idpSsoUrl: string | null;
  idpSloUrl: string | null;
  certificates: string[];
  nameIdFormat: string | null;
}

export interface DiagnosticCheck {
  key: string;
  ok: boolean;
  detail: string | null;
}

/** Validating a real SAMLResponse an admin captured from their browser. */
export interface ConnectionProbe {
  ok: boolean;
  message: string | null;
  email: string | null;
  groups: string[];
  role: SsoRole | null;
  signedElements: string[];
}

export interface ConnectionTestResult {
  checks: DiagnosticCheck[];
  probe: ConnectionProbe | null;
}

export interface ScimToken {
  id: number;
  name: string;
  tokenPrefix: string;
  lastUsedAt: string | null;
  expiresAt: string | null;
  revokedAt: string | null;
  createdAt: string | null;
  createdBy: string | null;
}

/** Only the mint response carries `token`, and only once. */
export interface ScimTokenCreated extends ScimToken {
  token: string;
}

export type ProvisionSource = 'local' | 'saml' | 'scim' | 'host';

export interface ProvisionedMember {
  ulid: string;
  name: string;
  email: string;
  role: string;
  source: ProvisionSource;
  externalId: string | null;
  active: boolean;
  deactivatedAt: string | null;
  joinedAt: string | null;
}

export interface ProvisionedMembersPage {
  members: ProvisionedMember[];
  total: number;
  page: number;
  perPage: number;
}
