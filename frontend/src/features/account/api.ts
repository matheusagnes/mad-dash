import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { addPasskey } from '@/features/auth/passkey';
import type { Proof } from '@/features/second-factor/api';
import { api, http } from '@/lib/http';

export type SignInMethod =
  | 'password'
  | 'oidc'
  | 'saml'
  | 'ldap'
  | 'host'
  | 'google'
  | 'microsoft'
  | 'github'
  | 'passkey'
  | 'demo'
  | 'administrator'
  | 'server';

export interface Session {
  id: number;
  method: SignInMethod;
  /** "Chrome, Windows", or null when the program did not say. */
  device: string | null;
  ipAddress: string | null;
  createdAt: string;
  lastUsedAt: string;
  current: boolean;
}

export interface SignIn {
  id: number;
  method: SignInMethod;
  outcome:
    | 'ok'
    | 'wrong_password'
    | 'wrong_code'
    | 'too_many'
    | 'factor_on'
    | 'factor_off'
    | 'factor_reset'
    | 'passkey_added'
    | 'passkey_removed'
    | 'provider_linked'
    | 'provider_refused'
    | 'provider_allowed';
  device: string | null;
  ipAddress: string | null;
  createdAt: string;
  /** Only in the list of the whole team. */
  user?: { ulid: string; name: string; email: string };
  /** Who did it, when it was not the person. */
  by?: { ulid: string; name: string; email: string };
}

export interface Account {
  method: SignInMethod;
  hasPassword: boolean;
  /** False when there is one, but not in a session that came through an organization's provider. */
  canChangePassword: boolean;
  secondFactor: {
    on: boolean;
    since: string | null;
    recoveryCodesLeft: number;
    /** False when it is up to the provider that the person signed in at. */
    mine: boolean;
  };
  /** Emails about the comments of the dashboards. */
  commentEmails: boolean;
}

export interface SignInPage {
  items: SignIn[];
  page: number;
  pages: number;
}

export const accountKeys = {
  account: ['account'] as const,
  sessions: (of: string | null) => ['account', 'sessions', of] as const,
  signIns: (path: string, page: number) => ['account', 'sign-ins', path, page] as const,
};

/** `of` is a member of the organization, or null for the person who asks. */
function sessionsPath(of: string | null) {
  return of === null ? '/api/v1/me/sessions' : `/api/v1/organizations/members/${of}/sessions`;
}

export function useAccount() {
  return useQuery({
    queryKey: accountKeys.account,
    queryFn: () => api.get<Account>('/api/v1/me/account'),
  });
}

export function useChangePassword() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (payload: { currentPassword: string; password: string }) =>
      api.put<null>('/api/v1/me/password', payload),
    onSuccess: () => client.invalidateQueries({ queryKey: accountKeys.account }),
  });
}

export function useChangeEmails() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (comments: boolean) => api.put<null>('/api/v1/me/emails', { comments }),
    onSuccess: () => client.invalidateQueries({ queryKey: accountKeys.account }),
  });
}

export interface Passkeys {
  /** False when the company decides how the person signs in. */
  mine: boolean;
  passkeys: { id: number; name: string; createdAt: string; lastUsedAt: string | null }[];
}

const PASSKEYS = '/api/v1/me/passkeys';
const passkeysKey = ['account', 'passkeys'] as const;

export function usePasskeys() {
  return useQuery({ queryKey: passkeysKey, queryFn: () => api.get<Passkeys>(PASSKEYS) });
}

export function useAddPasskey() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: addPasskey,
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: passkeysKey });
      await client.invalidateQueries({ queryKey: ['account', 'sign-ins'] });
      // The sign-in page only has the button once somebody has one.
      await client.invalidateQueries({ queryKey: ['auth', 'sso-config'] });
    },
  });
}

export function useRemovePasskey() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.delete<null>(`${PASSKEYS}/${id}`),
    onSettled: async () => {
      await client.invalidateQueries({ queryKey: passkeysKey });
      await client.invalidateQueries({ queryKey: ['account', 'sign-ins'] });
    },
  });
}

export interface LinkedProvider {
  provider: 'google' | 'microsoft' | 'github';
  /** False after the person refused it. */
  opens: boolean;
  /** Of the account there, once one was used. */
  email: string | null;
  linkedAt: string | null;
}

const PROVIDERS = '/api/v1/me/providers';
const providersKey = ['account', 'providers'] as const;

export function useProviders() {
  return useQuery({
    queryKey: providersKey,
    // Mine is false when the company decides how the person signs in.
    queryFn: () => api.get<{ mine: boolean; providers: LinkedProvider[] }>(PROVIDERS),
  });
}

function useProviderChanged() {
  const client = useQueryClient();
  // The list of the sessions too: refusing one ends what it opened.
  return () => client.invalidateQueries({ queryKey: accountKeys.account });
}

export function useRefuseProvider() {
  return useMutation({
    mutationFn: (provider: LinkedProvider['provider']) =>
      api.delete<null>(`${PROVIDERS}/${provider}`),
    onSettled: useProviderChanged(),
  });
}

export function useAllowProvider() {
  return useMutation({
    mutationFn: ({ provider, ...proof }: { provider: LinkedProvider['provider'] } & Proof) =>
      api.post<null>(`${PROVIDERS}/${provider}`, proof),
    onSuccess: useProviderChanged(),
  });
}

export function useSessions(of: string | null, enabled = true) {
  return useQuery({
    queryKey: accountKeys.sessions(of),
    queryFn: () => api.get<Session[]>(sessionsPath(of)),
    enabled,
  });
}

/** Ends one session, or without an id all of them (for oneself, all the others). */
export function useEndSessions(of: string | null) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (id?: number) =>
      api.delete<null>(id === undefined ? sessionsPath(of) : `${sessionsPath(of)}/${id}`),
    onSettled: () => client.invalidateQueries({ queryKey: accountKeys.sessions(of) }),
  });
}

export function useSignIns(team: boolean, page: number, refused: boolean) {
  const path = team
    ? `/api/v1/organizations/current/sign-ins${refused ? '?outcome=refused&' : '?'}`
    : '/api/v1/me/sign-ins?';
  return useQuery({
    queryKey: accountKeys.signIns(path, page),
    queryFn: async (): Promise<SignInPage> => {
      const { data, meta } = await http<SignIn[]>(`${path}page=${page}`);
      const { total = 0, perPage = 20 } = (meta ?? {}) as { total?: number; perPage?: number };
      return { items: data, page, pages: Math.max(1, Math.ceil(total / perPage)) };
    },
    placeholderData: (previous) => previous,
  });
}
