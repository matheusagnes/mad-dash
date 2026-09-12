import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { queryClient } from '@/app/query-client';
import { organizationKeys } from '@/features/organizations/queries';
import { useBuilderStore } from '@/features/widgets/builder-store';
import { api, getBlob, studioHeaders } from '@/lib/http';
import { sessionSignal } from '@/lib/session-lifecycle';
import { useSessionStore } from '../session-store';

const user = { ulid: 'person', name: 'Person', email: 'person@example.test' };
const membership = {
  user,
  organizations: [{ ulid: 'client-b', name: 'Client B', role: 'viewer', current: true }],
};

beforeEach(() => useSessionStore.getState().setSession(user, 'token'));
afterEach(() => {
  vi.restoreAllMocks();
  useSessionStore.getState().clearSession();
});

it('validates membership, isolates scratch/cache state and scopes JSON and downloads in this tab', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValue(Response.json({ data: membership }));
  queryClient.setQueryData(['private', 'client-a'], 'private value');
  useBuilderStore.getState().setName('Unsaved client A question');
  sessionStorage.setItem('md.explore.question', 'private question');
  const signal = sessionSignal();
  await useSessionStore.getState().chooseOrganization('client-b');
  expect(fetch.mock.calls[0]?.[1]?.headers).toMatchObject({
    Authorization: 'Bearer token',
    'X-Organization': 'client-b',
  });
  expect(signal.aborted).toBe(true);
  expect(queryClient.getQueryData(['private', 'client-a'])).toBeUndefined();
  expect(queryClient.getQueryData(organizationKeys.membership())).toEqual(membership);
  expect(useBuilderStore.getState().draft.name).toBe('');
  expect(sessionStorage.getItem('md.explore.question')).toBeNull();
  expect(sessionStorage.getItem('md.session.organization')).toBe('client-b');
  expect(studioHeaders()).toEqual({ Authorization: 'Bearer token', 'X-Organization': 'client-b' });
  fetch.mockResolvedValueOnce(Response.json({ data: [] }));
  await api.get('/api/v1/widgets');
  expect(fetch.mock.lastCall?.[1]?.headers).toMatchObject({ 'X-Organization': 'client-b' });
  fetch.mockResolvedValueOnce(new Response('file'));
  await getBlob('/api/v1/export');
  expect(fetch.mock.lastCall?.[1]?.headers).toMatchObject({ 'X-Organization': 'client-b' });
});

it('preserves the current workspace after a rejected selection', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(
    Response.json({ error: { code: 'resource.not_found' } }, { status: 404 }),
  );
  queryClient.setQueryData(['private'], 'still current');
  await expect(useSessionStore.getState().chooseOrganization('revoked')).rejects.toMatchObject({
    status: 404,
  });
  expect(queryClient.getQueryData(['private'])).toBe('still current');
  expect(useSessionStore.getState().organizationUlid).toBeNull();
  expect(useSessionStore.getState().token).toBe('token');
});

it('does not apply a late workspace response to a newer login', async () => {
  let resolve!: (response: Response) => void;
  vi.spyOn(globalThis, 'fetch').mockReturnValue(
    new Promise<Response>((yes) => {
      resolve = yes;
    }),
  );
  const pending = useSessionStore.getState().chooseOrganization('client-b');
  useSessionStore.getState().setSession({ ...user, ulid: 'another' }, 'another-token');
  resolve(Response.json({ data: membership }));
  await expect(pending).rejects.toMatchObject({ name: 'AbortError' });
  expect(studioHeaders()).toEqual({ Authorization: 'Bearer another-token' });
  expect(sessionStorage.getItem('md.session.organization')).toBeNull();
});

it('clears workspace scope when adopting an out-of-band identity', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockImplementation(async () => Response.json({ data: membership }));
  await useSessionStore.getState().chooseOrganization('client-b');
  await useSessionStore.getState().adoptToken('new-token');
  expect(fetch.mock.lastCall?.[1]?.headers).not.toHaveProperty('X-Organization');
  expect(useSessionStore.getState().organizationUlid).toBeNull();
});

it('refuses a selection if the server or proxy did not acknowledge its scope', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(
    Response.json({ data: { ...membership, organizations: [] } }),
  );
  await expect(useSessionStore.getState().chooseOrganization('client-b')).rejects.toMatchObject({
    code: 'auth.forbidden',
  });
  expect(useSessionStore.getState().organizationUlid).toBeNull();
});

it('does not discard current drafts when opening a category in the already selected workspace', async () => {
  vi.spyOn(globalThis, 'fetch').mockImplementation(async () => Response.json({ data: membership }));
  await useSessionStore.getState().chooseOrganization('client-b');
  useBuilderStore.getState().setName('Current draft');
  const signal = sessionSignal();
  await useSessionStore.getState().chooseOrganization('client-b');
  expect(signal.aborted).toBe(false);
  expect(useBuilderStore.getState().draft.name).toBe('Current draft');
});
