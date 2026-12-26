import { api } from '@/lib/http';
import type { Brand } from '@/shared/look';
import type { SessionUser } from './session-store';

export interface LoginPayload {
  email: string;
  password: string;
  captcha?: string;
}

export interface RegisterPayload {
  name: string;
  email: string;
  password: string;
  // Registering always creates the user's first organization.
  organizationName: string;
  captcha?: string;
  /** The code of the link of who brought the person. */
  referral?: string;
}

export interface AuthSession {
  user: SessionUser;
  token: string;
}

/** One organization that offers SAML, and the URL that starts its login. */
export interface SamlLoginOption {
  name: string;
  loginUrl: string;
}

export type SocialProvider = 'google' | 'microsoft' | 'github';

/**
 * Public SSO config. Unauthenticated by necessity — the login page has to
 * know which buttons to render before anyone has signed in.
 *
 * `enabled`/`label` describe the instance-wide OIDC connection. `saml` is a
 * LIST because a SAML federation is negotiated per organization, and an
 * anonymous visitor cannot tell us which workspace they belong to yet. It is
 * empty when no organization has SAML enabled, and also when the operator set
 * `MD_SAML_SHOW_ON_LOGIN=false` to keep workspace names off the login page.
 */
export interface SsoConfig {
  /** Optional for compatibility with servers predating registration controls. */
  registrationEnabled?: boolean;
  /** Absent unless organizations have a link to bring others. */
  referrals?: boolean;
  /** False when the server has no email to send the link in. */
  passwordReset?: boolean;
  /** Characters a new password needs. */
  passwordMin?: number;
  enabled: boolean;
  label: string;
  saml: SamlLoginOption[];
  /** Absent when the installation offers none. */
  social?: SocialProvider[];
  /** Absent until somebody has one. */
  passkeys?: boolean;
  captcha?: { provider: 'turnstile' | 'hcaptcha'; siteKey: string };
  /** Of the organization that the installation shows to everybody. */
  brand?: Brand;
}

/**
 * What a right password opens: a session, the question for the code of the second factor, or
 * the secret to choose another when it is too old.
 */
export type LoginAnswer = AuthSession | { challenge: string } | { renewal: string };

export const authApi = {
  login: (payload: LoginPayload) => api.post<LoginAnswer>('/api/v1/auth/login', payload),
  loginCode: (challenge: string, code: string) =>
    api.post<AuthSession | { renewal: string }>('/api/v1/auth/login/code', { challenge, code }),
  register: (payload: RegisterPayload) => api.post<AuthSession>('/api/v1/auth/register', payload),
  forgotPassword: (payload: { email: string; captcha?: string }) =>
    api.post<null>('/api/v1/auth/password/forgot', payload),
  resetPassword: (token: string, password: string) =>
    api.post<null>('/api/v1/auth/password/reset', { token, password }),
  /** The address is of the provider of the organization, where the person leaves too. */
  logout: () => api.post<{ providerUrl: string } | null>('/api/v1/auth/logout'),
  // NOTE: `/auth/me` is deliberately NOT here. It has two consumers (the
  // session store and useCurrentRole), so it lives behind ONE cached query —
  // organizationsApi.membership() under organizationKeys.membership(). A
  // second uncached wrapper is how it ended up firing twice per page load.
  ssoConfig: () => api.get<SsoConfig>('/api/v1/auth/sso-config'),
};
