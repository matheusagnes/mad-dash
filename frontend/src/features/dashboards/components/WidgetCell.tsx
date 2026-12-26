// Grid cell for one widget: fetches the deterministic server render
// (GET /widgets/{ulid}/render — fresh SQL on the server) via TanStack Query
// and draws it with the shared BlockRenderer. The render query key embeds the
// RESOLVED filter params for THIS widget, so a dashboard filter change only
// refetches the cells whose params actually changed. View mode: floating
// hover toolbar (refresh / expand). Edit mode: ✕ in the corner + grip (drag
// through the body, react-grid-layout). Skeleton while loading; error with
// retry.
import { ReaderInfo } from '@/shared/layout/ReaderInfo';
import {
  CalendarPlus,
  Move,
  Clock3,
  Compass,
  GripVertical,
  Image as ImageIcon,
  Layers2,
  Maximize2,
  MessageSquare,
  MoreVertical,
  Pencil,
  RefreshCw,
  Sparkles,
  X,
  MousePointer2,
} from 'lucide-react';
import { useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { useUiStore } from '@/app/ui-store';
import { useChatStore } from '@/features/assistant/chat-store';
import { CommentMark } from '@/features/comments/components/CommentMark';
import { download, useMayDownload } from '@/features/downloads/api';
import { useReach } from '@/features/organizations/queries';
import { cn } from '@/lib/cn';
import { errorText } from '@/lib/error-text';
import { ApiError, errorKey } from '@/lib/http';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { applyCardStyle } from '@/shared/blocks/card-style';
import { isCombinable } from '@/shared/blocks/recast';
import { together } from '@/shared/layout/sources';
import { isEChartable } from '@/shared/blocks/echarts/options';
import { exportFileName } from '@/shared/export/filename';
import { downloadChartPng } from '@/shared/export/png';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { Skeleton } from '@/shared/ui/skeleton';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { ResultFreshness } from '@/features/widgets/components/ResultFreshness';
import {
  type MarkedCard,
  MarkEventLauncher,
} from '@/features/timelines/components/MarkEventLauncher';
import { cardNumbers, pointNumbers } from '@/features/timelines/lib/card-numbers';
import { eventDateAt, temporalAxisOf, today } from '@/features/timelines/lib/mark-event';
import { useEditorStore } from '../editor-store';
import { CardFilterControls } from './CardFilterControls';
import { CardStylePopover } from './CardStylePopover';
import { answered, useAnswers } from '../lib/card';
import { drillMetaOf, performNavigation } from '../lib/drill';
import {
  activeFilterKeysForWidget,
  paramsForWidget,
  dashboardFiltersForWidget,
  renderParamsKey,
} from '../lib/params';
import { useDashboardWidget } from '../lib/reader';
import { useOpenInExplorer } from '../lib/explorer';
import { PointXray } from './PointXray';
import type { Block } from '@/shared/blocks/types';
import { PointedBlock } from '@/shared/points/PointedBlock';
import { PointPath } from '@/shared/points/PointPath';
import { hasMenu, type Point, pointsOf, type Target, WHOLE } from '@/shared/points/points';
import type { DashboardFilterDef, LayoutItem } from '../types';

// The cell header already shows the widget name; a block-level title would
// render it twice inside the cell. Fullscreen keeps the block title.
function withoutTitle(block: Block): Block {
  if (!('title' in block)) {
    return block;
  }

  const rest: Record<string, unknown> = { ...block };
  delete rest.title;

  return rest as unknown as Block;
}

/** The hour of today, and the day of another one. */
function whenOf(iso: string, locale: string): string {
  const at = new Date(iso);
  return at.toDateString() === new Date().toDateString()
    ? at.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' })
    : at.toLocaleDateString(locale, { day: '2-digit', month: '2-digit' });
}

/** One entry of a cell's toolbar: an icon button on hover, a menu item on touch. */
interface CellAction {
  key: string;
  label: string;
  icon: ReactNode;
  onSelect: () => void;
  /** It opens something next to the button, which has to have the focus again before that. */
  opensHere?: boolean;
  /** Extra classes for the BUTTON form (a destructive hover, say). */
  className?: string;
}

const ACTION_BUTTON =
  'grid h-6 w-6 place-items-center rounded text-muted-foreground hover:bg-secondary hover:text-foreground';

/**
 * The cell's floating action toolbar.
 *
 * On a hover-capable device it is the strip of icon buttons it has always
 * been, revealed on hover. TOUCH has no hover, so the strip was made
 * permanently visible — and six 44px targets sat right on top of the card
 * title (4 of the 7 demo cells at 390px). There, the same actions collapse
 * into ONE overflow menu instead: the corner shrinks from ~280px to ~44px,
 * the title keeps its line, and every action is still one tap away with a
 * WORD next to it rather than a bare glyph.
 *
 * `extra` is for controls that cannot become a menu item — the card-style
 * popover, which is a panel of its own. It stays a button on both form
 * factors, which is why the reserved space below counts two buttons in edit
 * mode and one in view mode.
 */
function CellActions({
  actions,
  extra,
  menuLabel,
}: {
  actions: CellAction[];
  extra?: ReactNode;
  menuLabel: string;
}) {
  const trigger = useRef<HTMLButtonElement>(null);
  const next = useRef<(() => void) | null>(null);
  return (
    <div className="wcell-actions absolute right-1.5 top-1.5 z-20 flex items-center gap-0.5 rounded-md border bg-card p-0.5 opacity-0 shadow-sm transition-opacity focus-within:opacity-100 group-hover:opacity-100 [@media(hover:none)]:opacity-100">
      {actions.map((action) => (
        <button
          key={action.key}
          data-cell-action={action.key}
          type="button"
          className={cn(ACTION_BUTTON, action.className, '[@media(hover:none)]:hidden')}
          title={action.label}
          aria-label={action.label}
          onClick={action.onSelect}
        >
          {action.icon}
        </button>
      ))}
      {extra}
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            ref={trigger}
            type="button"
            className={cn(
              ACTION_BUTTON,
              // 32px box, 44px tap target: the box has to stay inside the
              // title row (see its min-height below), or the toolbar hangs
              // into the block and covers whatever the block draws at its
              // own top — a pivot's sticky header row, for one. The reach is
              // restored with an inset-expanding ::after, the same trick
              // `.blk-hint-btn` uses in blocks-studio.css.
              'hidden [@media(hover:none)]:relative [@media(hover:none)]:grid',
              "[@media(hover:none)]:h-8 [@media(hover:none)]:w-8 [@media(hover:none)]:after:absolute [@media(hover:none)]:after:-inset-1.5 [@media(hover:none)]:after:content-['']",
            )}
            data-cell-action="menu"
            title={menuLabel}
            aria-label={menuLabel}
          >
            <MoreVertical aria-hidden className="h-4 w-4" />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="end"
          className="min-w-44"
          onCloseAutoFocus={(event) => {
            const run = next.current;
            next.current = null;
            if (!run) return;
            event.preventDefault();
            trigger.current?.focus();
            run();
          }}
        >
          {actions.map((action) => (
            <DropdownMenuItem
              key={action.key}
              onSelect={() => {
                if (action.opensHere) next.current = action.onSelect;
                else action.onSelect();
              }}
            >
              {action.icon}
              {action.label}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}

/**
 * Granular permissions: a dashboard the user may open can carry a widget over
 * a data source they were not granted. The server answers that ONE cell with
 * 403 auth.forbidden (never 404 — the user legitimately sees the page), so the
 * cell says so in plain language instead of echoing the API message.
 */
function isForbidden(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'auth.forbidden';
}

/** A throttled cell is a WAIT, not a failure — say so instead of echoing the
 *  API's raw "Too many requests." at the viewer. */
function isThrottled(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'rate_limit.exceeded';
}

function cellErrorMessage(error: unknown, t: (key: string) => string): string {
  if (error instanceof ApiError && isForbidden(error)) {
    const key = errorKey(error);
    return key === error.code ? t('widget.forbidden') : t(`errors:${key}`);
  }
  if (isThrottled(error)) return t('widget.throttled');

  return errorText(error, t('widget.error'));
}

interface Props {
  item: LayoutItem;
  dashUlid: string;
  filterDefs: DashboardFilterDef[];
  editMode: boolean;
  onExpand?: (widgetUlid: string) => void;
  onRemove?: (widgetUlid: string) => void;
  onArrange?: () => void;
  /** How many conversations go on about it. */
  comments?: number;
  onComment?: () => void;
  /** Opens what chooses the other analyses of the card. */
  onCombine?: (item: LayoutItem) => void;
}

const NONE: NonNullable<LayoutItem['with']> = [];

export function WidgetCell({
  item,
  dashUlid,
  filterDefs,
  editMode,
  onExpand,
  onRemove,
  onArrange,
  comments = 0,
  onComment,
  onCombine,
}: Props) {
  const [dataDetailsOpen, setDataDetailsOpen] = useState(false);
  const { t, i18n } = useTranslation('dash');
  const { t: tHelp } = useTranslation('help');
  const { t: tTimelines } = useTranslation('timelines');
  const navigate = useNavigate();
  const filterValues = useEditorStore((s) => s.filterValues);
  const clearFilters = useEditorStore((s) => s.clearFilters);
  const pushDrill = useEditorStore((s) => s.pushDrill);
  const updateWidgetStyle = useEditorStore((s) => s.updateWidgetStyle);
  const setAssistantOpen = useUiStore((s) => s.setAssistantOpen);
  const setWidgetUlid = useChatStore((s) => s.setWidgetUlid);
  const prefill = useChatStore((s) => s.prefill);

  const dashboardFilters = dashboardFiltersForWidget(filterDefs, filterValues, item);
  const params = paramsForWidget(filterDefs, filterValues, item);
  // The editor draws the DRAFT layout, so its cells must render from the
  // draft too (?mode=draft) — otherwise a widget added since the last publish
  // is drawn and then 404s ("not part of the published dashboard version").
  // View mode sends no mode: there the server resolves the document and the
  // render from the same source (published when published, draft otherwise).
  const mode = editMode ? 'draft' : undefined;
  const { query, table, retry } = useDashboardWidget({
    widget: item.widget,
    params,
    paramsKey: renderParamsKey(params, dashboardFilters),
    dashUlid,
    mode,
    filters: dashboardFilters,
  });
  const others = useAnswers(item.with ?? NONE, dashUlid, filterDefs, mode);
  const isAlone = !item.with?.length;
  // A point of a chart with many questions is of none of them, so nobody clicks on it.
  const result = isAlone ? query.data : together(answered(query.data), others.answers);

  // Drill wiring (view mode only — edit mode clicks belong to the grid).
  // meta.drill comes from the server; a click resolves against the CURRENT
  // dashboard's filter keys (v1 security: only existing keys are applied).
  const drill = editMode ? null : drillMetaOf(result?.meta);
  const block = result?.block;

  // "Sem dados" vs "os filtros excluíram tudo". `rowCount` is already in the
  // render meta — no new server signal was invented for this — and an absent
  // rowCount (a payload shape that does not report one) deliberately falls
  // through to the ordinary render rather than claiming emptiness.
  const emptyReason: 'noData' | 'filtered' | null =
    query.data !== undefined &&
    query.data.meta.rowCount === 0 &&
    !table.reading.where?.length &&
    !table.reading.path
      ? activeFilterKeysForWidget(filterDefs, filterValues, item).length > 0
        ? 'filtered'
        : 'noData'
      : null;
  const hideTitle = item.style?.hideTitle === true;
  const shown = block && applyCardStyle(hideTitle ? block : withoutTitle(block), item.style);
  const label = (key: string) => filterDefs.find((d) => d.key === key)?.label;
  const applyFilters = (values: Record<string, string>) =>
    pushDrill(Object.entries(values).map(([key, value]) => ({ key, value, label: label(key) })));
  // "Marcar evento aqui". Nobody has to know that a chart over time takes notes: a click on it
  // offers that too, or does only that when the numbers open nothing. The date comes from the
  // bucket LABEL the server drew — the studio never re-derives one.
  const { isClosed, inside } = useReach();
  const mayQuestion = inside ? inside.includes('ask') : !isClosed;
  const [mark, setMark] = useState<{ at: string | null; index?: number } | null>(null);
  const temporalLabels =
    editMode || isClosed || !isAlone || table.reading.path ? null : temporalAxisOf(block);
  const markPoint = (labels: string[], index: number) =>
    setMark({ at: eventDateAt(labels, index), index });
  // A number is marked as it is now, today. The server draws one analysis to find it, so a card with more
  // than one only has its dates marked.
  const ownNumbers = editMode || isClosed || !isAlone ? [] : cardNumbers(block);
  const markedCard = (): MarkedCard => ({
    ...(mark?.index === undefined ? { numbers: ownNumbers } : pointNumbers(block, mark.index)),
    asked: { widget: item.widget, dashboard: dashUlid, params, filters: dashboardFilters },
  });
  const markEvent = (target: Target) =>
    temporalLabels && target.kind === 'item'
      ? [
          {
            label: tTimelines('actions.markHere'),
            run: () => markPoint(temporalLabels, target.index),
          },
        ]
      : [];

  const menu = useRef<(() => void) | null>(null);
  const points = editMode ? null : pointsOf(result?.meta);
  const [xray, setXray] = useState<Point | null>(null);
  const openInExplorer = useOpenInExplorer({
    widget: item.widget,
    params,
    dashUlid,
    filters: dashboardFilters,
    reading: table.reading,
  });

  // "Perguntar ao assistente": open the dock, tell the store WHICH widget the
  // next turn is about, and seed the composer with the opening clause so the
  // user only types the actual question.
  const askAssistant = () => {
    setAssistantOpen(true);
    setWidgetUlid(item.widget);
    prefill(
      t('assistant:widgetActions.prefill', {
        name: query.data?.widget?.name ?? item.widget,
      }),
    );
  };

  // "Exportar PNG": only for ECharts-drawn blocks (table/pivot/kpi/trend have
  // nothing to rasterize). The snapshot is read off the rendered chart node.
  const bodyRef = useRef<HTMLDivElement | null>(null);
  const canExportPng = useMayDownload() && block !== undefined && isEChartable(block);
  const exportPng = () => {
    const name = query.data?.widget?.name ?? item.widget;
    void download(
      {
        format: 'png',
        widget: item.widget,
        dashboard: dashUlid,
        ...(editMode ? { mode: 'draft' as const } : {}),
      },
      () =>
        downloadChartPng(bodyRef.current, `${exportFileName(name)}.png`, {
          backgroundColor:
            getComputedStyle(document.documentElement).getPropertyValue('--surface').trim() ||
            '#ffffff',
        }),
      t('exportFailed'),
    );
  };

  // Every toolbar entry, in one list: `CellActions` renders it as icon
  // buttons on a hover device and as an overflow menu on touch, so the two
  // form factors can never drift apart.
  const actions: CellAction[] = [
    ...(editMode
      ? [
          ...(isClosed
            ? []
            : [
                {
                  key: 'ask',
                  label: t('assistant:widgetActions.ask'),
                  icon: <Sparkles aria-hidden className="h-3 w-3" />,
                  onSelect: askAssistant,
                },
              ]),
          ...(mayQuestion
            ? [
                {
                  key: 'edit',
                  label: t('assistant:widgetActions.edit'),
                  icon: <Pencil aria-hidden className="h-3 w-3" />,
                  onSelect: () =>
                    void navigate(
                      inside
                        ? `/explore?widget=${item.widget}&dashboard=${dashUlid}`
                        : `/widgets/${item.widget}/edit`,
                    ),
                },
              ]
            : []),
          ...(onArrange
            ? [
                {
                  key: 'arrange',
                  label: t('geometry.title'),
                  icon: <Move aria-hidden className="h-3 w-3" />,
                  onSelect: onArrange,
                },
              ]
            : []),
          ...(onCombine && isCombinable(block?.type)
            ? [
                {
                  key: 'together',
                  label: t('together.title'),
                  icon: <Layers2 aria-hidden className="h-3 w-3" />,
                  onSelect: () => onCombine(item),
                },
              ]
            : []),
          {
            key: 'remove',
            label: t('widget.remove'),
            icon: <X aria-hidden className="h-3.5 w-3.5" />,
            onSelect: () => onRemove?.(item.widget),
            className: 'hover:text-destructive',
          },
        ]
      : [
          ...(isClosed
            ? []
            : [
                {
                  key: 'ask',
                  label: t('assistant:widgetActions.ask'),
                  icon: <Sparkles aria-hidden className="h-3 w-3" />,
                  onSelect: askAssistant,
                },
              ]),
          {
            key: 'refresh',
            label: t('widget.refresh'),
            icon: (
              <RefreshCw
                aria-hidden
                className={cn('h-3 w-3', query.isFetching && 'animate-spin')}
              />
            ),
            onSelect: () => {
              void query.refetch();
              others.refetch();
            },
          },
          ...(onComment
            ? [
                {
                  key: 'comment',
                  label:
                    comments > 0
                      ? t('comments:countHere', { count: comments })
                      : t('comments:here'),
                  icon: <MessageSquare aria-hidden className="h-3 w-3" />,
                  onSelect: onComment,
                  opensHere: true,
                },
              ]
            : []),
          // Ad-hoc exploration seeded with THIS widget's spec — the natural
          // next move after "why is that number like that?".
          ...(mayQuestion
            ? [
                {
                  key: 'explore',
                  label: t('explore:fromWidget.action'),
                  icon: <Compass aria-hidden className="h-3 w-3" />,
                  onSelect: () =>
                    // With the filters and the clicks, when the server can write them in the question.
                    points?.explore
                      ? void openInExplorer(WHOLE)
                      : void navigate(`/explore?widget=${item.widget}`),
                },
              ]
            : []),
          ...(hasMenu(block, points ? query.data?.meta : null)
            ? [
                {
                  key: 'points',
                  label: t('points:open'),
                  icon: <MousePointer2 aria-hidden className="h-3 w-3" />,
                  onSelect: () => menu.current?.(),
                  opensHere: true,
                },
              ]
            : []),
          // Discoverable twin of the click-a-point path: same dialog, the
          // chart's LAST bucket pre-filled ("what happened just now?").
          ...(temporalLabels
            ? [
                {
                  key: 'mark',
                  label: tTimelines('actions.markHere'),
                  icon: <CalendarPlus aria-hidden className="h-3 w-3" />,
                  onSelect: () => markPoint(temporalLabels, temporalLabels.length - 1),
                },
              ]
            : ownNumbers.length > 0
              ? [
                  {
                    key: 'mark',
                    label: tTimelines('actions.markNumber'),
                    icon: <CalendarPlus aria-hidden className="h-3 w-3" />,
                    onSelect: () => setMark({ at: today() }),
                  },
                ]
              : []),
          ...(canExportPng
            ? [
                {
                  key: 'png',
                  label: t('widget.exportPng'),
                  icon: <ImageIcon aria-hidden className="h-3 w-3" />,
                  onSelect: exportPng,
                },
              ]
            : []),
          ...(onExpand
            ? [
                {
                  key: 'expand',
                  label: t('widget.expand'),
                  icon: <Maximize2 aria-hidden className="h-3 w-3" />,
                  onSelect: () => onExpand(item.widget),
                },
              ]
            : []),
        ]),
    ...(query.data
      ? [
          {
            key: 'data-details',
            label: t('widget.dataDetails'),
            icon: <Clock3 aria-hidden className="h-3 w-3" />,
            onSelect: () => setDataDetailsOpen(true),
          },
        ]
      : []),
  ];

  return (
    <div
      data-widget={item.widget}
      className="group relative flex h-full flex-col overflow-hidden rounded-lg border bg-card shadow-sm"
    >
      {/* The card-style panel cannot become a menu item, so it keeps its own
          button on both form factors — see CellActions. */}
      <CellActions
        actions={actions}
        menuLabel={t('widget.moreActions')}
        extra={
          editMode ? (
            <CardStylePopover
              style={item.style}
              blockType={block?.type}
              name={query.data?.widget?.name}
              onChange={(patch) => updateWidgetStyle(item.widget, patch)}
            />
          ) : undefined
        }
      />

      {/* hideTitle lets a KPI-card block draw its own header instead. It must
          also suppress withoutTitle below, or nothing labels the card at all. */}
      {!hideTitle && (
        <div
          className={cn(
            'flex min-h-8 items-center gap-2 px-3 pt-2',
            // On touch the toolbar is permanently visible, so the title row
            // reserves the corner it occupies instead of running underneath
            // it: one button in view mode, two in edit mode (the collapsed
            // overflow menu plus the card-style panel). It also has to be
            // TALL enough to contain the toolbar, or the overhang lands on
            // the block's own first row instead of on this one.
            '[@media(hover:none)]:min-h-10',
            editMode ? '[@media(hover:none)]:pe-[6.5rem]' : '[@media(hover:none)]:pe-14',
          )}
        >
          {editMode && (
            <GripVertical
              className="h-3.5 w-3.5 shrink-0 cursor-grab text-muted-foreground"
              aria-hidden="true"
            />
          )}
          <span className="truncate text-xs font-semibold">
            {item.style?.title ?? query.data?.widget?.name ?? ''}
          </span>
          {query.data?.meta.truncated === true && (
            <span className="shrink-0 rounded-full bg-secondary px-1.5 py-px text-[10px] font-medium text-muted-foreground">
              {t('widget.truncated')}
            </span>
          )}
          {/* The numbers are of a copy: silence would present it as live data.
              The title comes first: without room for both, the badge falls to
              a second line, which is not seen, and stays in the details. */}
          {typeof query.data?.meta.materializedAt === 'string' && (
            <span className="flex h-4 min-w-0 shrink-[9999] flex-wrap overflow-hidden">
              <span className="h-full w-px" />
              <span
                title={new Date(query.data.meta.materializedAt).toLocaleString(i18n.language)}
                className="shrink-0 whitespace-nowrap rounded-full bg-secondary px-1.5 py-px text-[10px] font-medium leading-[14px] text-muted-foreground"
              >
                {t('widget.dataFrom', {
                  at: whenOf(query.data.meta.materializedAt, i18n.language),
                })}
              </span>
            </span>
          )}
          {onComment && comments > 0 && <CommentMark inline count={comments} onOpen={onComment} />}
        </div>
      )}

      <CardFilterControls dashUlid={dashUlid} defs={filterDefs} at={item.widget} />
      <div
        ref={bodyRef}
        className={cn(
          'cell-block md-blocks min-h-0 flex-1 overflow-hidden',
          // Without the row of the title, the name in the block makes room for the menu.
          hideTitle &&
            '[@media(hover:none)]:[&_.block-head]:pe-10 [@media(hover:none)]:[&_.trend-head]:pe-10',
        )}
      >
        <PointPath reading={table.reading} onRead={table.onRead} />
        {query.isPending && (
          <div className="flex h-full flex-col gap-2 p-3" aria-live="polite">
            <Skeleton className="h-3 w-3/5" />
            <Skeleton className="h-3 w-4/5" />
            <Skeleton className="min-h-8 flex-1" />
          </div>
        )}
        {query.isError && (
          <div className="flex h-full flex-col items-center justify-center gap-2 p-4 text-center">
            <p className="text-xs text-muted-foreground">{cellErrorMessage(query.error, t)}</p>
            {/* Retrying a permission problem can only fail again. */}
            {!isForbidden(query.error) && (
              <Button variant="outline" size="sm" onClick={retry}>
                {t('widget.retry')}
              </Button>
            )}
          </div>
        )}
        {/* Zero rows is an ANSWER, not a blank chart — and the two reasons it
            can happen need different words. `meta.rowCount` already tells us
            the query came back empty; the filter state (session values only,
            never the document's defaults) tells us whether the reader can do
            something about it. */}
        {query.data && !query.isError && emptyReason !== null && (
          <div className="flex h-full flex-col items-center justify-center gap-1.5 p-4 text-center">
            <p className="text-xs font-medium text-foreground">
              {tHelp(
                emptyReason === 'filtered'
                  ? 'empty.widgetRows.filtered'
                  : 'empty.widgetRows.noData',
              )}
            </p>
            <p className="text-[11px] text-muted-foreground">
              {tHelp(
                emptyReason === 'filtered'
                  ? 'empty.widgetRows.filteredHint'
                  : 'empty.widgetRows.noDataHint',
              )}
            </p>
            {emptyReason === 'filtered' && !editMode && (
              <Button variant="outline" size="sm" className="mt-1" onClick={clearFilters}>
                {tHelp('empty.widgetRows.clear')}
              </Button>
            )}
          </div>
        )}
        <MarkEventLauncher
          at={mark?.at ?? null}
          card={mark && isAlone ? markedCard() : undefined}
          onClose={() => setMark(null)}
        />
        {query.data && shown && !query.isError && emptyReason === null && !editMode && (
          <PointedBlock
            block={block ?? query.data.block}
            shown={shown}
            meta={result?.meta ?? query.data.meta}
            table={table}
            drill={drill}
            filters={filterDefs}
            onFilter={applyFilters}
            onNavigate={(action) => performNavigation(action, navigate)}
            onXray={isClosed ? undefined : setXray}
            onExplore={isClosed ? undefined : (point) => void openInExplorer(point)}
            extrasOf={temporalLabels ? markEvent : undefined}
            menu={menu}
          />
        )}
        {shown && !query.isError && emptyReason === null && editMode && (
          <BlockRenderer block={shown} />
        )}
      </div>
      {xray && points?.by && (
        <PointXray
          name={query.data?.widget.name ?? ''}
          point={xray}
          groups={points.by}
          asked={{
            widget: item.widget,
            params,
            paramsKey: renderParamsKey(params, dashboardFilters),
            dashUlid,
            filters: dashboardFilters,
            reading: table.reading,
          }}
          onClose={() => setXray(null)}
        />
      )}
      {dataDetailsOpen && (
        <Dialog open onOpenChange={setDataDetailsOpen}>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>{t('widget.dataDetails')}</DialogTitle>
              <DialogDescription className="break-words">
                {query.data?.widget.name}
              </DialogDescription>
            </DialogHeader>
            <ResultFreshness meta={query.data?.meta} />
            {query.data && !query.isError && (
              <ReaderInfo block={query.data.block} notes={query.data.meta.readerNotes} expanded />
            )}
            {!query.data?.meta.generatedAt && !query.data?.meta.materializedAt && (
              <p className="text-sm">{t('widget.unknownTime')}</p>
            )}
            <p className="text-sm text-muted-foreground">{t('widget.dataDetailsHint')}</p>
            {query.isError && (
              <p role="alert" className="text-sm text-destructive">
                {t('widget.lastRefreshFailed')}
              </p>
            )}
          </DialogContent>
        </Dialog>
      )}
    </div>
  );
}
