import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, renderHook } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useSessionStore } from '@/features/auth/session-store';
import { makeDashboard, layoutItem } from '../__tests__/fixtures';
import { dashboardsApi } from '../api';
import { useEditorStore } from '../editor-store';
import { dashboardKeys } from '../queries';
import type { Dashboard } from '../types';
import { useAutosave } from './useAutosave';

const initial = [layoutItem('first')];
const update = vi.spyOn(dashboardsApi, 'update');
let sequence = 0;
function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: Error) => void;
  const promise = new Promise<T>((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
}
function mount() {
  const ulid = `autosave-${++sequence}`;
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
  useEditorStore.getState().enterEdit(ulid, initial);
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const hook = renderHook(({ id }) => useAutosave(id), { wrapper, initialProps: { id: ulid } });
  return { ...hook, ulid, client };
}
const edit = (value = 'new') => act(() => useEditorStore.getState().addTextItem('text', value));
const tick = async (ms = 700) =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
beforeEach(() => {
  vi.useFakeTimers();
  update.mockReset();
  update.mockImplementation(async (ulid, payload) =>
    makeDashboard({ ulid, layout: payload.layout ?? [] }),
  );
});
afterEach(() => {
  act(() => useEditorStore.getState().exitEdit());
  vi.clearAllTimers();
  vi.useRealTimers();
});

describe('acknowledged dashboard persistence', () => {
  it('retains a failed draft and retries explicitly without requiring another edit', async () => {
    const { result } = mount();
    edit();
    const doc = useEditorStore.getState().draftDoc();
    update.mockRejectedValueOnce(new Error('offline'));
    let saved = true;
    await act(async () => {
      saved = await result.current.saveNow();
    });
    expect(saved).toBe(false);
    expect(useEditorStore.getState()).toMatchObject({
      dirty: true,
      saving: false,
      saveError: 'save',
    });
    expect(useEditorStore.getState().draftDoc()).toEqual(doc);
    await tick(5000);
    expect(update).toHaveBeenCalledOnce();
    await act(async () => {
      saved = await result.current.saveNow();
    });
    expect(saved).toBe(true);
    expect(useEditorStore.getState()).toMatchObject({
      dirty: false,
      saving: false,
      saveError: null,
    });
    expect(update).toHaveBeenLastCalledWith(expect.any(String), { layout: doc });
  });

  it('serializes requests and waits for edits made during a save', async () => {
    const { result } = mount();
    const first = deferred<Dashboard>();
    update.mockReturnValueOnce(first.promise);
    edit('first edit');
    const firstDoc = useEditorStore.getState().draftDoc();
    let saving!: Promise<boolean>;
    act(() => {
      saving = result.current.saveNow();
    });
    await tick(0);
    expect(update).toHaveBeenCalledOnce();
    edit('second edit');
    const finalDoc = useEditorStore.getState().draftDoc();
    await tick(1000);
    expect(update).toHaveBeenCalledOnce();
    await act(async () => {
      first.resolve(makeDashboard({ layout: firstDoc }));
      expect(await saving).toBe(true);
    });
    expect(update).toHaveBeenCalledTimes(2);
    expect(update).toHaveBeenLastCalledWith(expect.any(String), { layout: finalDoc });
    expect(useEditorStore.getState().dirty).toBe(false);
  });

  it('does not mark another dashboard or its cache saved when a response arrives late', async () => {
    const { result, rerender, ulid, client } = mount();
    const first = deferred<Dashboard>();
    update.mockReturnValueOnce(first.promise);
    edit();
    let saving!: Promise<boolean>;
    act(() => {
      saving = result.current.saveNow();
    });
    await tick(0);
    act(() => useEditorStore.getState().enterEdit('other', initial));
    rerender({ id: 'other' });
    edit('other edit');
    await act(async () => {
      first.resolve(makeDashboard({ ulid }));
      expect(await saving).toBe(false);
    });
    expect(useEditorStore.getState()).toMatchObject({
      dashboardUlid: 'other',
      dirty: true,
      lastSavedAt: null,
    });
    expect(client.getQueryData(dashboardKeys.draft(ulid))).toBeUndefined();
  });

  it('serializes a new editing session of the same dashboard behind the old write', async () => {
    const { result, ulid, unmount } = mount();
    const first = deferred<Dashboard>();
    update.mockReturnValueOnce(first.promise);
    edit('old session');
    let oldSave!: Promise<boolean>;
    act(() => {
      oldSave = result.current.saveNow();
    });
    await tick(0);
    unmount();
    const client = new QueryClient();
    act(() => useEditorStore.getState().enterEdit(ulid, initial));
    const next = renderHook(() => useAutosave(ulid), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    });
    edit('new session');
    const doc = useEditorStore.getState().draftDoc();
    let newSave!: Promise<boolean>;
    act(() => {
      newSave = next.result.current.saveNow();
    });
    await tick(0);
    expect(update).toHaveBeenCalledOnce();
    await act(async () => {
      first.resolve(makeDashboard({ ulid }));
      expect(await oldSave).toBe(false);
      expect(await newSave).toBe(true);
    });
    expect(update).toHaveBeenCalledTimes(2);
    expect(update).toHaveBeenLastCalledWith(ulid, { layout: doc });
    expect(useEditorStore.getState().dirty).toBe(false);
  });

  it('restores only after earlier writes and prevents queued edits from undoing discard', async () => {
    const { result } = mount();
    const first = deferred<Dashboard>();
    update.mockReturnValueOnce(first.promise);
    edit();
    await tick();
    expect(update).toHaveBeenCalledOnce();
    let discarded!: Promise<boolean>;
    act(() => {
      discarded = result.current.discard();
    });
    await tick(1000);
    expect(update).toHaveBeenCalledOnce();
    await act(async () => {
      first.resolve(makeDashboard());
      expect(await discarded).toBe(true);
    });
    await tick(2000);
    expect(update).toHaveBeenCalledTimes(2);
    expect(update).toHaveBeenLastCalledWith(expect.any(String), {
      layout: { tabs: [], items: initial },
    });
    expect(useEditorStore.getState()).toMatchObject({
      dirty: false,
      saving: false,
      editBackup: null,
    });
    expect(useEditorStore.getState().draftLayout).toEqual(initial);
  });

  it('keeps the backup and current draft when restore fails, then retries the restore', async () => {
    const { result } = mount();
    edit();
    await act(async () => {
      await result.current.saveNow();
    });
    const doc = useEditorStore.getState().draftDoc();
    update.mockRejectedValueOnce(new Error('offline'));
    await act(async () => {
      expect(await result.current.discard()).toBe(false);
    });
    expect(useEditorStore.getState().draftDoc()).toEqual(doc);
    expect(useEditorStore.getState()).toMatchObject({
      dirty: true,
      saveError: 'restore',
      editBackup: { tabs: [], items: initial },
    });
    await tick(2000);
    expect(update).toHaveBeenCalledTimes(2);
    await act(async () => {
      expect(await result.current.discard()).toBe(true);
    });
    expect(useEditorStore.getState().draftLayout).toEqual(initial);
    expect(useEditorStore.getState().saveError).toBeNull();
  });

  it('does not apply an old response or enqueue another write after authentication changes', async () => {
    const oldToken = useSessionStore.getState().token;
    useSessionStore.setState({ token: 'test-session-before' });
    const { result, ulid, client } = mount();
    const first = deferred<Dashboard>();
    update.mockReturnValueOnce(first.promise);
    edit();
    let saving!: Promise<boolean>;
    act(() => {
      saving = result.current.saveNow();
    });
    await tick(0);
    act(() => useSessionStore.setState({ token: 'test-session-after' }));
    await act(async () => {
      first.resolve(makeDashboard({ ulid }));
      expect(await saving).toBe(false);
    });
    await tick(2000);
    expect(update).toHaveBeenCalledOnce();
    expect(client.getQueryData(dashboardKeys.draft(ulid))).toBeUndefined();
    expect(useEditorStore.getState().dirty).toBe(true);
    act(() => {
      useEditorStore.getState().exitEdit();
      useSessionStore.setState({ token: oldToken });
    });
  });

  it('flushes a pending debounced save on unmount and skips clean drafts', async () => {
    const { result, unmount } = mount();
    await act(async () => {
      expect(await result.current.saveNow()).toBe(true);
    });
    expect(update).not.toHaveBeenCalled();
    edit();
    unmount();
    await tick(0);
    expect(update).toHaveBeenCalledOnce();
    expect(useEditorStore.getState().dirty).toBe(false);
  });
});
