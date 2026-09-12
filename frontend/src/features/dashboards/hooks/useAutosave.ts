// Serial, session-bound persistence of the complete dashboard draft.
import { useQueryClient } from '@tanstack/react-query';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { debounce } from '@/lib/debounce';
import { sessionRevision } from '@/lib/session-lifecycle';
import { useSessionStore } from '@/features/auth/session-store';
import { dashboardsApi } from '../api';
import { useEditorStore } from '../editor-store';
import { dashboardKeys } from '../queries';
import type { Dashboard } from '../types';

// Survives hook unmount/remount: an old PATCH must finish before the next
// session writes to the same dashboard. Other dashboards remain independent.
const writes = new Map<string, Promise<boolean>>();
function enqueue(ulid: string, operation: () => Promise<boolean>): Promise<boolean> {
  const next = (writes.get(ulid) ?? Promise.resolve(true)).then(operation, operation);
  writes.set(ulid, next);
  const cleanup = () => {
    if (writes.get(ulid) === next) writes.delete(ulid);
  };
  void next.then(cleanup, cleanup);
  return next;
}

export interface AutosaveControls {
  /** Immediately enqueue a pending debounced write, for unmount only. */
  flush: () => void;
  cancel: () => void;
  /** Save/retry and wait until every current edit is acknowledged. */
  saveNow: () => Promise<boolean>;
  /** Restore the entry snapshot after earlier writes; keep editing on failure. */
  discard: () => Promise<boolean>;
}

export function useAutosave(dashboardUlid: string): AutosaveControls {
  const client = useQueryClient();
  // A mounted writer never adopts another authentication session.
  const [token] = useState(() => useSessionStore.getState().token);
  const [authRevision] = useState(sessionRevision);
  const current = useCallback(
    (session: number) => {
      const state = useEditorStore.getState();
      return (
        sessionRevision() === authRevision &&
        useSessionStore.getState().token === token &&
        state.dashboardUlid === dashboardUlid &&
        state.editSession === session &&
        state.draftLayout !== null
      );
    },
    [authRevision, dashboardUlid, token],
  );
  const cache = useCallback(
    (updated: Dashboard) => {
      client.setQueryData(dashboardKeys.draft(dashboardUlid), updated);
      void client.invalidateQueries({ queryKey: dashboardKeys.one(dashboardUlid), exact: true });
    },
    [client, dashboardUlid],
  );

  const save = useCallback(
    (session: number) =>
      enqueue(dashboardUlid, async () => {
        if (!current(session)) return false;
        const state = useEditorStore.getState();
        if (!state.dirty) return true;
        const revision = state.revision;
        const document = state.draftDoc();
        state.markSaving();
        try {
          const updated = await dashboardsApi.update(dashboardUlid, { layout: document });
          if (!current(session)) return false;
          useEditorStore.getState().markSaved(revision);
          cache(updated);
          return true;
        } catch {
          if (current(session)) useEditorStore.getState().markSaveFailed();
          return false;
        }
      }),
    [cache, current, dashboardUlid],
  );

  // Capture the session when scheduling, never when the timer eventually runs.
  const debounced = useMemo(
    () =>
      debounce((session: number) => {
        void save(session);
      }, 700),
    [save],
  );
  const draftLayout = useEditorStore((s) => s.draftLayout);
  const dirty = useEditorStore((s) => s.dirty);
  const saveError = useEditorStore((s) => s.saveError);
  const session = useEditorStore((s) => s.editSession);
  useEffect(() => {
    if (dirty && draftLayout !== null && !saveError) debounced(session);
    else debounced.cancel();
  }, [dirty, draftLayout, saveError, session, debounced]);

  // Normal navigation awaits saveNow; unmount still flushes a scheduled write.
  useEffect(() => () => debounced.flush(), [debounced]);

  const saveNow = useCallback(async () => {
    debounced.cancel();
    const session = useEditorStore.getState().editSession;
    do {
      if (!(await save(session))) return false;
      // Edits during an earlier request need another acknowledged write.
    } while (current(session) && useEditorStore.getState().dirty);
    return current(session);
  }, [current, debounced, save]);

  const discard = useCallback(async () => {
    debounced.cancel();
    const state = useEditorStore.getState();
    const session = state.editSession;
    const backup = state.editBackup;
    if (!current(session) || !backup) return false;
    return enqueue(dashboardUlid, async () => {
      if (!current(session)) return false;
      useEditorStore.getState().markSaving();
      try {
        const updated = await dashboardsApi.update(dashboardUlid, { layout: backup });
        if (!current(session)) return false;
        useEditorStore.getState().cancelEdit();
        cache(updated);
        return true;
      } catch {
        if (current(session)) useEditorStore.getState().markSaveFailed('restore');
        return false;
      }
    });
  }, [cache, current, dashboardUlid, debounced]);

  return { flush: debounced.flush, cancel: debounced.cancel, saveNow, discard };
}
