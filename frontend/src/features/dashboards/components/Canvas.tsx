// Dashboard canvas: free grid (react-grid-layout v2, drag + resize only in
// edit mode). It draws the items of ONE tab of the document; the caller
// (page) owns tab selection and merges the geometry back into the whole
// document. Items are widget cells or markdown text/heading cards (debounced
// autosave upstream). View = static grid; edit = dotted background + "add
// widget"/"add text" tiles at the end.
//
// RESPONSIVE: the grid is 12 columns only while the canvas is wide enough for
// them. Below that the shared resolver (src/shared/layout/responsive) reflows
// the document — 2 columns on a tablet, a stack of full-width cards on a
// phone with KPI tiles paired two-up — and the SAME resolver
// runs in the embed iframe and on the public link page, so what an author
// checks here is what a viewer gets. Editing stays desktop-first: drag and
// resize are disabled in a reflowed grid (and layout changes are ignored)
// because the positions on screen are derived, not authored — persisting them
// would rewrite the desktop document from a phone preview. The position/size
// dialog edits source coordinates on any device. Authored gaps are preserved;
// dragging/resizing into occupied space cannot displace other cards.
import { LayoutDashboard, Plus, Type } from 'lucide-react';
import { type CSSProperties, useCallback, useMemo, useState } from 'react';
import { GridLayout, noCompactor, useContainerWidth, type Layout } from 'react-grid-layout';
import 'react-grid-layout/css/styles.css';
import { useTranslation } from 'react-i18next';
import { CommentMark } from '@/features/comments/components/CommentMark';
import { cn } from '@/lib/cn';
import { useReach } from '@/features/organizations/queries';
import { useCurrentOrganization } from '@/features/settings/queries';
import { figureParams } from '@/shared/notes/figures';
import { fillAddress, fillWith, inCard } from '@/shared/filters/filters';
import { StaticGrid } from '@/shared/layout/StaticGrid';
import {
  resolveLayoutDoc,
  resolvedTabItems,
  selectTabItems,
  withoutCards,
} from '@/shared/layout/responsive';
import { todayIn } from '@/shared/period/period';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { useEditorStore } from '../editor-store';
import type { LiveShown } from '@/shared/layout/LiveCard';
import { useFigures } from '../queries';
import {
  fromGridLayout,
  GRID_GAP,
  GRID_ROW_HEIGHT,
  isTextItem,
  isWidgetItem,
  itemKey,
} from '../lib/layout';
import type {
  AnyLayoutItem,
  DashboardFilterDef,
  DashboardTab,
  LayoutDoc,
  LayoutItem,
  LayoutSource,
  TextItem,
} from '../types';
import { CardFilterControls } from './CardFilterControls';
import { EmptyWatch } from './EmptyWatch';
import { useQueryClient } from '@tanstack/react-query';
import { StudioOwnCard } from '@/features/owncode/StudioOwnCard';
import { studioWriter } from '@/features/writes/api';
import { NumberDialog } from './NumberDialog';
import { TextCell } from './TextCell';
import { LiveSpots } from './LiveSpots';
import { WidgetCell } from './WidgetCell';

const authoredCompactor = { ...noCompactor, preventCollision: true };

interface Props {
  dashUlid: string;
  /** The WHOLE document — the canvas resolves the active tab out of it. */
  doc: LayoutDoc;
  /** Active tab; null = the document's first (or implicit) tab. */
  tabId: string | null;
  filterDefs: DashboardFilterDef[];
  editMode: boolean;
  /**
   * Device preview width in px (editor only). Clamping the canvas is how the
   * preview works: the resolver reacts to the measured width, so one renderer
   * serves both the real canvas and the preview.
   */
  previewWidth?: number | null;
  onLayoutChange?: (layout: AnyLayoutItem[]) => void;
  onAddWidget?: () => void;
  onAddText?: () => void;
  onExpand?: (widgetUlid: string) => void;
  onRemove?: (widgetUlid: string) => void;
  onTextChange?: (id: string, patch: Partial<Pick<TextItem, 'text' | 'variant'>>) => void;
  onTextRemove?: (id: string) => void;
  /** Brings the picture of a card. It has to stay the same function. */
  loadPicture?: (picture: string) => Promise<Blob>;
  /** Brings a live card by its id, for who only reads the ones of this dashboard. */
  loadLive?: (item: string, locale: string) => Promise<LiveShown>;
  /** The pixels between two cards. */
  gap?: number;
  /** Opens the dialog of a card that is a link or a picture. */
  onLinkEdit?: (item: TextItem) => void;
  isInside?: boolean;
  onArrange?: (item: AnyLayoutItem) => void;
  onCombine?: (item: LayoutItem) => void;
  /** How many conversations go on about each card and text, for who may open them. */
  comments?: Record<string, number>;
  onComment?: (about: string) => void;
  /** Of a draft: what the server has, which is where the numbers in the texts come from. */
  savedLayout?: LayoutSource;
}

export function Canvas({
  dashUlid,
  doc,
  tabId,
  filterDefs,
  editMode,
  previewWidth = null,
  onLayoutChange,
  onAddWidget,
  onAddText,
  onExpand,
  onRemove,
  onTextChange,
  onTextRemove,
  onLinkEdit,
  loadPicture,
  loadLive,
  isInside,
  gap = GRID_GAP,
  onArrange,
  onCombine,
  savedLayout,
  comments,
  onComment,
}: Props) {
  const { t, i18n } = useTranslation('dash');
  const zone = useCurrentOrganization().data?.timezone;
  const filterValues = useEditorStore((s) => s.filterValues);
  const { inside } = useReach();
  const client = useQueryClient();
  const writer = useMemo(() => studioWriter(client, dashUlid), [client, dashUlid]);
  const figures = useFigures(
    dashUlid,
    savedLayout ?? doc,
    editMode ? 'draft' : undefined,
    figureParams(filterDefs, filterValues, i18n.language),
  );
  const fill = fillWith(filterDefs, filterValues, i18n, todayIn(zone), figures);
  const isDocument = doc.form === 'document';
  /** What waits for a number, which the author is choosing. */
  const [numberFor, setNumberFor] = useState<((text: string) => void) | null>(null);
  const { t: tHelp } = useTranslation('help');

  // measureBeforeMount: no first frame at initialWidth (1280) before measuring
  const { width, containerRef, mounted } = useContainerWidth({ measureBeforeMount: true });

  // The author sees every card. The reader does not see the ones that are empty.
  const watched = editMode
    ? []
    : selectTabItems(doc.tabs, doc.items, tabId)
        .filter(isWidgetItem)
        // With a filter in it, it would take away the way back too.
        .filter((item) => item.style?.hideEmpty && inCard(filterDefs, item.widget).length === 0);
  const [empty, setEmpty] = useState<ReadonlySet<string>>(new Set());
  const onEmpty = useCallback(
    (widget: string, isEmpty: boolean) =>
      setEmpty((before) => {
        if (before.has(widget) === isEmpty) return before;
        const next = new Set(before);
        if (isEmpty) next.add(widget);
        else next.delete(widget);
        return next;
      }),
    [],
  );
  const shown = useMemo(
    () => (editMode ? doc : withoutCards<AnyLayoutItem, DashboardTab>(doc, itemKey, empty)),
    [doc, editMode, empty],
  );

  const resolved = useMemo(() => resolveLayoutDoc(shown, width), [shown, width]);
  const cells = useMemo(() => resolvedTabItems(resolved, tabId), [resolved, tabId]);
  const reflowed = resolved.breakpoint !== 'lg';
  const interactive = editMode && !reflowed;

  // ⚠️ the containerRef div MUST exist on EVERY render (including the empty
  // layout / loading branches): useContainerWidth's effect only runs on the
  // component's mount — if the ref is empty at that moment, the
  // ResizeObserver is never attached and the width stays stuck at
  // initialWidth (1280) → misaligned grid.
  const handleLayoutChange = (next: Layout) => {
    // A reflowed grid's coordinates are DERIVED. Writing them back would
    // persist a phone stack as the desktop document.
    if (!interactive || !onLayoutChange) return;
    onLayoutChange(
      fromGridLayout(
        next,
        cells.map((cell) => cell.item),
      ),
    );
  };

  const drawItem = (item: AnyLayoutItem) =>
    isTextItem(item) ? (
      <TextCell
        // The page of another system does not write.
        item={inside !== null && item.write ? { ...item, closed: true } : item}
        editMode={editMode}
        canDrag={interactive}
        onChange={onTextChange}
        onRemove={onTextRemove}
        onLinkEdit={onLinkEdit}
        loadPicture={loadPicture}
        loadLive={loadLive}
        isInside={isInside}
        fill={fill}
        url={item.url && fillAddress(item.url, filterDefs, filterValues)}
        filters={<CardFilterControls dashUlid={dashUlid} defs={filterDefs} at={item.id} />}
        over={
          item.spots?.length ? (
            <LiveSpots
              spots={item.spots}
              dashUlid={dashUlid}
              defs={filterDefs}
              mode={editMode ? 'draft' : undefined}
            />
          ) : undefined
        }
        filterDefs={filterDefs}
        filterValues={filterValues}
        writer={writer}
        own={
          item.variant === 'html' && (
            <StudioOwnCard
              item={item}
              title={fill(item.title ?? '')}
              items={doc.items.filter(isWidgetItem)}
              filterDefs={filterDefs}
              dashUlid={dashUlid}
              editMode={editMode}
            />
          )
        }
        onArrange={editMode && onArrange ? () => onArrange(item) : undefined}
        isPassage={isDocument}
        onNumber={editMode ? (insert) => setNumberFor(() => insert) : undefined}
      />
    ) : (
      <WidgetCell
        item={item}
        dashUlid={dashUlid}
        filterDefs={filterDefs}
        editMode={editMode}
        onExpand={onExpand}
        onRemove={onRemove}
        onArrange={editMode && onArrange ? () => onArrange(item) : undefined}
        comments={comments?.[item.widget]}
        onComment={onComment && (() => onComment(item.widget))}
        onCombine={onCombine}
      />
    );

  const draw = (item: AnyLayoutItem) => {
    // A card has buttons of its own at the corners, so it is one more of them there.
    if (!onComment || !isTextItem(item)) return drawItem(item);
    return (
      <div className="group/comment relative h-full">
        {drawItem(item)}
        <CommentMark
          count={comments?.[item.id] ?? 0}
          below={isDocument}
          onOpen={() => onComment(item.id)}
        />
      </div>
    );
  };

  const addButtons = editMode && (onAddWidget || onAddText) && (
    <div className="mt-3 flex flex-col gap-3 sm:flex-row">
      {onAddWidget && (
        <button
          type="button"
          className="flex min-h-11 flex-1 items-center justify-center gap-2 rounded-lg border-2 border-dashed border-border py-6 text-sm font-medium text-muted-foreground transition-colors hover:border-primary hover:text-primary"
          onClick={onAddWidget}
        >
          <Plus className="h-4 w-4" />
          {t('editor.addWidget')}
        </button>
      )}
      {onAddText && (
        <button
          type="button"
          className="flex min-h-11 flex-1 items-center justify-center gap-2 rounded-lg border-2 border-dashed border-border py-6 text-sm font-medium text-muted-foreground transition-colors hover:border-primary hover:text-primary"
          onClick={onAddText}
        >
          <Type className="h-4 w-4" />
          {t('editor.addText')}
        </button>
      )}
    </div>
  );

  const grid = (
    <div
      ref={containerRef}
      data-testid="dashboard-canvas"
      data-breakpoint={resolved.breakpoint}
      style={{ '--gap': `${gap}px` } as CSSProperties}
      className={cn(
        'min-h-[40vh] rounded-lg',
        editMode &&
          'bg-[radial-gradient(hsl(var(--border))_1px,transparent_1px)] [background-size:20px_20px]',
      )}
    >
      {numberFor && (
        <NumberDialog
          dashUlid={dashUlid}
          filterDefs={filterDefs}
          onInsert={numberFor}
          onClose={() => setNumberFor(null)}
        />
      )}
      {watched.map((item) => (
        <EmptyWatch
          key={item.widget}
          item={item}
          dashUlid={dashUlid}
          filterDefs={filterDefs}
          onEmpty={onEmpty}
        />
      ))}
      {cells.length === 0 ? (
        <>
          <EmptyState
            icon={LayoutDashboard}
            title={t(watched.length > 0 ? 'filters:nothingLeft' : 'canvas.emptyTitle')}
            description={watched.length > 0 ? undefined : t('canvas.emptyDescription')}
            hint={editMode ? tHelp('empty.canvas.hint') : undefined}
            action={
              editMode && onAddWidget ? (
                <Button onClick={onAddWidget}>
                  <Plus className="h-4 w-4" /> {t('editor.addWidget')}
                </Button>
              ) : undefined
            }
          />
          {editMode && onAddText && (
            <div className="flex justify-center pb-4">
              <Button variant="outline" onClick={onAddText}>
                <Type className="h-4 w-4" /> {t('editor.addText')}
              </Button>
            </div>
          )}
        </>
      ) : (
        <>
          {mounted && (isDocument || resolved.breakpoint === 'sm') && (
            <StaticGrid cells={cells} keyOf={itemKey} isDocument={isDocument}>
              {draw}
            </StaticGrid>
          )}
          {mounted && !isDocument && resolved.breakpoint !== 'sm' && (
            <GridLayout
              compactor={authoredCompactor}
              width={width}
              layout={cells.map(({ item, x, y, w, h }) => ({ i: itemKey(item), x, y, w, h }))}
              gridConfig={{
                cols: resolved.columns,
                rowHeight: GRID_ROW_HEIGHT,
                margin: [gap, gap],
                // flush with the toolbar/filter bar (the default inherits the
                // margin → 12px inset)
                containerPadding: [0, 0],
              }}
              dragConfig={{
                enabled: interactive,
                cancel: '.wcell-actions, button, a, input, select, textarea',
              }}
              resizeConfig={{ enabled: interactive }}
              onLayoutChange={handleLayoutChange}
            >
              {cells.map(({ item }) => (
                <div
                  key={itemKey(item)}
                  data-layout-key={itemKey(item)}
                  tabIndex={-1}
                  className="focus-visible:outline focus-visible:outline-2 focus-visible:outline-ring"
                >
                  {draw(item)}
                </div>
              ))}
            </GridLayout>
          )}
          {addButtons}
        </>
      )}
    </div>
  );

  // The device preview is a FRAME, not a second renderer: clamping the
  // measured container is enough for the resolver (and therefore RGL) to lay
  // the very same canvas out the way a phone would. +24px so the inner
  // content width equals the device width exactly.
  if (previewWidth) {
    return (
      <div
        className="mx-auto w-full rounded-xl border border-border bg-card p-3 shadow-sm"
        style={{ maxWidth: previewWidth + 24 }}
        data-testid="viewport-preview-frame"
      >
        <div className="md-look">{grid}</div>
      </div>
    );
  }

  return <div className="md-look">{grid}</div>;
}
