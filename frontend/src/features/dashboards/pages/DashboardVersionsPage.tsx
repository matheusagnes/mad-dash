// Version history: reverse-chronological list (badges: Atual pin, source
// icon, notes, author, relative time) + compare pane driven by ?compare=.
// The compare is computed CLIENT-SIDE: diffDashboard(previous snapshot,
// selected snapshot) + a ghost mini-canvas (layout-only cards at 0.55 scale,
// widget names, no data renders — v1 decision). Rollback asks with explicit
// copy ("creates a new version, nothing is deleted") and lands on the
// dashboard.
import { ArrowLeft, History, Loader2, Pin, Rocket, Undo2 } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router';
import { errorText } from '@/lib/error-text';
import { useCurrentRole } from '@/features/organizations/queries';
import { cn } from '@/lib/cn';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { ChangeList } from '../components/ChangeList';
import { diffDashboard, EMPTY_DOC, textTitle, type DashboardChange } from '../lib/diff';
import { GRID_COLS, GRID_ROW_HEIGHT, isTextItem, itemKey, normalizeDoc } from '../lib/layout';
import { relativeTime } from '../lib/time';
import {
  useDashboard,
  useDashboardVersion,
  useDashboardVersions,
  useRollbackVersion,
} from '../queries';
import type {
  DashboardVersionSnapshot,
  DashboardVersionSummary,
  LayoutSource,
  VersionWidgetMeta,
} from '../types';

const GHOST_SCALE = 0.55;

/**
 * Layout-only preview: positioned cards with widget names, zero data. Reads
 * either stored layout shape and flattens every tab into one canvas — a
 * version preview is a shape check, not a navigable dashboard.
 */
function GhostCanvas({ layout, widgets }: { layout: LayoutSource; widgets: VersionWidgetMeta[] }) {
  const names = new Map(widgets.map((w) => [w.ulid, w.name]));
  const rowH = GRID_ROW_HEIGHT * GHOST_SCALE;
  const items = normalizeDoc(layout).items;
  const maxY = items.reduce((m, c) => Math.max(m, c.y + c.h), 0);

  return (
    <div
      className="relative w-full overflow-hidden rounded-md border bg-[radial-gradient(hsl(var(--border))_1px,transparent_1px)] [background-size:12px_12px]"
      style={{ height: Math.max(maxY * rowH + 8, 64) }}
      data-testid="ghost-canvas"
    >
      {items.map((item) => (
        <div
          key={itemKey(item)}
          data-testid="ghost-card"
          className="absolute flex items-start overflow-hidden rounded border bg-card/80 px-1.5 py-1 shadow-sm"
          style={{
            left: `${(item.x / GRID_COLS) * 100}%`,
            width: `calc(${(item.w / GRID_COLS) * 100}% - 4px)`,
            top: item.y * rowH + 4,
            height: item.h * rowH - 8,
          }}
        >
          <span className="truncate text-[10px] font-medium text-muted-foreground">
            {isTextItem(item)
              ? textTitle(item)
              : (names.get(item.widget) ?? `${item.widget.slice(0, 8)}…`)}
          </span>
        </div>
      ))}
    </div>
  );
}

const SOURCE_ICONS = { publish: Rocket, rollback: Undo2, manual: History } as const;

function VersionRow({
  entry,
  selected,
  locale,
  onSelect,
  onRollback,
  canEdit,
}: {
  entry: DashboardVersionSummary;
  selected: boolean;
  locale: string;
  onSelect: () => void;
  onRollback: () => void;
  canEdit: boolean;
}) {
  const { t } = useTranslation('dash');
  const SourceIcon = SOURCE_ICONS[entry.source] ?? History;

  return (
    <div
      className={cn(
        'group rounded-lg border p-3 transition-colors',
        selected ? 'border-primary bg-accent' : 'hover:border-primary/50',
      )}
    >
      <button type="button" className="block w-full text-left" onClick={onSelect}>
        <span className="flex items-center gap-2">
          <span className="text-sm font-semibold">#{entry.version}</span>
          <SourceIcon
            className="h-3.5 w-3.5 text-muted-foreground"
            aria-label={t(`versionsPage.source.${entry.source}`)}
          />
          {entry.current && (
            <span className="flex items-center gap-1 rounded-full bg-primary px-1.5 py-px text-[10px] font-medium text-primary-foreground">
              <Pin className="h-2.5 w-2.5" aria-hidden="true" />
              {t('versionsPage.current')}
            </span>
          )}
          <span className="flex-1" />
          <span className="text-[10px] text-muted-foreground">
            {relativeTime(entry.createdAt, locale)}
          </span>
        </span>
        {entry.notes && (
          <p className="mt-1 truncate text-xs text-muted-foreground">{entry.notes}</p>
        )}
        {entry.createdBy?.name && (
          <p className="mt-0.5 text-[10px] text-muted-foreground">{entry.createdBy.name}</p>
        )}
      </button>
      {canEdit && !entry.current && (
        <Button
          variant="outline"
          size="sm"
          className="mt-2 h-7 text-xs"
          onClick={(e) => {
            e.stopPropagation();
            onRollback();
          }}
        >
          <Undo2 className="h-3 w-3" />
          {t('rollback')}
        </Button>
      )}
    </div>
  );
}

export function DashboardVersionsPage() {
  const { role } = useCurrentRole();
  const { ulid = '' } = useParams();
  const { t, i18n } = useTranslation('dash');
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const [rollbackTarget, setRollbackTarget] = useState<number | null>(null);

  const dashboardQuery = useDashboard(ulid);
  const canEdit =
    role !== null && role !== 'viewer' && dashboardQuery.data?.permissions?.canEdit !== false;
  const versionsQuery = useDashboardVersions(ulid);
  const rollbackMutation = useRollbackVersion(ulid);

  const versions = useMemo(
    () => [...(versionsQuery.data ?? [])].sort((a, b) => b.version - a.version),
    [versionsQuery.data],
  );

  const compareRaw = searchParams.get('compare');
  const compare = compareRaw !== null ? Number(compareRaw) : null;
  const selected = versions.find((v) => v.version === compare) ?? null;
  /** The version right below the selected one (what it gets compared against). */
  const previous = selected
    ? (versions
        .filter((v) => v.version < selected.version)
        .sort((a, b) => b.version - a.version)[0] ?? null)
    : null;

  const selectedSnapshot = useDashboardVersion(ulid, selected?.version ?? null);
  const previousSnapshot = useDashboardVersion(ulid, previous?.version ?? null);

  const changes: DashboardChange[] | null = useMemo(() => {
    if (!selected || !selectedSnapshot.data) return null;
    if (previous && !previousSnapshot.data) return null; // still loading
    const base: DashboardVersionSnapshot | null = previous ? (previousSnapshot.data ?? null) : null;
    return diffDashboard(base ? { layout: base.layout, filters: base.filters } : EMPTY_DOC, {
      layout: selectedSnapshot.data.layout,
      filters: selectedSnapshot.data.filters,
    });
  }, [selected, previous, selectedSnapshot.data, previousSnapshot.data]);

  const names = useMemo(() => {
    const map: Record<string, string> = {};
    for (const w of previousSnapshot.data?.widgets ?? []) map[w.ulid] = w.name;
    for (const w of selectedSnapshot.data?.widgets ?? []) map[w.ulid] = w.name;
    return map;
  }, [selectedSnapshot.data, previousSnapshot.data]);

  const select = (version: number) =>
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        next.set('compare', String(version));
        return next;
      },
      { replace: true },
    );

  const confirmRollback = () => {
    if (!canEdit || rollbackTarget === null) return;
    rollbackMutation.mutate(rollbackTarget, {
      onSuccess: () => {
        toast.success(t('versionsPage.rollbackSuccess', { version: rollbackTarget }));
        setRollbackTarget(null);
        void navigate(`/dashboards/${ulid}`);
      },
      onError: (error) => {
        setRollbackTarget(null);
        toast.error(errorText(error, t('versionsPage.rollbackError')));
      },
    });
  };

  return (
    <div className="mx-auto max-w-6xl">
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <Button asChild variant="ghost" size="sm">
          <Link to={`/dashboards/${ulid}`}>
            <ArrowLeft className="h-4 w-4" />
            {t('versionsPage.back')}
          </Link>
        </Button>
        <div className="min-w-0">
          <h1 className="truncate text-xl font-bold">
            {dashboardQuery.data?.name ?? ''}{' '}
            <span className="font-normal text-muted-foreground">— {t('versions')}</span>
          </h1>
        </div>
      </div>

      <div className="grid gap-4 lg:grid-cols-[320px_1fr]">
        {/* left: version list */}
        <div className="space-y-2">
          {versionsQuery.isPending &&
            Array.from({ length: 3 }, (_, i) => <Skeleton key={i} className="h-20" />)}
          {!versionsQuery.isPending && versions.length === 0 && (
            <EmptyState icon={History} title={t('versionsPage.empty')} />
          )}
          {versions.map((entry) => (
            <VersionRow
              key={entry.ulid}
              entry={entry}
              canEdit={canEdit}
              selected={entry.version === compare}
              locale={i18n.language}
              onSelect={() => select(entry.version)}
              onRollback={() => setRollbackTarget(entry.version)}
            />
          ))}
        </div>

        {/* right: compare pane */}
        <div className="min-w-0 rounded-lg border bg-card p-4">
          {!selected && (
            <p className="py-12 text-center text-sm text-muted-foreground">
              {t('versionsPage.compareHint')}
            </p>
          )}
          {selected && (
            <>
              <div className="mb-3 flex items-center gap-2">
                <h2 className="text-sm font-semibold">
                  {t('versionsPage.compareTitle', { version: selected.version })}
                </h2>
                <span className="text-xs text-muted-foreground">
                  {previous
                    ? t('versionsPage.comparePrev', { version: previous.version })
                    : t('versionsPage.compareFirst')}
                </span>
              </div>

              {changes === null ? (
                <div className="space-y-2">
                  <Skeleton className="h-4 w-2/3" />
                  <Skeleton className="h-4 w-1/2" />
                </div>
              ) : (
                <ChangeList changes={changes} names={names} />
              )}

              {selectedSnapshot.data && (
                <div className="mt-4">
                  <p className="mb-1.5 text-xs font-medium text-muted-foreground">
                    {t('versionsPage.ghostTitle')}
                  </p>
                  <GhostCanvas
                    layout={selectedSnapshot.data.layout}
                    widgets={selectedSnapshot.data.widgets}
                  />
                </div>
              )}
            </>
          )}
        </div>
      </div>

      <AlertDialog
        open={canEdit && rollbackTarget !== null}
        onOpenChange={(open) => {
          if (!open) setRollbackTarget(null);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('versionsPage.rollbackTitle', { version: rollbackTarget ?? 0 })}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t('versionsPage.rollbackDescription', { version: rollbackTarget ?? 0 })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={rollbackMutation.isPending}>
              {t('common:cancel')}
            </AlertDialogCancel>
            <AlertDialogAction onClick={confirmRollback} disabled={rollbackMutation.isPending}>
              {rollbackMutation.isPending && <Loader2 className="h-4 w-4 animate-spin" />}
              {t('versionsPage.rollbackConfirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
