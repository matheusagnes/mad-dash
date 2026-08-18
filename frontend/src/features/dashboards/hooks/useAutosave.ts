// Debounced autosave of the draft layout (700ms, trailing edge). Every layout
// change re-arms the timer; unmount flushes the pending save so closing the
// editor never loses the last drag. The revision captured at save time makes
// a slow response safe against edits made while the PATCH was in flight.
import { useQueryClient } from '@tanstack/react-query';
import { useCallback, useEffect, useMemo } from 'react';
import { debounce } from '@/lib/debounce';
import { dashboardsApi } from '../api';
import { useEditorStore } from '../editor-store';
import { dashboardKeys } from '../queries';
import type { Dashboard } from '../types';

export interface AutosaveControls {
  /** Run a pending save immediately (no-op when nothing is pending). */
  flush: () => void;
  /** Drop a pending save (Discard must call this BEFORE persisting the backup). */
  cancel: () => void;
}

export function useAutosave(dashboardUlid: string): AutosaveControls {
  const queryClient = useQueryClient();

  const save = useCallback(async () => {
    const s = useEditorStore.getState();
    if (!s.dirty || s.draftLayout === null || s.dashboardUlid !== dashboardUlid) return;
    const revision = s.revision;
    s.markSaving();
    try {
      // The WHOLE document is persisted (tabs included) — the server replaces
      // `layout` wholesale, so a partial write would drop the tab bar.
      const updated = await dashboardsApi.update(dashboardUlid, { layout: s.draftDoc() });
      useEditorStore.getState().markSaved(revision);
      // PATCH edits the DRAFT; the resolved view document only tracks it
      // while the dashboard is unpublished, so invalidate (cheap) not set.
      queryClient.setQueryData<Dashboard>(dashboardKeys.draft(dashboardUlid), updated);
      void queryClient.invalidateQueries({
        queryKey: dashboardKeys.one(dashboardUlid),
        exact: true,
      });
    } catch {
      // Fail-safe: draft stays dirty; the next layout change retries.
      useEditorStore.getState().markSaveFailed();
    }
  }, [dashboardUlid, queryClient]);

  const debounced = useMemo(() => debounce(() => void save(), 700), [save]);

  const draftLayout = useEditorStore((s) => s.draftLayout);
  const dirty = useEditorStore((s) => s.dirty);

  useEffect(() => {
    if (dirty && draftLayout !== null) debounced();
  }, [dirty, draftLayout, debounced]);

  // Flush on unmount — the save reads the LATEST store state, so it persists
  // exactly what the user last saw (and no-ops when not dirty).
  useEffect(() => () => debounced.flush(), [debounced]);

  return debounced;
}
