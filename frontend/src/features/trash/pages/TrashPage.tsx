/**
 * /trash — everything the organization deleted, grouped by type.
 *
 * The page exists to make deletion reversible, so three things are load-bearing
 * in the layout: the retention countdown (a row says when it stops being
 * restorable), the IMPACT lines (what stayed broken while the object is gone,
 * and what will still need doing after a restore), and the fact that permanent
 * deletion is visually and mechanically separated — admin-only, and confirmed
 * by typing the object's name.
 *
 * Grouping happens client-side over the page the server returned, ordered by
 * deletion time. That keeps pagination honest (the server orders and counts;
 * the studio only presents) while still reading as "dashboards, then widgets,
 * then…" rather than one undifferentiated list.
 *
 * Every explanatory string comes from a machine key the API emitted
 * (`impact[].key`), never from the API's own prose — so the reader sees their
 * own language.
 */
import { useMemo, useRef, useState } from 'react';
import {
  BarChart3,
  BookA,
  Bell,
  CalendarClock,
  CalendarDays,
  Boxes,
  Cable,
  Code2,
  Folder,
  LayoutDashboard,
  Mail,
  MapPinned,
  PanelTop,
  RotateCcw,
  Send,
  Target,
  Trash2,
} from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { relativeTime } from '@/features/dashboards/lib/time';
import { useCurrentRole } from '@/features/organizations/queries';
import { debounce } from '@/lib/debounce';
import { ApiError } from '@/lib/http';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { EmptyState } from '@/shared/ui/empty-state';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { usePurgeFromTrash, useRestoreFromTrash, useTrash } from '../queries';
import {
  canRestoreType,
  TRASH_TYPES,
  trashItemHref,
  type TrashItem,
  type TrashNote,
  type TrashType,
} from '../types';

/**
 * Renders one machine key from the API. `count` is only forwarded when the
 * server sent one — passing it to a key with no plural forms would make
 * i18next look for a `_other` variant that does not exist.
 */
function noteText(t: (key: string, options?: Record<string, unknown>) => string, note: TrashNote) {
  return note.count === undefined
    ? t(`impact.${note.key}`)
    : t(`impact.${note.key}`, { count: note.count });
}

/** One icon per type, mirroring the sidebar's vocabulary. */
const TYPE_ICONS: Record<TrashType, LucideIcon> = {
  dashboard: LayoutDashboard,
  widget: BarChart3,
  dataset: Boxes,
  datasource: Cable,
  collection: Folder,
  snippet: Code2,
  term: BookA,
  goal: Target,
  letterhead: PanelTop,
  region: MapPinned,
  alert: Bell,
  subscription: Mail,
  channel: Send,
  timeline: CalendarClock,
  event: CalendarDays,
};

/** "Todos os tipos" is the absence of a filter, not a value. */
const ALL_TYPES = 'all';

export function TrashPage() {
  const { t, i18n } = useTranslation('trash');
  const { t: tCommon } = useTranslation('common');
  const { t: tErrors } = useTranslation('errors');
  const { t: tHelp } = useTranslation('help');
  const { isAdmin, role } = useCurrentRole();
  const navigate = useNavigate();

  const [type, setType] = useState<TrashType | null>(null);
  const [search, setSearch] = useState('');
  const [searchInput, setSearchInput] = useState('');
  const [page, setPage] = useState(1);
  const purgeButton = useRef<HTMLButtonElement>(null);
  const [applySearch] = useState(() =>
    debounce((value: string) => {
      setSearch(value);
      setPage(1);
    }, 300),
  );

  const [pendingPurge, setPendingPurge] = useState<TrashItem | null>(null);
  const [confirmation, setConfirmation] = useState('');

  const query = useTrash({ type, search, page });
  const restore = useRestoreFromTrash();
  const purge = usePurgeFromTrash();

  const groups = useMemo(() => {
    const items = query.data?.items ?? [];
    return TRASH_TYPES.map((groupType) => ({
      type: groupType,
      items: items.filter((item) => item.type === groupType),
    })).filter((group) => group.items.length > 0);
  }, [query.data]);

  const retentionDays = query.data?.meta.retentionDays ?? 30;
  const total = query.data?.meta.total ?? 0;
  const perPage = query.data?.meta.perPage ?? 25;
  const lastPage = Math.max(1, Math.ceil(total / perPage));

  const label = (item: TrashItem) => item.name ?? t('unnamed');

  const handleRestore = (item: TrashItem) => {
    restore.mutate(
      { type: item.type, ulid: item.ulid },
      {
        onSuccess: (result) => {
          const href = trashItemHref(result.type, result.ulid);
          const notes = result.notes.map((note) => noteText(t, note)).join(' ');

          toast.success(t('restored.title', { name: result.name ?? t('unnamed') }), {
            description: notes === '' ? undefined : notes,
            ...(href === null
              ? {}
              : {
                  action: {
                    label: t('restored.open'),
                    onClick: () => void navigate(href),
                  },
                }),
          });
        },
        onError: (error) =>
          toast.error(
            error instanceof ApiError
              ? tErrors(error.code, { defaultValue: tErrors('http.unexpected') })
              : tErrors('http.unexpected'),
          ),
      },
    );
  };

  const handlePurge = () => {
    if (pendingPurge === null) return;
    const item = pendingPurge;

    purge.mutate(
      { type: item.type, ulid: item.ulid },
      {
        onSuccess: () => {
          setPendingPurge(null);
          setConfirmation('');
          toast.success(t('purged', { name: label(item) }));
        },
        onError: (error) =>
          toast.error(
            error instanceof ApiError
              ? tErrors(error.code, { defaultValue: tErrors('http.unexpected') })
              : tErrors('http.unexpected'),
          ),
      },
    );
  };

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6">
      <header className="flex flex-col gap-1">
        <h1 className="text-xl font-semibold text-foreground">{t('title')}</h1>
        <p className="text-sm text-muted-foreground">{t('subtitle', { days: retentionDays })}</p>
      </header>

      <div className="flex flex-wrap items-center gap-3">
        <Select
          value={type ?? ALL_TYPES}
          onValueChange={(next) => {
            setType(next === ALL_TYPES ? null : (next as TrashType));
            setPage(1);
          }}
        >
          <SelectTrigger className="h-9 w-52" aria-label={t('filters.type')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL_TYPES}>{t('filters.allTypes')}</SelectItem>
            {TRASH_TYPES.map((option) => (
              <SelectItem key={option} value={option}>
                {t(`types.${option}`)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>

        <Input
          value={searchInput}
          onChange={(event) => {
            setSearchInput(event.target.value);
            applySearch(event.target.value);
          }}
          placeholder={tCommon('search')}
          aria-label={t('filters.search')}
          className="max-w-xs"
        />
      </div>

      {query.isPending && (
        <div className="flex flex-col gap-3" aria-hidden>
          <Skeleton className="h-16 w-full" />
          <Skeleton className="h-16 w-full" />
          <Skeleton className="h-16 w-full" />
        </div>
      )}

      {query.isError && (
        <div className="flex flex-col items-start gap-3 rounded-lg border border-border p-6">
          <p role="alert" className="text-sm font-medium text-destructive">
            {query.error instanceof ApiError
              ? tErrors(query.error.code, { defaultValue: tErrors('http.unexpected') })
              : tErrors('http.unexpected')}
          </p>
          <Button variant="outline" size="sm" onClick={() => void query.refetch()}>
            {tCommon('retry')}
          </Button>
        </div>
      )}

      {query.isSuccess && groups.length === 0 && (
        <EmptyState
          icon={Trash2}
          title={search === '' && type === null ? t('empty.title') : t('empty.noResults')}
          description={
            search === '' && type === null
              ? t('empty.description')
              : // A filtered trash that shows nothing is not the same as an
                // empty trash — say which one it is, and offer the way back.
                tHelp('empty.trash.noResultsDescription')
          }
          action={
            search === '' && type === null ? undefined : (
              <Button
                variant="outline"
                onClick={() => {
                  setSearchInput('');
                  setSearch('');
                  setType(null);
                }}
              >
                {tHelp('empty.clearFilters')}
              </Button>
            )
          }
        />
      )}

      {groups.map((group) => {
        const Icon = TYPE_ICONS[group.type];

        return (
          <section key={group.type} className="flex flex-col gap-2">
            <h2 className="flex items-center gap-2 text-sm font-medium text-foreground">
              <Icon aria-hidden className="h-4 w-4 text-muted-foreground" />
              {t(`types.${group.type}`)}
              <Badge variant="secondary">{group.items.length}</Badge>
            </h2>

            <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
              {group.items.map((item) => (
                <li
                  key={`${item.type}-${item.ulid}`}
                  className="flex flex-wrap items-start justify-between gap-3 px-4 py-3"
                >
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-sm font-medium text-foreground">{label(item)}</p>
                    <p className="text-xs text-muted-foreground">
                      {item.deletedBy === null
                        ? t('deletedUnknown', { when: relativeTime(item.deletedAt, i18n.language) })
                        : t('deletedBy', {
                            name: item.deletedBy.name,
                            when: relativeTime(item.deletedAt, i18n.language),
                          })}
                    </p>
                    {item.expiresAt !== null && (
                      <p className="text-xs text-muted-foreground">
                        {t('expires', { when: relativeTime(item.expiresAt, i18n.language) })}
                      </p>
                    )}
                    {item.impact.map((note) => (
                      <p key={note.key} className="mt-1 text-xs text-amber-600 dark:text-amber-400">
                        {noteText(t, note)}
                      </p>
                    ))}
                  </div>

                  <div className="flex shrink-0 items-center gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      // Restoring needs the role that deleting needed, so a
                      // member who cannot is told why instead of meeting a 403.
                      disabled={restore.isPending || !canRestoreType(item.type, role)}
                      title={
                        canRestoreType(item.type, role) ? undefined : t('actions.restoreForbidden')
                      }
                      onClick={() => handleRestore(item)}
                    >
                      <RotateCcw aria-hidden className="h-4 w-4" />
                      {t('actions.restore')}
                    </Button>
                    {isAdmin && (
                      <Button
                        variant="ghost"
                        size="icon"
                        className="h-8 w-8 text-muted-foreground hover:text-destructive"
                        aria-label={t('actions.purge', { name: label(item) })}
                        onClick={() => {
                          setPendingPurge(item);
                          setConfirmation('');
                        }}
                      >
                        <Trash2 aria-hidden className="h-4 w-4" />
                      </Button>
                    )}
                  </div>
                </li>
              ))}
            </ul>
          </section>
        );
      })}

      {lastPage > 1 && (
        <div className="flex items-center justify-between">
          <Button
            variant="outline"
            size="sm"
            disabled={page <= 1}
            onClick={() => setPage((current) => Math.max(1, current - 1))}
          >
            {t('pagination.previous')}
          </Button>
          <span className="text-xs text-muted-foreground">
            {t('pageOf', { page, pages: lastPage })}
          </span>
          <Button
            variant="outline"
            size="sm"
            disabled={page >= lastPage}
            onClick={() => setPage((current) => current + 1)}
          >
            {t('pagination.next')}
          </Button>
        </div>
      )}

      {/*
        Permanent deletion is the one action in the product with no undo, and
        it can cascade — so it is a TYPED confirmation, not a second click.
      */}
      <Dialog
        open={pendingPurge !== null}
        onOpenChange={(open) => {
          if (!open) {
            setPendingPurge(null);
            setConfirmation('');
          }
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('purge.title')}</DialogTitle>
            <DialogDescription>
              {pendingPurge?.type === 'datasource'
                ? t('purge.cascade', { name: pendingPurge ? label(pendingPurge) : '' })
                : t('purge.description', { name: pendingPurge ? label(pendingPurge) : '' })}
            </DialogDescription>
          </DialogHeader>

          <label className="flex flex-col gap-1.5 text-sm">
            <span className="text-muted-foreground">
              {t('purge.confirmLabel', { name: pendingPurge ? label(pendingPurge) : '' })}
            </span>
            <Input
              value={confirmation}
              autoComplete="off"
              onChange={(event) => setConfirmation(event.target.value)}
              onKeyDown={(event) => {
                // It only goes to the button: one more, on it, is what deletes.
                if (event.key !== 'Enter') return;
                event.preventDefault();
                purgeButton.current?.focus();
              }}
            />
          </label>

          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => {
                setPendingPurge(null);
                setConfirmation('');
              }}
            >
              {tCommon('cancel')}
            </Button>
            <Button
              ref={purgeButton}
              variant="destructive"
              disabled={
                purge.isPending ||
                pendingPurge === null ||
                confirmation.trim() !== label(pendingPurge)
              }
              onClick={handlePurge}
            >
              {t('purge.action')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <p className="text-xs text-muted-foreground">
        {t('footnote', { days: retentionDays })}{' '}
        <Link to="/settings" className="underline">
          {t('footnoteLink')}
        </Link>
      </p>
    </div>
  );
}
