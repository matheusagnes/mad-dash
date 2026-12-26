// Publish affordance of the editor toolbar: dirty count vs the published
// version ("N alterações não publicadas" with an expandable change list, or
// "Nunca publicado"), and the Publicar button opening the PublishModal.
// The diff runs against the PUBLISHED snapshot (GET …/versions/{v}) — the
// autosaved draft is the other side, so "saved" and "published" stay
// distinct concepts.
//
// The snapshot is a REQUEST, so "no changes" is only ever an answer once it
// resolved: an empty change list while the query is pending (or failed) is
// absence of evidence, and rendering the "nothing changed" copy there tells
// the user their unpublished work does not exist. Hence the explicit
// pending/unavailable/ready states below.
import { Check, ChevronDown, Loader2, Rocket } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useReach } from '@/features/organizations/queries';
import { useShortcutAction } from '@/features/shortcuts/useShortcuts';
import { Button } from '@/shared/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { diffDashboard, EMPTY_DOC, type ChangesState, type DashboardChange } from '../lib/diff';
import { useEditorStore } from '../editor-store';
import { useDashboardVersion, useWidgetsOf } from '../queries';
import { sourcesOf } from '../lib/layout';
import type { Dashboard, DashboardVersionSnapshot } from '../types';
import { ChangeList } from './ChangeList';
import { PublishModal } from './PublishModal';

interface Props {
  /** The DRAFT document (edit page). */
  dashboard: Dashboard;
  beforePublish: () => Promise<boolean>;
}

function namesFrom(
  snapshot: DashboardVersionSnapshot | undefined,
  library: Array<{ ulid: string; name: string }> | undefined,
): Record<string, string> {
  const names: Record<string, string> = {};
  for (const w of snapshot?.widgets ?? []) names[w.ulid] = w.name;
  for (const w of library ?? []) names[w.ulid] = w.name;
  return names;
}

export function PublishBar({ dashboard, beforePublish }: Props) {
  const { t } = useTranslation('dash');
  const { inside } = useReach();
  const [expanded, setExpanded] = useState(false);
  const [modalOpen, setModalOpen] = useState(false);

  const draftLayout = useEditorStore((s) => s.draftLayout);
  const draftTabs = useEditorStore((s) => s.draftTabs);
  const draftScenarios = useEditorStore((s) => s.draftScenarios);

  // The publish modal lives here, so the shortcut is claimed here too.
  useShortcutAction('publish', () => setModalOpen(true));

  const publishedVersion = dashboard.publishedVersion ?? null;
  const snapshotQuery = useDashboardVersion(dashboard.ulid, publishedVersion);

  const changes: DashboardChange[] = useMemo(() => {
    const draftDoc = {
      // Tabs come from the store too, or an in-editor draft would look like
      // it had deleted every tab it actually still has.
      layout:
        draftLayout === null
          ? dashboard.layout
          : { tabs: draftTabs, items: draftLayout, scenarios: draftScenarios },
      filters: dashboard.filters,
    };
    if (publishedVersion === null) return diffDashboard(EMPTY_DOC, draftDoc);
    if (!snapshotQuery.data) return [];
    // The published side may still be a LEGACY layout — diffDashboard
    // normalizes both, so either shape compares correctly.
    return diffDashboard(
      { layout: snapshotQuery.data.layout, filters: snapshotQuery.data.filters },
      draftDoc,
    );
  }, [
    draftLayout,
    draftTabs,
    draftScenarios,
    dashboard.layout,
    dashboard.filters,
    publishedVersion,
    snapshotQuery.data,
  ]);

  // Nothing published → the diff is the whole draft, always answerable.
  const state: ChangesState =
    publishedVersion === null || snapshotQuery.data
      ? 'ready'
      : snapshotQuery.isError
        ? 'unavailable'
        : 'pending';

  const libraryQuery = useWidgetsOf(
    [
      ...sourcesOf(dashboard.layout),
      ...sourcesOf(snapshotQuery.data?.layout),
      ...sourcesOf(draftLayout),
    ].map((item) => item.widget),
    expanded || modalOpen,
  );
  const names = namesFrom(snapshotQuery.data, libraryQuery.data);

  return (
    <div className="flex items-center gap-2">
      {publishedVersion === null && (
        <span className="text-xs text-muted-foreground">{t('publishBar.neverPublished')}</span>
      )}
      {state === 'pending' && (
        <span className="flex items-center gap-1 text-xs text-muted-foreground" role="status">
          <Loader2 className="h-3 w-3 animate-spin" aria-hidden="true" />
          {t('publishBar.diffPending')}
        </span>
      )}
      {state === 'unavailable' && (
        <span className="text-xs text-muted-foreground">{t('publishBar.diffUnavailable')}</span>
      )}
      {publishedVersion !== null && state === 'ready' && changes.length === 0 && (
        <span className="flex items-center gap-1 text-xs text-muted-foreground">
          <Check className="h-3 w-3 text-[var(--pos)]" aria-hidden="true" />
          {t('publishBar.upToDate', { version: publishedVersion })}
        </span>
      )}
      {publishedVersion !== null && state === 'ready' && changes.length > 0 && (
        <Popover open={expanded} onOpenChange={setExpanded}>
          <PopoverTrigger asChild>
            <button
              type="button"
              className="border-[var(--warn,orange)]/60 flex items-center gap-1 rounded-md border border-dashed px-2 py-1 text-xs font-medium text-muted-foreground hover:bg-secondary hover:text-foreground"
            >
              {t('publishBar.changes', { count: changes.length })}
              <ChevronDown className="h-3 w-3" aria-hidden="true" />
            </button>
          </PopoverTrigger>
          <PopoverContent align="end" className="max-h-72 w-80 overflow-y-auto">
            <ChangeList changes={changes} names={names} />
          </PopoverContent>
        </Popover>
      )}

      <Button onClick={() => setModalOpen(true)}>
        <Rocket className="h-4 w-4" />
        {t('publish')}
      </Button>

      <PublishModal
        open={modalOpen}
        onOpenChange={setModalOpen}
        dashboardUlid={dashboard.ulid}
        beforePublish={beforePublish}
        firstVersion={publishedVersion === null}
        changes={changes}
        changesState={state}
        names={names}
        template={dashboard.template && inside === null}
      />
    </div>
  );
}
