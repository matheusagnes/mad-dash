/**
 * /timelines — manage timelines and their events.
 *
 * The screen is a list of timelines, each expandable into its events, because
 * that is the shape of the object: a timeline is a label and the events are
 * the content. Everything a user does here is one click from the row —
 * add an event, import a CSV, archive, delete — so the page never needs a
 * second navigation level.
 *
 * ARCHIVED vs DELETED is the one distinction the copy has to teach: archiving
 * keeps the history and stops drawing it, deleting sends the timeline (with
 * its events) to the trash. Both are reversible; only one is a decision about
 * charts.
 */
import { useMemo, useState } from 'react';
import {
  CalendarClock,
  ChevronDown,
  ChevronRight,
  Pencil,
  Plus,
  Share2,
  Trash2,
  Upload,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useCurrentRole } from '@/features/organizations/queries';
import { cn } from '@/lib/cn';
import { EventNumberText } from '@/shared/blocks/EventNumberText';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { CsvImportDialog } from '../components/CsvImportDialog';
import { EventFormDialog } from '../components/EventFormDialog';
import { ShareTimelineDialog } from '../components/ShareTimelineDialog';
import { TimelineFormDialog } from '../components/TimelineFormDialog';
import { TimelineGlyph } from '../components/TimelineGlyph';
import {
  useCreateEvent,
  useCreateTimeline,
  useDeleteEvent,
  useDeleteTimeline,
  useImportEvents,
  useTimelineEvents,
  useTimelines,
  useUpdateEvent,
  useUpdateTimeline,
} from '../queries';
import type { EventPayload, ImportResult, Timeline, TimelineEvent } from '../types';

const EDITOR_ROLES = ['editor', 'admin', 'owner'];

export function TimelinesPage() {
  const { t, i18n } = useTranslation('timelines');
  const { t: tHelp } = useTranslation('help');
  const { t: tOnboarding } = useTranslation('onboarding');
  const { role } = useCurrentRole();
  const canEdit = EDITOR_ROLES.includes(role ?? '');

  const [search, setSearch] = useState('');
  const [showArchived, setShowArchived] = useState(false);
  const [expanded, setExpanded] = useState<string | null>(null);

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Timeline | undefined>(undefined);
  const [eventOpen, setEventOpen] = useState(false);
  const [editingEvent, setEditingEvent] = useState<TimelineEvent | undefined>(undefined);
  const [eventTimeline, setEventTimeline] = useState<string | undefined>(undefined);
  const [sharing, setSharing] = useState<Timeline | null>(null);
  const [importFor, setImportFor] = useState<Timeline | null>(null);
  const [importResult, setImportResult] = useState<ImportResult | null>(null);

  const list = useTimelines({ search: search || undefined, archived: showArchived || undefined });
  const timelines = list.data?.items ?? [];

  const createTimeline = useCreateTimeline();
  const updateTimeline = useUpdateTimeline();
  const deleteTimeline = useDeleteTimeline();
  const createEvent = useCreateEvent();
  const updateEvent = useUpdateEvent();
  const deleteEvent = useDeleteEvent();
  const importEvents = useImportEvents();

  const submitTimeline = (payload: Parameters<typeof createTimeline.mutate>[0]) => {
    if (editing) {
      updateTimeline.mutate(
        { ulid: editing.ulid, payload },
        {
          onSuccess: () => {
            setFormOpen(false);
            toast.success(t('toast.saved'));
          },
        },
      );
      return;
    }
    createTimeline.mutate(payload, {
      onSuccess: () => {
        setFormOpen(false);
        toast.success(t('toast.created'));
      },
    });
  };

  const submitEvent = (timeline: string, payload: EventPayload) => {
    if (editingEvent) {
      updateEvent.mutate(
        { ulid: editingEvent.ulid, payload },
        {
          onSuccess: () => {
            setEventOpen(false);
            toast.success(t('toast.eventSaved'));
          },
        },
      );
      return;
    }
    createEvent.mutate(
      { timeline, payload },
      {
        onSuccess: () => {
          setEventOpen(false);
          toast.success(t('toast.eventCreated'));
        },
      },
    );
  };

  return (
    <div className="flex flex-col gap-5 p-6">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold">{t('title')}</h1>
          <p className="mt-1 max-w-2xl text-sm text-muted-foreground">{t('subtitle')}</p>
        </div>
        {canEdit && (
          <Button
            onClick={() => {
              setEditing(undefined);
              setFormOpen(true);
            }}
          >
            <Plus className="mr-1.5 h-4 w-4" />
            {t('actions.newTimeline')}
          </Button>
        )}
      </header>

      <div className="flex flex-wrap items-center gap-2">
        <Input
          value={search}
          className="max-w-xs"
          placeholder={t('filters.search')}
          onChange={(e) => setSearch(e.target.value)}
        />
        <Button
          variant={showArchived ? 'secondary' : 'ghost'}
          size="sm"
          onClick={() => setShowArchived((v) => !v)}
        >
          {t('filters.showArchived')}
        </Button>
      </div>

      {list.isPending && (
        <div className="flex flex-col gap-2" aria-live="polite">
          <Skeleton className="h-14 w-full" />
          <Skeleton className="h-14 w-full" />
        </div>
      )}

      {list.isError && (
        <div className="flex flex-col items-center gap-2 py-8 text-center">
          <p className="text-sm text-muted-foreground">{t('error')}</p>
          <Button variant="outline" size="sm" onClick={() => void list.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}

      {list.data && timelines.length === 0 && (
        <EmptyState
          icon={CalendarClock}
          title={search === '' ? t('empty.title') : t('empty.noResults')}
          description={search === '' ? t('empty.description') : undefined}
          hint={search === '' ? t('empty.hint') : undefined}
          action={
            canEdit && search === '' ? (
              <Button
                onClick={() => {
                  setEditing(undefined);
                  setFormOpen(true);
                }}
              >
                {t('actions.newTimeline')}
              </Button>
            ) : undefined
          }
          secondaryAction={
            // A search that matched nothing is a dead end without a way back;
            // an empty workspace gets the "what is this for" tour instead.
            search === '' ? (
              canEdit && (
                <Button variant="ghost" asChild>
                  <Link to="/getting-started">{tOnboarding('nav')}</Link>
                </Button>
              )
            ) : (
              <Button variant="ghost" onClick={() => setSearch('')}>
                {tHelp('empty.clearSearch')}
              </Button>
            )
          }
        />
      )}

      <div className="flex flex-col gap-2">
        {timelines.map((timeline) => (
          <TimelineRow
            key={timeline.ulid}
            timeline={timeline}
            canEdit={canEdit}
            locale={i18n.language}
            expanded={expanded === timeline.ulid}
            onToggle={() => setExpanded((c) => (c === timeline.ulid ? null : timeline.ulid))}
            onEdit={() => {
              setEditing(timeline);
              setFormOpen(true);
            }}
            onArchive={() =>
              updateTimeline.mutate(
                { ulid: timeline.ulid, payload: { archived: !timeline.archived } },
                { onSuccess: () => toast.success(t('toast.saved')) },
              )
            }
            onDelete={() =>
              deleteTimeline.mutate(timeline.ulid, {
                onSuccess: () => toast.success(t('toast.deleted', { name: timeline.name })),
              })
            }
            onAddEvent={() => {
              setEditingEvent(undefined);
              setEventTimeline(timeline.ulid);
              setEventOpen(true);
            }}
            onEditEvent={(event) => {
              setEditingEvent(event);
              setEventTimeline(timeline.ulid);
              setEventOpen(true);
            }}
            onDeleteEvent={(event) =>
              deleteEvent.mutate(event.ulid, {
                onSuccess: () => toast.success(t('toast.eventDeleted')),
              })
            }
            onImport={() => {
              setImportResult(null);
              setImportFor(timeline);
            }}
            onShare={() => setSharing(timeline)}
          />
        ))}
      </div>

      {sharing && <ShareTimelineDialog timeline={sharing} onClose={() => setSharing(null)} />}

      <TimelineFormDialog
        open={formOpen}
        timeline={editing}
        pending={createTimeline.isPending || updateTimeline.isPending}
        onOpenChange={setFormOpen}
        onSubmit={submitTimeline}
      />

      <EventFormDialog
        open={eventOpen}
        event={editingEvent}
        timelines={timelines}
        timelineUlid={eventTimeline}
        pending={createEvent.isPending || updateEvent.isPending}
        onOpenChange={setEventOpen}
        onSubmit={submitEvent}
        onCreateTimeline={() => {
          setEventOpen(false);
          setEditing(undefined);
          setFormOpen(true);
        }}
      />

      <CsvImportDialog
        open={importFor !== null}
        timelineName={importFor?.name ?? ''}
        pending={importEvents.isPending}
        result={importResult}
        onOpenChange={(open) => {
          if (!open) {
            setImportFor(null);
            setImportResult(null);
          }
        }}
        onSubmit={(csv) => {
          if (!importFor) return;
          importEvents.mutate(
            { timeline: importFor.ulid, csv },
            { onSuccess: (result) => setImportResult(result) },
          );
        }}
      />
    </div>
  );
}

function TimelineRow({
  timeline,
  canEdit,
  locale,
  expanded,
  onToggle,
  onEdit,
  onArchive,
  onDelete,
  onAddEvent,
  onEditEvent,
  onDeleteEvent,
  onImport,
  onShare,
}: {
  timeline: Timeline;
  canEdit: boolean;
  locale: string;
  expanded: boolean;
  onToggle: () => void;
  onEdit: () => void;
  onArchive: () => void;
  onDelete: () => void;
  onAddEvent: () => void;
  onEditEvent: (event: TimelineEvent) => void;
  onDeleteEvent: (event: TimelineEvent) => void;
  onImport: () => void;
  onShare: () => void;
}) {
  const { t } = useTranslation('timelines');
  // The events of a timeline are only fetched once its row is opened — a page
  // of twenty timelines must not be twenty event queries on load.
  const events = useTimelineEvents(timeline.ulid, expanded);

  const formatter = useMemo(
    () => new Intl.DateTimeFormat(locale, { day: '2-digit', month: 'short', year: 'numeric' }),
    [locale],
  );

  return (
    <section className={cn('rounded-lg border bg-card', timeline.archived && 'opacity-60')}>
      {/* flex-wrap, not a fixed row: the five actions are ~300px of buttons
          and the row also has to hold a name. Below the card width they take
          a line of their own instead of pushing the name off the screen. */}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 p-3">
        <button
          type="button"
          className="grid h-6 w-6 place-items-center rounded text-muted-foreground hover:bg-secondary"
          aria-expanded={expanded}
          aria-label={t('actions.toggleEvents')}
          onClick={onToggle}
        >
          {expanded ? <ChevronDown className="h-4 w-4" /> : <ChevronRight className="h-4 w-4" />}
        </button>

        <TimelineGlyph icon={timeline.icon} color={timeline.color} className="h-4 w-4 shrink-0" />

        <div className="min-w-0 flex-1 basis-40">
          <div className="flex flex-wrap items-center gap-2">
            <span className="min-w-0 truncate text-sm font-medium">{timeline.name}</span>
            {timeline.archived && <Badge variant="secondary">{t('badges.archived')}</Badge>}
            {timeline.scope === 'dashboard' && timeline.dashboard && (
              <Badge variant="outline">
                {t('badges.dashboard', { name: timeline.dashboard.name })}
              </Badge>
            )}
            {timeline.scope === 'dataset' && timeline.dataset && (
              <Badge variant="outline">
                {t('badges.dataset', { name: timeline.dataset.name })}
              </Badge>
            )}
          </div>
          {timeline.description && (
            <p className="truncate text-xs text-muted-foreground">{timeline.description}</p>
          )}
        </div>

        <span className="shrink-0 text-xs text-muted-foreground">
          {t('eventsCount', { count: timeline.eventsCount ?? 0 })}
        </span>

        {canEdit && (
          <div className="flex max-w-full flex-wrap items-center gap-1">
            <Button variant="ghost" size="sm" onClick={onAddEvent}>
              <Plus className="mr-1 h-3.5 w-3.5" />
              {t('actions.addEvent')}
            </Button>
            <Button
              variant="ghost"
              size="icon"
              title={t('actions.import')}
              aria-label={t('actions.import')}
              onClick={onImport}
            >
              <Upload className="h-3.5 w-3.5" />
            </Button>
            {/* An archived one opens nothing outside. */}
            {!timeline.archived && (
              <Button
                variant="ghost"
                size="icon"
                title={t('actions.share')}
                aria-label={t('actions.share')}
                onClick={onShare}
              >
                <Share2 className="h-3.5 w-3.5" />
              </Button>
            )}
            <Button
              variant="ghost"
              size="icon"
              title={t('actions.edit')}
              aria-label={t('actions.edit')}
              onClick={onEdit}
            >
              <Pencil className="h-3.5 w-3.5" />
            </Button>
            <Button variant="ghost" size="sm" onClick={onArchive}>
              {timeline.archived ? t('actions.unarchive') : t('actions.archive')}
            </Button>
            <Button
              variant="ghost"
              size="icon"
              title={t('actions.delete')}
              aria-label={t('actions.delete')}
              onClick={onDelete}
            >
              <Trash2 className="h-3.5 w-3.5" />
            </Button>
          </div>
        )}
      </div>

      {expanded && (
        <div className="border-t px-3 py-2">
          {events.isPending && <Skeleton className="h-8 w-full" />}
          {events.data && events.data.items.length === 0 && (
            <p className="py-3 text-center text-xs text-muted-foreground">{t('empty.noEvents')}</p>
          )}
          <ul className="flex flex-col">
            {(events.data?.items ?? []).map((event) => (
              <li
                key={event.ulid}
                className="flex flex-wrap items-center gap-x-3 border-b border-border/60 py-1.5 last:border-0"
              >
                <span className="w-28 shrink-0 text-xs tabular-nums text-muted-foreground">
                  {formatter.format(
                    new Date(event.at.length === 10 ? `${event.at}T00:00:00` : event.at),
                  )}
                </span>
                <span className="wrap-anywhere min-w-0 flex-1 text-sm sm:truncate">
                  {event.title}
                </span>
                {event.number && (
                  <span
                    className="pl-31 order-last w-full truncate text-xs text-muted-foreground sm:order-none sm:w-auto sm:max-w-64"
                    title={event.number.filters.join(' · ') || undefined}
                  >
                    <EventNumberText number={event.number} />
                  </span>
                )}
                {event.description && (
                  <span className="hidden min-w-0 flex-1 truncate text-xs text-muted-foreground sm:block">
                    {event.description}
                  </span>
                )}
                {canEdit && (
                  <span className="flex shrink-0 items-center gap-1">
                    <Button
                      variant="ghost"
                      size="icon"
                      title={t('actions.edit')}
                      aria-label={t('actions.edit')}
                      onClick={() => onEditEvent(event)}
                    >
                      <Pencil className="h-3 w-3" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      title={t('actions.deleteEvent')}
                      aria-label={t('actions.deleteEvent')}
                      onClick={() => onDeleteEvent(event)}
                    >
                      <Trash2 className="h-3 w-3" />
                    </Button>
                  </span>
                )}
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  );
}
