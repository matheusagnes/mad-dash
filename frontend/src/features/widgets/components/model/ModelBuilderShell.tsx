import { PeriodGoalPanel } from './PeriodGoalPanel';
/**
 * Model analysis editor: result workspace and a task-based inspector.
 * Catalog and wells share one drag context; clicking fields also adds them.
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
import { errorText } from '@/lib/error-text';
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
import { WidgetMenu } from '@/features/history/SavedContentMenu';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs';
import {
  draftIdentityHash,
  draftSpec,
  isDirty,
  isModelRunnable,
  useBuilderStore,
} from '../../builder-store';
import { modelWellAccepts, type WellId } from '../../lib/field-compat';
import {
  catalogFromDefinition,
  compatColumns,
  modelCompatMapping,
  type CatalogItem,
} from '../../lib/model-fields';
import { suggestViz } from '../../lib/suggest-viz';
import { useCreateWidget, useUpdateWidget } from '../../queries';
import type { WellMapping, Widget, WidgetPayload } from '../../types';
import { InteractionsSection } from '../interactions/InteractionsSection';
import { PreferencesPanel } from '../prefs/PreferencesPanel';
import { PreviewDataTab, PreviewStage, useTierAPreview } from '../PreviewStage';
import { scopeOf } from '../../lib/scope';
import { ReportPages } from '../report/ReportPages';
import { ReportPanel } from '../report/ReportPanel';
import { StepsNotice } from '../StepsNotice';
import { SpecSummaryBar } from '../SpecSummaryBar';
import { VizTypeSwitcher } from '../VizTypeSwitcher';
import { BuilderInspector } from '../BuilderInspector';
import { DataRail } from './DataRail';
import { ModelFiltersSection } from './ModelFiltersSection';
import { ModelWells } from './ModelWells';
import '../builder.css';

const drillable = ({ labelCol, groupCols }: WellMapping) =>
  [labelCol, ...(groupCols ?? [])].filter((name) => name !== null);

export function ModelBuilderShell() {
  const { t } = useTranslation('builder');
  const { t: tOnboarding } = useTranslation('onboarding');
  const navigate = useNavigate();
  const store = useBuilderStore();
  const draft = useBuilderStore((s) => s.draft);
  const widgetUlid = useBuilderStore((s) => s.widgetUlid);
  const dirty = useBuilderStore((s) => isDirty(s));
  const canUndo = useBuilderStore((s) => s.past.length > 0);
  const canRedo = useBuilderStore((s) => s.future.length > 0);

  const [tab, setTab] = useState<'viz' | 'data' | 'pages'>('viz');
  const [activeItem, setActiveItem] = useState<CatalogItem | null>(null);

  const datasetQuery = useDataset(draft.model.datasetUlid ?? undefined);
  const dataset = datasetQuery.data ?? null;
  const catalog = useMemo(
    () => (dataset ? catalogFromDefinition(dataset.definition) : []),
    [dataset],
  );
  const columns = useMemo(() => compatColumns(dataset?.definition ?? null), [dataset]);

  const drawn = modelCompatMapping(draft.model);

  const preview = useTierAPreview();
  const isReport = draft.display.type === 'table' && draft.display.report !== undefined;

  const create = useCreateWidget();
  const update = useUpdateWidget(widgetUlid ?? '');
  const saving = create.isPending || update.isPending;

  const runnable = isModelRunnable(draft.model);
  const canSave = !saving && scopeOf('model', draft) !== null && runnable;

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor),
  );

  /** Apply the viz suggestion after a well change (unlocked type only). */
  const suggestAfter = useCallback(() => {
    const state = useBuilderStore.getState();
    const suggestion = suggestViz(
      modelCompatMapping(state.draft.model),
      compatColumns(dataset?.definition ?? null),
    );
    if (suggestion) state.applySuggestion(suggestion);
  }, [dataset]);

  const addItem = useCallback(
    (item: CatalogItem, well: WellId) => {
      if (!modelWellAccepts(well, item).ok) return;
      const state = useBuilderStore.getState();
      if (well === 'dimension') state.addDimension(item.name);
      else state.addModelMetric(item.name);
      suggestAfter();
    },
    [suggestAfter],
  );

  const onDragStart = (event: DragStartEvent) => {
    const item = (event.active.data.current as { item?: CatalogItem } | undefined)?.item;
    setActiveItem(item ?? null);
  };

  const onDragEnd = (event: DragEndEvent) => {
    setActiveItem(null);
    const activeId = String(event.active.id);
    const overId = event.over ? String(event.over.id) : null;
    if (overId === null) return;

    // Row reorder inside one well: row:<well>:<id> over row:<well>:<id>.
    if (activeId.startsWith('row:') && overId.startsWith('row:')) {
      const [, activeWell, activeRow] = activeId.split(':');
      const [, overWell, overRow] = overId.split(':');
      if (activeWell !== overWell || activeRow === overRow) return;
      const state = useBuilderStore.getState();
      const rows =
        activeWell === 'dimension'
          ? state.draft.model.dimensions.map((d) => d.id)
          : state.draft.model.metrics.map((m) => m.id);
      const from = rows.indexOf(activeRow);
      const to = rows.indexOf(overRow);
      if (from === -1 || to === -1) return;
      if (activeWell === 'dimension') state.reorderDimensions(from, to);
      else state.reorderModelMetrics(from, to);
      return;
    }

    // Catalog chip dropped on a well (or on a row inside a well).
    if (!activeId.startsWith('cat:')) return;
    const item = (event.active.data.current as { item?: CatalogItem } | undefined)?.item;
    if (!item) return;
    const well: WellId | null = overId.startsWith('well:')
      ? (overId.slice(5) as WellId)
      : overId.startsWith('row:')
        ? (overId.split(':')[1] as WellId)
        : null;
    if (well === null) return;
    addItem(item, well);
  };

  const save = useCallback(() => {
    const state = useBuilderStore.getState();
    const { draft: current } = state;
    const scope = scopeOf('model', current);
    if (saving || scope === null || !isModelRunnable(current.model)) return;

    const payload: WidgetPayload = {
      name: current.name.trim() || t('untitled'),
      description: current.description.trim() === '' ? null : current.description.trim(),
      ...scope,
      kind: 'model',
      spec: draftSpec(current, 'model'),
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
      toast.error(errorText(error, t('save.failed')));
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
      const inEditable = Boolean(target?.closest('input, textarea, [contenteditable="true"]'));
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
      isDirty(useBuilderStore.getState()) && currentLocation.pathname !== nextLocation.pathname,
  );

  return (
    <div className="-m-4 flex min-h-0 flex-col sm:-m-6 lg:h-[calc(100%+3rem)]">
      <header className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-2">
        <h1 className="sr-only">{draft.name || t('untitled')}</h1>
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
        <Badge variant="secondary">{t('kinds.model')}</Badge>
        {(dirty || widgetUlid) && (
          <span role="status" className="text-xs text-muted-foreground">
            {t(dirty ? 'save.unsaved' : 'save.clean')}
          </span>
        )}
        <div className="ml-auto flex flex-wrap items-center gap-1">
          {widgetUlid && <WidgetMenu ulid={widgetUlid} />}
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
            title={canSave ? '⌘S' : t('save.addFieldsFirst')}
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
        onDragCancel={() => setActiveItem(null)}
      >
        <div className="grid min-h-0 flex-1 grid-cols-1 lg:grid-cols-[minmax(0,1fr)_360px]">
          <section className="flex min-h-[60vh] min-w-0 flex-col gap-2 p-4 lg:min-h-0">
            <VizTypeSwitcher columns={columns} />
            <Tabs
              value={tab === 'pages' && !isReport ? 'viz' : tab}
              onValueChange={(value) => setTab(value as typeof tab)}
              className="flex min-h-0 flex-1 flex-col"
            >
              <TabsList className="self-start">
                <TabsTrigger value="viz">{t('tabs.viz')}</TabsTrigger>
                <TabsTrigger value="data">{t('tabs.data')}</TabsTrigger>
                {isReport && <TabsTrigger value="pages">{t('tabs.pages')}</TabsTrigger>}
              </TabsList>
              <TabsContent value="viz" className="min-h-0 flex-1 data-[state=inactive]:hidden">
                <PreviewStage
                  preview={preview}
                  emptyDescriptionKey="preview.modelEmptyDescription"
                />
              </TabsContent>
              <TabsContent value="data" className="min-h-0 flex-1 data-[state=inactive]:hidden">
                <PreviewDataTab preview={preview} />
              </TabsContent>
              {isReport && (
                <TabsContent value="pages" className="min-h-0 flex-1 data-[state=inactive]:hidden">
                  <ReportPages enabled={preview.enabled} />
                </TabsContent>
              )}
            </Tabs>
            <SpecSummaryBar preview={preview} dataset={dataset} />
          </section>

          <BuilderInspector
            data={
              draft.model.written ? (
                <StepsNotice widgetUlid={widgetUlid} />
              ) : (
                <>
                  <ModelWells
                    dataset={dataset}
                    catalog={catalog}
                    activeItem={activeItem}
                    onAdd={addItem}
                  />
                  <PeriodGoalPanel dataset={dataset} />
                  <Accordion type="multiple">
                    <AccordionItem value="filters">
                      <AccordionTrigger>{t('panel.filters')}</AccordionTrigger>
                      <AccordionContent>
                        <ModelFiltersSection dataset={dataset} />
                      </AccordionContent>
                    </AccordionItem>
                  </Accordion>
                  <div className="h-96 min-h-0 border-t border-border pt-3">
                    <DataRail
                      dataset={dataset}
                      datasetLoading={datasetQuery.isPending && draft.model.datasetUlid !== null}
                      onAdd={addItem}
                    />
                  </div>
                </>
              )
            }
            visual={
              <div className="flex flex-col gap-4">
                <PreferencesPanel columns={preview.columns} preview={preview.block} />
                <ReportPanel columns={preview.columns} onStart={() => setTab('pages')} />
              </div>
            }
            interactions={
              <InteractionsSection
                kind="model"
                dimensionRefs={drillable(drawn)}
                metricRefs={drawn.valueCols}
                catalog={catalog}
                isInSteps={draft.model.written !== undefined}
              />
            }
          />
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
