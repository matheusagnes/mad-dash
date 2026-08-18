import type { QueryClient } from '@tanstack/react-query';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useEditorStore } from '@/features/dashboards/editor-store';
import type { LayoutItem } from '@/features/dashboards/types';
import { toast } from '@/shared/ui/sonner';
import { syncDashboardEditor } from '../editor-sync';

vi.mock('@/shared/ui/sonner', () => ({
  toast: Object.assign(vi.fn(), { info: vi.fn(), success: vi.fn(), error: vi.fn() }),
}));

const DASH = '01JZ0000000000000000000001';
const layout: LayoutItem[] = [{ widget: 'w1', x: 0, y: 0, w: 6, h: 4 }];

/** QueryClient stand-in whose fetchQuery resolves to a fresh draft document. */
function fakeClient(draftLayout: LayoutItem[] = [{ widget: 'w1', x: 6, y: 0, w: 6, h: 4 }]) {
  const fetchQuery = vi.fn(() => Promise.resolve({ ulid: DASH, layout: draftLayout }));
  return { client: { fetchQuery } as unknown as QueryClient, fetchQuery };
}

beforeEach(() => {
  vi.clearAllMocks();
  useEditorStore.setState({
    dashboardUlid: null,
    draftLayout: null,
    editBackup: null,
    revision: 0,
    savedRevision: 0,
    dirty: false,
    saving: false,
  });
});

describe('syncDashboardEditor', () => {
  it('does nothing when no dashboard ulid could be resolved', () => {
    const { client, fetchQuery } = fakeClient();
    syncDashboardEditor(client, null);
    expect(fetchQuery).not.toHaveBeenCalled();
  });

  it('does nothing when the editor is not open on that dashboard', () => {
    useEditorStore.getState().enterEdit('OTHER', layout);
    const { client, fetchQuery } = fakeClient();
    syncDashboardEditor(client, DASH);
    expect(fetchQuery).not.toHaveBeenCalled();
    expect(toast.info).not.toHaveBeenCalled();
  });

  it('rebinds the draft silently when the editor is clean', async () => {
    useEditorStore.getState().enterEdit(DASH, layout);
    const { client, fetchQuery } = fakeClient();

    syncDashboardEditor(client, DASH);
    await vi.waitFor(() => expect(fetchQuery).toHaveBeenCalledTimes(1));
    await vi.waitFor(() => expect(useEditorStore.getState().draftLayout?.[0].x).toBe(6));
    expect(toast.info).not.toHaveBeenCalled();
  });

  it('never clobbers unsaved edits — it offers a reload instead', () => {
    useEditorStore.getState().enterEdit(DASH, layout);
    useEditorStore.getState().applyLayout([{ widget: 'w1', x: 3, y: 0, w: 6, h: 4 }]);
    expect(useEditorStore.getState().dirty).toBe(true);

    const { client, fetchQuery } = fakeClient();
    syncDashboardEditor(client, DASH);

    expect(fetchQuery).not.toHaveBeenCalled();
    expect(toast.info).toHaveBeenCalledTimes(1);
    expect(useEditorStore.getState().draftLayout?.[0].x).toBe(3);
  });

  it('the toast action performs the rebind on demand', async () => {
    useEditorStore.getState().enterEdit(DASH, layout);
    useEditorStore.getState().applyLayout([{ widget: 'w1', x: 3, y: 0, w: 6, h: 4 }]);

    const { client, fetchQuery } = fakeClient();
    syncDashboardEditor(client, DASH);

    const options = vi.mocked(toast.info).mock.calls[0][1] as unknown as {
      action: { onClick: () => void };
    };
    options.action.onClick();

    await vi.waitFor(() => expect(fetchQuery).toHaveBeenCalledTimes(1));
    await vi.waitFor(() => expect(useEditorStore.getState().draftLayout?.[0].x).toBe(6));
  });
});
