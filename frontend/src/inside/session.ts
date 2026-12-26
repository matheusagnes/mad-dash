/** The session of the person: what the page of the other system says, for a token of ours. */
import { queryClient } from '@/app/query-client';
import { useSessionStore } from '@/features/auth/session-store';
import { organizationKeys } from '@/features/organizations/queries';
import type { Membership } from '@/features/organizations/types';
import { ApiError, apiUrl, type ApiErrorBody } from '@/lib/http';

/** Without the token that the studio layer would send, which may be of who was here before. */
async function ask<T>(path: string, init: RequestInit): Promise<T> {
  const response = await fetch(apiUrl(path), init);
  const answer = (await response.json().catch(() => ({}))) as { data?: T; error?: ApiErrorBody };
  if (!response.ok || answer.data === undefined) {
    const { code = 'http.unexpected', message = '', details } = answer.error ?? {};
    throw new ApiError(response.status, code, message, details);
  }
  return answer.data;
}

/** Who sees what. While it is the same, a new token changes nothing on the screen. */
function reach({ user, organizations }: Membership): string {
  const current = organizations.find((one) => one.current);
  return JSON.stringify([
    user.ulid,
    current?.ulid,
    current?.can,
    current?.customers?.map(({ ulid }) => ulid),
  ]);
}

/** Answers with the moments when the session began and when it ends. */
export async function enter(jwt: string): Promise<{ from: number; until: number }> {
  const { token, expiresAt } = await ask<{ token: string; expiresAt: string }>(
    '/api/embed/v1/session',
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ jwt }),
    },
  );
  const next = await ask<Membership>('/api/v1/auth/me', {
    headers: { Accept: 'application/json', Authorization: `Bearer ${token}` },
  });
  const now = queryClient.getQueryData<Membership>(organizationKeys.membership());
  const session = useSessionStore.getState();
  if (session.phase === 'authed' && now && reach(now) === reach(next)) {
    useSessionStore.setState({ token });
  } else {
    session.setSession(next.user, token);
  }
  queryClient.setQueryData(organizationKeys.membership(), next);
  return { from: Date.now(), until: Date.parse(expiresAt) };
}
