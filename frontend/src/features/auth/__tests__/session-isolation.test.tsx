import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { queryClient } from '@/app/query-client';
import * as assistant from '@/features/assistant/api';
import { useChatStore } from '@/features/assistant/chat-store';
import { useEditorStore } from '@/features/dashboards/editor-store';
import { useModelStore } from '@/features/datasets/model-store';
import { useExploreStore } from '@/features/explore/store';
import { organizationKeys } from '@/features/organizations/queries';
import { useBuilderStore } from '@/features/widgets/builder-store';
import { pushSqlHistory, readSqlHistory } from '@/features/widgets/lib/sql-history';
import { api, getBlob } from '@/lib/http';
import { sessionSignal } from '@/lib/session-lifecycle';
import { useSessionStore } from '../session-store';

const first = { ulid: 'first', name: 'First', email: 'first@example.test' };
const second = { ulid: 'second', name: 'Second', email: 'second@example.test' };
const deferred = <T,>() => {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((yes) => {
    resolve = yes;
  });
  return { promise, resolve };
};
const me = (user = second) => Response.json({ data: { user, organizations: [] } });

beforeEach(() => {
  useSessionStore.getState().setSession(first, 'first-token');
});
afterEach(() => {
  vi.restoreAllMocks();
  useSessionStore.getState().clearSession();
});

it('clears caches, all authoring histories and tab scratch work on a principal change', () => {
  queryClient.setQueryData(['widgets', 'private-result'], { rows: [['First customer secret']] });
  queryClient.getMutationCache().build(queryClient, { mutationKey: ['private'] });
  useEditorStore.getState().enterEdit('private', []);
  useEditorStore.setState({
    filterValues: { customer: 'secret' },
    drillStack: [],
    fullscreenId: 'private',
  });
  const stamp = useEditorStore.getState().editSession;
  useBuilderStore.getState().setName('First analysis');
  useModelStore.setState({ name: 'First model', past: [useModelStore.getState().definition] });
  useExploreStore
    .getState()
    .setSource({ kind: 'table', dataSourceUlid: 'private', datasetUlid: null, table: 'clients' });
  useChatStore.getState().prefill('Private question');
  useChatStore.getState().setContext({ route: '/private' });
  for (const key of ['md.assistant.conversation', 'md.explore.question', 'md.explore.handoff'])
    sessionStorage.setItem(key, 'private');
  pushSqlHistory({ sql: "select 'private'", datasourceUlid: 'private', rowCount: 1 });
  localStorage.setItem('md.sqlHistory', 'legacy unowned history');
  const uiPreference = localStorage.getItem('md.ui');
  const signal = sessionSignal();

  useSessionStore.getState().setSession(second, 'second-token');

  expect(signal.aborted).toBe(true);
  expect(queryClient.getQueryCache().getAll()).toHaveLength(0);
  expect(queryClient.getMutationCache().getAll()).toHaveLength(0);
  expect(useEditorStore.getState()).toMatchObject({
    dashboardUlid: null,
    draftLayout: null,
    filterValues: {},
    fullscreenId: null,
  });
  expect(useEditorStore.getState().editSession).toBeGreaterThan(stamp);
  expect(useBuilderStore.getState()).toMatchObject({
    draft: { name: '' },
    past: [],
    future: [],
    hydrated: false,
  });
  expect(useModelStore.getState()).toMatchObject({ name: '', past: [], future: [] });
  expect(useExploreStore.getState()).toMatchObject({
    question: { source: { dataSourceUlid: null, datasetUlid: null, table: null }, steps: [] },
    past: [],
  });
  expect(useChatStore.getState()).toMatchObject({
    messages: [],
    context: null,
    prefillText: null,
    pendingApprovals: [],
  });
  expect(readSqlHistory()).toEqual([]);
  for (const key of ['md.assistant.conversation', 'md.explore.question', 'md.explore.handoff'])
    expect(sessionStorage.getItem(key)).toBeNull();
  expect(localStorage.getItem('md.sqlHistory')).toBeNull();
  expect(localStorage.getItem('md.ui')).toBe(uiPreference);
  expect(sessionStorage.getItem('md.session.token')).toBe('second-token');
});

it.each([200, 401, 419])(
  'rejects a late %s JSON body without restoring data or signing the new user out',
  async (status) => {
    const body = deferred<unknown>();
    const response = new Response(null, { status });
    vi.spyOn(response, 'json').mockReturnValue(body.promise);
    const fetch = vi.spyOn(globalThis, 'fetch').mockResolvedValue(response);
    const result = api.get('/api/v1/private').then(
      (value) => value,
      (error) => error,
    );
    await vi.waitFor(() => expect(response.json).toHaveBeenCalled());
    useSessionStore.getState().setSession(second, 'second-token');
    body.resolve(
      status === 200 ? { data: { secret: 'first' } } : { error: { code: 'auth.unauthenticated' } },
    );
    expect(await result).toMatchObject({ name: 'AbortError' });
    expect(useSessionStore.getState()).toMatchObject({
      user: second,
      token: 'second-token',
      phase: 'authed',
    });
    expect(fetch).toHaveBeenCalledOnce();
  },
);

it('refuses a completed old-session download even if the transport ignores cancellation', async () => {
  const body = deferred<Blob>();
  const response = new Response();
  vi.spyOn(response, 'blob').mockReturnValue(body.promise);
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(response);
  const result = getBlob('/api/v1/export').catch((error) => error);
  await vi.waitFor(() => expect(response.blob).toHaveBeenCalled());
  useSessionStore.getState().clearSession();
  body.resolve(new Blob(['private export']));
  expect(await result).toMatchObject({ name: 'AbortError' });
});

it('still signs out on a current-session authentication failure', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(
    Response.json({ error: { code: 'auth.unauthenticated' } }, { status: 401 }),
  );
  await expect(api.get('/api/v1/private')).rejects.toMatchObject({ status: 401 });
  expect(useSessionStore.getState()).toMatchObject({ user: null, token: null, phase: 'unauthed' });
});

it('does not let an old SSO resolution replace a newer login or clear its membership', async () => {
  const old = deferred<Response>();
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockReturnValueOnce(old.promise)
    .mockResolvedValue(me());
  const outdated = useSessionStore
    .getState()
    .adoptToken('old-sso')
    .catch((error) => error);
  await vi.waitFor(() => expect(fetch).toHaveBeenCalledOnce());
  await useSessionStore.getState().adoptToken('new-sso');
  old.resolve(me(first));
  await outdated;
  expect(useSessionStore.getState()).toMatchObject({
    user: second,
    token: 'new-sso',
    phase: 'authed',
  });
  expect(queryClient.getQueryData(organizationKeys.membership())).toMatchObject({ user: second });
});

it('does not resurrect a logged-out bootstrap, and deduplicates the next session independently', async () => {
  useSessionStore.setState({ phase: 'resolving', user: null });
  const old = deferred<Response>();
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockReturnValueOnce(old.promise)
    .mockResolvedValue(me());
  const boot = useSessionStore.getState().bootstrap();
  expect(useSessionStore.getState().bootstrap()).toBe(boot);
  useSessionStore.getState().clearSession();
  old.resolve(me(first));
  await boot;
  expect(useSessionStore.getState().phase).toBe('unauthed');
  useSessionStore.setState({ token: 'second-token', phase: 'resolving' });
  const next = useSessionStore.getState().bootstrap();
  expect(useSessionStore.getState().bootstrap()).toBe(next);
  await next;
  expect(useSessionStore.getState().user).toEqual(second);
  expect(fetch).toHaveBeenCalledTimes(2);
});

it('ignores an old chat event and its cleanup while the new user is streaming', async () => {
  const old = deferred<void>();
  const current = deferred<void>();
  vi.spyOn(assistant, 'openChatStream')
    .mockImplementationOnce(async function* () {
      await old.promise;
      yield { type: 'conversation', conversationId: 'private-old-chat' };
    })
    .mockImplementationOnce(async function* () {
      await current.promise;
      yield { type: 'text-delta', id: 'new', delta: 'Second answer' };
    });
  const oldTurn = useChatStore.getState().send('First question');
  useSessionStore.getState().setSession(second, 'second-token');
  const newTurn = useChatStore.getState().send('Second question');
  old.resolve();
  await oldTurn;
  expect(useChatStore.getState()).toMatchObject({
    streaming: true,
    conversationId: null,
    error: null,
  });
  expect(JSON.stringify(useChatStore.getState().messages)).not.toContain('First');
  expect(sessionStorage.getItem('md.assistant.conversation')).toBeNull();
  current.resolve();
  await newTurn;
  expect(JSON.stringify(useChatStore.getState().messages)).toContain('Second answer');
});

it('cannot repopulate the cache from a pending mutation after switching people', async () => {
  const response = deferred<Response>();
  vi.spyOn(globalThis, 'fetch').mockReturnValue(response.promise);
  const onSuccess = vi.fn((data) => queryClient.setQueryData(['private-draft'], data));
  const mutation = queryClient.getMutationCache().build(queryClient, {
    mutationFn: () => api.patch('/api/v1/dashboards/private', { name: 'First private draft' }),
    onSuccess,
  });
  const saved = mutation.execute(undefined).catch((error) => error);
  await vi.waitFor(() => expect(globalThis.fetch).toHaveBeenCalledOnce());
  useSessionStore.getState().setSession(second, 'second-token');
  response.resolve(Response.json({ data: { name: 'First private draft' } }));
  expect(await saved).toMatchObject({ name: 'AbortError' });
  expect(onSuccess).not.toHaveBeenCalled();
  expect(queryClient.getQueryData(['private-draft'])).toBeUndefined();
});

it('a late chat authentication response cannot sign out a newer session', async () => {
  const body = deferred<unknown>();
  const response = new Response(null, { status: 401 });
  vi.spyOn(response, 'json').mockReturnValue(body.promise);
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(response);
  const result = assistant
    .openChatStream({ message: 'old question' })
    .next()
    .catch((error) => error);
  await vi.waitFor(() => expect(response.json).toHaveBeenCalledOnce());
  useSessionStore.getState().setSession(second, 'second-token');
  body.resolve({ error: { code: 'auth.unauthenticated' } });
  expect(await result).toMatchObject({ name: 'AbortError' });
  expect(useSessionStore.getState()).toMatchObject({ user: second, phase: 'authed' });
});
