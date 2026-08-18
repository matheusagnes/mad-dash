/**
 * Dashboard-editor reconciliation after an assistant write.
 *
 * Invalidating the draft query is not enough while the editor is open: the
 * layout being dragged lives in `useEditorStore`, seeded once on enterEdit. If
 * the agent adds a widget to the very dashboard under edit we must decide
 * between two bad options, so we ask:
 *   - editor clean  → silently rebind the store to the fresh server draft;
 *   - editor dirty  → NEVER clobber the user's unsaved edits; a sonner toast
 *     with a "Recarregar" action lets them opt in.
 */
import type { QueryClient } from '@tanstack/react-query';
import i18n from '@/app/i18n';
import { dashboardsApi } from '@/features/dashboards/api';
import { useEditorStore } from '@/features/dashboards/editor-store';
import { dashboardKeys } from '@/features/dashboards/queries';
import { toast } from '@/shared/ui/sonner';

/** Refetches the draft document and re-seeds the editor from it. */
export async function rebindEditorDraft(
  queryClient: QueryClient,
  dashboardUlid: string,
): Promise<void> {
  try {
    const dashboard = await queryClient.fetchQuery({
      queryKey: dashboardKeys.draft(dashboardUlid),
      queryFn: () => dashboardsApi.get(dashboardUlid, 'draft'),
    });
    useEditorStore.getState().enterEdit(dashboard.ulid, dashboard.layout);
  } catch {
    // The invalidation already ran; a failed rebind just leaves the editor on
    // its current draft (the user can reload the page).
  }
}

/**
 * Called for every assistant tool result that touched a dashboard.
 * No-op unless the editor is currently bound to that same dashboard.
 */
export function syncDashboardEditor(queryClient: QueryClient, dashboardUlid: string | null): void {
  if (dashboardUlid === null) return;

  const editor = useEditorStore.getState();
  const editing = editor.dashboardUlid === dashboardUlid && editor.draftLayout !== null;
  if (!editing) return;

  if (editor.dirty || editor.saving) {
    toast.info(i18n.t('assistant:editor.staleTitle'), {
      description: i18n.t('assistant:editor.staleDescription'),
      action: {
        label: i18n.t('assistant:editor.reload'),
        onClick: () => void rebindEditorDraft(queryClient, dashboardUlid),
      },
    });
    return;
  }

  void rebindEditorDraft(queryClient, dashboardUlid);
}

/**
 * Same reconciliation, for writes that changed dashboard drafts WITHOUT
 * naming one — deleting a widget prunes it from every draft that referenced
 * it (WidgetWriter::delete). The open editor is the only one we can fix, and
 * it is the only one that matters: its in-memory layout would otherwise keep
 * the orphan item and fail the next autosave with layout.unknown_widget.
 */
export function syncOpenDashboardEditor(queryClient: QueryClient): void {
  syncDashboardEditor(queryClient, useEditorStore.getState().dashboardUlid);
}
