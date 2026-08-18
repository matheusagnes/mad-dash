/**
 * PivotBuilderShell — the 3-pane widget builder for kind=pivot.
 *
 *   left 264px   dataset select + field catalog (draggable chips — DataRail
 *                reused from the model kind)
 *   center       PivotZones (Linhas/Colunas/Valores + subtotal toggles) ABOVE
 *                the preview · tabs Visualização/Dados · summary bar
 *   right 340px  accordion: Filtros (ModelFiltersSection reused — same
 *                dataset refs, same wire mechanism)
 *
 * ONE DndContext wraps rail + zones: catalog chips drop into zones, zone
 * chips reorder within a zone and MOVE between zones (rows↔cols keep the
 * bucket; a numeric ref converts axis↔values). Preview is Tier A only —
 * every pivot edit re-queries (see PreviewStage docblock); the gate is
 * ≥1 row AND ≥1 value. Owns the save mutation, keyboard shortcuts (⌘S save,
 * ⌘Z/⇧⌘Z undo/redo, / focuses the field search) and the navigation blocker
 * on dirty state.
 *
 * LAYOUT: the three panes exist from `lg` up only — below it the shell stacks
 * into one scrollable column. See BuilderShell for the reasoning.
 */
import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  DndContext,
  DragOverlay,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
  type DragEndEvent,
  type DragStartEvent,
} from '@dnd-kit/core';
import { ArrowLeft, Redo2, Save, Undo2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useShortcutAction } from '@/features/shortcuts/useShortcuts';
import { Link, useBlocker, useNavigate } from 'react-router';
import { toast } from 'sonner';
import { useDataset } from '@/features/datasets/queries';
import { ApiError } from '@/lib/http';
import {
  Accordion,
  AccordionContent,
  AccordionItem,
  AccordionTrigger,
} from '@/shared/ui/accordion';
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
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs';
import {
  draftIdentityHash,
  draftSpec,
  isDirty,
  isPivotRunnable,
  useBuilderStore,
  type PivotZoneId,
} from '../../builder-store';
import { pivotDefaultZone, pivotZoneAccepts } from '../../lib/field-compat';
import { catalogFromDefinition, type CatalogItem } from '../../lib/model-fields';
import { useCreateWidget, useUpdateWidget } from '../../queries';
import type { Widget, WidgetPayload } from '../../types';
import { PreviewDataTab, PreviewStage, useTierAPreview } from '../PreviewStage';
import { SpecSummaryBar } from '../SpecSummaryBar';
import { DataRail } from '../model/DataRail';
import { InteractionsSection } from '../interactions/InteractionsSection';
import { ModelFiltersSection } from '../model/ModelFiltersSection';
import { PivotZones } from './PivotZones';
import '../builder.css';

/** `prow:<zone>:<id>` → parts (null when the id is not a zone-chip id). */
function parseRowId(id: string): { zone: PivotZoneId; entryId: string } | null {
  if (!id.startsWith('prow:')) return null;
  const [, zone, entryId] = id.split(':');
  if (zone !== 'rows' && zone !== 'cols' && zone !== 'values') return null;
  return { zone, entryId };
}

export function PivotBuilderShell() {
  const { t } = useTranslation('builder');
  const { t: tOnboarding } = useTranslation('onboarding');
  const navigate = useNavigate();
  const store = useBuilderStore();
  const draft = useBuilderStore((s) => s.draft);
  const widgetUlid = useBuilderStore((s) => s.widgetUlid);
  const dirty = useBuilderStore((s) => isDirty(s));
  const canUndo = useBuilderStore((s) => s.past.length > 0);
  const canRedo = useBuilderStore((s) => s.future.length > 0);

  const [tab, setTab] = useState<'viz' | 'data'>('viz');
  const [activeItem, setActiveItem] = useState<CatalogItem | null>(null);
  const [activeEntryId, setActiveEntryId] = useState<string | null>(null);

  const datasetQuery = useDataset(draft.pivot.datasetUlid ?? undefined);
  const dataset = datasetQuery.data ?? null;
  const catalog = useMemo(
    () => (dataset ? catalogFromDefinition(dataset.definition) : []),
    [dataset],
  );

  const preview = useTierAPreview();

  const create = useCreateWidget();
  const update = useUpdateWidget(widgetUlid ?? '');
  const saving = create.isPending || update.isPending;

  const runnable = isPivotRunnable(draft.pivot);
  const canSave = !saving && draft.pivot.datasetUlid !== null && runnable;

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor),
  );

  const addItem = useCallback((item: CatalogItem, zone: PivotZoneId) => {
    const state = useBuilderStore.getState();
    if (!pivotZoneAccepts(zone, item, state.draft.pivot).ok) return;
    if (zone === 'values') state.addPivotValue(item.name);
    else state.addPivotAxisField(zone, item.name);
  }, []);

  /** DataRail click/Enter path: the item lands in its first accepting zone. */
  const addFromRail = useCallback(
    (item: CatalogItem) => {
      const state = useBuilderStore.getState();
      addItem(item, pivotDefaultZone(item, state.draft.pivot));
    },
    [addItem],
  );

  /** The catalog item behind a zone chip (moves dim zones like rail drags). */
  const itemForEntry = useCallback(
    (zone: PivotZoneId, entryId: string): CatalogItem | null => {
      const { pivot } = useBuilderStore.getState().draft;
      const ref =
        zone === 'values'
          ? pivot.values.find((v) => v.id === entryId)?.metric
          : pivot[zone].find((e) => e.id === entryId)?.field;
      if (ref === undefined) return null;
      return catalog.find((c) => c.name === ref) ?? null;
    },
    [catalog],
  );

  const onDragStart = (event: DragStartEvent) => {
    const activeId = String(event.active.id);
    const railItem = (event.active.data.current as { item?: CatalogItem } | undefined)?.item;
    if (railItem) {
      setActiveItem(railItem);
      setActiveEntryId(null);
      return;
    }
    const row = parseRowId(activeId);
    if (row) {
      setActiveItem(itemForEntry(row.zone, row.entryId));
      setActiveEntryId(row.entryId);
    }
  };

  const clearDrag = () => {
    setActiveItem(null);
    setActiveEntryId(null);
  };

  const onDragEnd = (event: DragEndEvent) => {
    clearDrag();
    const activeId = String(event.active.id);
    const overId = event.over ? String(event.over.id) : null;
    if (overId === null) return;

    const overRow = parseRowId(overId);
    const overZone: PivotZoneId | null = overId.startsWith('zone:')
      ? (overId.slice(5) as PivotZoneId)
      : (overRow?.zone ?? null);

    // A zone chip: reorder inside its zone, or move to another zone.
    const activeRow = parseRowId(activeId);
    if (activeRow) {
      if (overRow && overRow.zone === activeRow.zone) {
        if (overRow.entryId === activeRow.entryId) return;
        const state = useBuilderStore.getState();
        const { pivot } = state.draft;
        const ids =
          activeRow.zone === 'values'
            ? pivot.values.map((v) => v.id)
            : pivot[activeRow.zone].map((e) => e.id);
        const from = ids.indexOf(activeRow.entryId);
        const to = ids.indexOf(overRow.entryId);
        if (from === -1 || to === -1) return;
        state.reorderPivotZone(activeRow.zone, from, to);
        return;
      }
      if (overZone === null || overZone === activeRow.zone) return;
      const item = itemForEntry(activeRow.zone, activeRow.entryId);
      if (item === null) return;
      const { pivot } = useBuilderStore.getState().draft;
      const without = {
        rows: pivot.rows.filter((e) => e.id !== activeRow.entryId),
        cols: pivot.cols.filter((e) => e.id !== activeRow.entryId),
        values: pivot.values.filter((v) => v.id !== activeRow.entryId),
      };
      if (!pivotZoneAccepts(overZone, item, without).ok) return;
      useBuilderStore.getState().movePivotEntry(activeRow.zone, overZone, activeRow.entryId);
      return;
    }

    // A catalog chip dropped on a zone (or on a chip inside a zone).
    if (!activeId.startsWith('cat:')) return;
    const item = (event.active.data.current as { item?: CatalogItem } | undefined)?.item;
    if (!item || overZone === null) return;
    addItem(item, overZone);
  };

  const save = useCallback(() => {
    const state = useBuilderStore.getState();
    const { draft: current } = state;
    if (saving || current.pivot.datasetUlid === null || !isPivotRunnable(current.pivot)) return;

    const payload: WidgetPayload = {
      name: current.name.trim() || t('untitled'),
      description: current.description.trim() === '' ? null : current.description.trim(),
      datasetUlid: current.pivot.datasetUlid,
      kind: 'pivot',
      spec: draftSpec(current, 'pivot'),
    };
    const savedHash = draftIdentityHash({ kind: state.kind, draft: current });

    const onSuccess = (widget: Widget) => {
      useBuilderStore.getState().markSaved(savedHash);
      const isFirstSave = state.widgetUlid === null;
      // A widget nobody put anywhere is a dead end: the FIRST save is the one
      // moment to say what the natural next move is. Later saves are routine
      // and get the plain confirmation.
      toast.success(t('save.saved'), {
        ...(isFirstSave
          ? {
              action: {
                label: tOnboarding('afterSave.useInDashboard'),
                onClick: () => void navigate('/dashboards'),
              },
            }
          : {}),
      });
      if (isFirstSave) {
        useBuilderStore.setState({ widgetUlid: widget.ulid });
        void navigate(`/widgets/${widget.ulid}/edit`, { replace: true });
      }
    };
    const onError = (error: unknown) => {
      toast.error(error instanceof ApiError ? error.message : t('save.failed'));
    };

    if (state.widgetUlid !== null) update.mutate(payload, { onSuccess, onError });
    else create.mutate(payload, { onSuccess, onError });
  }, [create, update, saving, navigate, t, tOnboarding]);

  // ⌘S is claimed through the studio's keyboard layer, so the cheat sheet can
  // say it works HERE instead of listing a binding it cannot see.
  useShortcutAction('save', save);

  // ⌘Z/⇧⌘Z undo/redo ("/" lives in the DataRail search hook).
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      const mod = event.metaKey || event.ctrlKey;
      if (!mod) return;
      const target = event.target as HTMLElement | null;
      const inEditable = Boolean(
        target?.closest('input, textarea, [contenteditable="true"]'),
      );
      if (event.key.toLowerCase() === 'z' && !inEditable) {
        event.preventDefault();
        if (event.shiftKey) useBuilderStore.getState().redo();
        else useBuilderStore.getState().undo();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const blocker = useBlocker(
    ({ currentLocation, nextLocation }) =>
      dirty && currentLocation.pathname !== nextLocation.pathname,
  );

  return (
    <div className="-m-4 flex min-h-0 flex-col sm:-m-6 lg:h-[calc(100%+3rem)]">
      <header className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-2">
        <Button variant="ghost" size="icon" asChild aria-label={t('back')}>
          <Link to="/widgets">
            <ArrowLeft aria-hidden className="h-4 w-4" />
          </Link>
        </Button>
        <Input
          value={draft.name}
          onChange={(e) => store.setName(e.target.value)}
          onBlur={() => store.endCoalesce()}
          placeholder={t('untitled')}
          aria-label={t('nameLabel')}
          className="h-8 w-64 border-transparent bg-transparent font-medium shadow-none focus-visible:border-border"
        />
        <Badge variant="secondary">{t('kinds.pivot')}</Badge>
        {dirty && <span className="text-xs text-muted-foreground">{t('save.unsaved')}</span>}
        <div className="ml-auto flex items-center gap-1">
          <Button
            variant="ghost"
            size="icon"
            onClick={() => store.undo()}
            disabled={!canUndo}
            aria-label={t('undo')}
            title="⌘Z"
          >
            <Undo2 aria-hidden className="h-4 w-4" />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            onClick={() => store.redo()}
            disabled={!canRedo}
            aria-label={t('redo')}
            title="⇧⌘Z"
          >
            <Redo2 aria-hidden className="h-4 w-4" />
          </Button>
          <Button
            size="sm"
            onClick={save}
            disabled={!canSave || !dirty}
            title={canSave ? '⌘S' : t('save.pivotNeedsRowsValues')}
          >
            <Save aria-hidden className="h-4 w-4" />
            {saving ? t('save.saving') : t('save.action')}
          </Button>
        </div>
      </header>

      <DndContext
        sensors={sensors}
        onDragStart={onDragStart}
        onDragEnd={onDragEnd}
        onDragCancel={clearDrag}
      >
        <div className="grid min-h-0 flex-1 grid-cols-1 lg:grid-cols-[264px_minmax(0,1fr)_340px]">
          <aside className="min-h-0 border-b border-border p-3 lg:border-b-0 lg:border-r">
            <DataRail
              dataset={dataset}
              datasetLoading={datasetQuery.isPending && draft.pivot.datasetUlid !== null}
              onAdd={(item) => addFromRail(item)}
            />
          </aside>

          <section className="flex min-h-[60vh] min-w-0 flex-col gap-2 p-4 lg:min-h-0">
            <PivotZones
              dataset={dataset}
              catalog={catalog}
              activeItem={activeItem}
              activeEntryId={activeEntryId}
              onAdd={addItem}
            />
            <Tabs
              value={tab}
              onValueChange={(value) => setTab(value as typeof tab)}
              className="flex min-h-0 flex-1 flex-col"
            >
              <TabsList className="self-start">
                <TabsTrigger value="viz">{t('tabs.viz')}</TabsTrigger>
                <TabsTrigger value="data">{t('tabs.data')}</TabsTrigger>
              </TabsList>
              <TabsContent value="viz" className="min-h-0 flex-1 data-[state=inactive]:hidden">
                <PreviewStage
                  preview={preview}
                  emptyDescriptionKey="preview.pivotEmptyDescription"
                />
              </TabsContent>
              <TabsContent value="data" className="min-h-0 flex-1 data-[state=inactive]:hidden">
                <PreviewDataTab preview={preview} />
              </TabsContent>
            </Tabs>
            <SpecSummaryBar preview={preview} dataset={dataset} />
          </section>

          <aside className="min-h-0 border-t border-border p-3 lg:overflow-y-auto lg:border-l lg:border-t-0">
            <Accordion type="multiple" defaultValue={['filters']}>
              <AccordionItem value="filters">
                <AccordionTrigger>{t('panel.filters')}</AccordionTrigger>
                <AccordionContent>
                  <ModelFiltersSection dataset={dataset} />
                </AccordionContent>
              </AccordionItem>
              <AccordionItem value="interactions">
                <AccordionTrigger>{t('panel.interactions')}</AccordionTrigger>
                <AccordionContent>
                  <InteractionsSection
                    kind="pivot"
                    dimensionRefs={[...draft.pivot.rows, ...draft.pivot.cols].map((e) => e.field)}
                  />
                </AccordionContent>
              </AccordionItem>
            </Accordion>
          </aside>
        </div>

        <DragOverlay>
          {activeItem && (
            <span className="rounded-full border border-primary bg-background px-2.5 py-0.5 text-xs shadow">
              {activeItem.label}
            </span>
          )}
        </DragOverlay>
      </DndContext>

      <AlertDialog open={blocker.state === 'blocked'}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('leave.title')}</AlertDialogTitle>
            <AlertDialogDescription>{t('leave.description')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel onClick={() => blocker.reset?.()}>
              {t('leave.stay')}
            </AlertDialogCancel>
            <AlertDialogAction onClick={() => blocker.proceed?.()}>
              {t('leave.discard')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
