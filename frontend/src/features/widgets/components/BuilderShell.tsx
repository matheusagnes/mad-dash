/**
 * BuilderShell — the 3-pane widget builder (SQL kind).
 *
 *   left 264px   datasource picker + schema rail (click inserts into editor)
 *   center       VizTypeSwitcher · tabs Visualização/Dados/SQL · summary bar
 *   right 340px  accordion: Dados (wells) · Preferências · Parâmetros
 *
 * Owns the run/save mutations, keyboard shortcuts (⌘S save, ⌘Z/⇧⌘Z
 * undo/redo, ⌘↵ run), the navigation blocker on dirty state, and maps a
 * save-time 422 widget.invalid_spec onto the params section.
 *
 * LAYOUT. The three panes need 264 + 340px of chrome, so they only exist
 * from `lg` up; below it the shell STACKS into one column (rail, canvas,
 * panel) and grows with its content, letting the studio's own scroller take
 * over. Authoring on a phone is not a goal — the point is that a builder
 * opened on one is readable and scrollable instead of 206px wider than the
 * viewport.
 */
import { useCallback, useEffect, useRef, useState } from 'react';
import { Link, useBlocker, useNavigate } from 'react-router';
import { ArrowLeft, BellRing, Redo2, Save, Undo2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useShortcutAction } from '@/features/shortcuts/useShortcuts';
import { toast } from 'sonner';
import { useDatasources } from '@/features/datasources/queries';
import { AlertsModal } from '@/features/notifications/components/AlertsModal';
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
  useBuilderStore,
} from '../builder-store';
import {
  useBuilderSchema,
  useCreateWidget,
  useRunSql,
  useSqlRunResult,
  useUpdateWidget,
} from '../queries';
import type { Widget, WidgetPayload } from '../types';
import { InteractionsSection } from './interactions/InteractionsSection';
import { PreferencesPanel } from './prefs/PreferencesPanel';
import { PreviewDataTab, PreviewStage, useTierAPreview } from './PreviewStage';
import { SchemaRail } from './SchemaRail';
import { SpecSummaryBar } from './SpecSummaryBar';
import { VizTypeSwitcher } from './VizTypeSwitcher';
import { ColumnMapper } from './sql/ColumnMapper';
import { ResultsGrid } from './sql/ResultsGrid';
import { SqlEditorPane } from './sql/SqlEditorPane';
import { WidgetParamsSection, type ParamsServerError } from './params/WidgetParamsSection';
import './builder.css';

export function BuilderShell() {
  const { t } = useTranslation('builder');
  const { t: tOnboarding } = useTranslation('onboarding');
  const navigate = useNavigate();
  const store = useBuilderStore();
  const draft = useBuilderStore((s) => s.draft);
  const widgetUlid = useBuilderStore((s) => s.widgetUlid);
  const kind = useBuilderStore((s) => s.kind);
  const dirty = useBuilderStore((s) => isDirty(s));
  const canUndo = useBuilderStore((s) => s.past.length > 0);
  const canRedo = useBuilderStore((s) => s.future.length > 0);

  const [tab, setTab] = useState<'viz' | 'data' | 'sql'>(
    draft.sql.lastRunText === null ? 'sql' : 'viz',
  );
  const [serverError, setServerError] = useState<ParamsServerError | null>(null);
  const [alertsOpen, setAlertsOpen] = useState(false);
  const insertRef = useRef<(text: string) => void>(() => undefined);

  const datasources = useDatasources();
  const engine =
    (datasources.data ?? []).find((ds) => ds.ulid === draft.dataSourceUlid)?.engine ?? null;

  const runMutation = useRunSql(draft.dataSourceUlid);
  const runResult = useSqlRunResult(draft.dataSourceUlid, draft.sql.lastRunText);
  const schemaQuery = useBuilderSchema(draft.dataSourceUlid);
  const preview = useTierAPreview();
  const columns = runResult.data?.columns ?? preview.query.data?.columns ?? [];

  const create = useCreateWidget();
  const update = useUpdateWidget(widgetUlid ?? '');
  const saving = create.isPending || update.isPending;

  const sqlDirty =
    draft.sql.lastRunText !== null && draft.sql.text.trim() !== draft.sql.lastRunText.trim();
  const canRun =
    draft.dataSourceUlid !== null && draft.sql.text.trim() !== '' && !runMutation.isPending;
  const canSave =
    !saving &&
    draft.dataSourceUlid !== null &&
    draft.sql.lastRunText !== null &&
    !sqlDirty;

  const run = useCallback(() => {
    const state = useBuilderStore.getState();
    const text = state.draft.sql.text;
    if (!state.draft.dataSourceUlid || text.trim() === '') return;
    const params = Object.fromEntries(
      state.draft.params
        .filter((p) => p.default !== null && p.default !== undefined)
        .map((p) => [p.name, p.default]),
    );
    runMutation.mutate(
      { sql: text, params },
      {
        onSuccess: () => {
          useBuilderStore.getState().markRun(text);
          // History is no longer written here: the run itself was audited
          // server-side (`query_runs`), and QueryHistoryPanel reads it back
          // from /api/v1/query-runs. Writing a second, browser-local copy
          // would show every query twice — and only to this browser.
        },
      },
    );
  }, [runMutation]);

  const save = useCallback(() => {
    const state = useBuilderStore.getState();
    const { draft: current } = state;
    if (saving || current.dataSourceUlid === null || current.sql.lastRunText === null) return;
    if (current.sql.text.trim() !== current.sql.lastRunText.trim()) return;

    const payload: WidgetPayload = {
      name: current.name.trim() || t('untitled'),
      description: current.description.trim() === '' ? null : current.description.trim(),
      dataSourceUlid: current.dataSourceUlid,
      kind: 'sql',
      spec: draftSpec(current),
    };
    const savedHash = draftIdentityHash({ kind: state.kind, draft: current });

    const onSuccess = (widget: Widget) => {
      setServerError(null);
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
      if (error instanceof ApiError && error.code === 'widget.invalid_spec') {
        const missing = Array.isArray(error.details?.missing)
          ? (error.details.missing as string[])
          : [];
        const undeclared = Array.isArray(error.details?.undeclared)
          ? (error.details.undeclared as string[])
          : [];
        if (missing.length > 0 || undeclared.length > 0) setServerError({ missing, undeclared });
      }
      toast.error(
        error instanceof ApiError ? error.message : t('save.failed'),
      );
    };

    if (state.widgetUlid !== null) update.mutate(payload, { onSuccess, onError });
    else create.mutate(payload, { onSuccess, onError });
  }, [create, update, saving, navigate, t, tOnboarding]);

  // ⌘S is claimed through the studio's keyboard layer, so the cheat sheet can
  // say it works HERE instead of listing a binding it cannot see.
  useShortcutAction('save', save);

  // ⌘Z/⇧⌘Z undo/redo · ⌘↵ run (Monaco owns them while focused).
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      const mod = event.metaKey || event.ctrlKey;
      if (!mod) return;
      const target = event.target as HTMLElement | null;
      const inEditable = Boolean(
        target?.closest('input, textarea, [contenteditable="true"], .monaco-editor'),
      );
      if (event.key === 'Enter' && !target?.closest('.monaco-editor')) {
        event.preventDefault();
        run();
      } else if (event.key.toLowerCase() === 'z' && !inEditable) {
        event.preventDefault();
        if (event.shiftKey) useBuilderStore.getState().redo();
        else useBuilderStore.getState().undo();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [run]);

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
        <Badge variant="secondary">{t(`kinds.${kind}`)}</Badge>
        {dirty && (
          <span className="text-xs text-muted-foreground">{t('save.unsaved')}</span>
        )}
        <div className="ml-auto flex items-center gap-1">
          {/* Alerts need a PERSISTED widget to hang off — hidden until saved. */}
          {widgetUlid !== null && (
            <Button variant="outline" size="sm" onClick={() => setAlertsOpen(true)}>
              <BellRing aria-hidden className="h-4 w-4" />
              {t('notifications:alerts.button')}
            </Button>
          )}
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
            title={
              canSave ? '⌘S' : sqlDirty ? t('save.runFirstChanged') : t('save.runFirst')
            }
          >
            <Save aria-hidden className="h-4 w-4" />
            {saving ? t('save.saving') : t('save.action')}
          </Button>
        </div>
      </header>

      <div className="grid min-h-0 flex-1 grid-cols-1 lg:grid-cols-[264px_minmax(0,1fr)_340px]">
        <aside className="min-h-0 border-b border-border p-3 lg:border-b-0 lg:border-r">
          <SchemaRail
            dataSourceUlid={draft.dataSourceUlid}
            onSelectDataSource={(ulid) => store.setDataSource(ulid)}
            onInsert={(text) => insertRef.current(text)}
          />
        </aside>

        <section className="flex min-h-[60vh] min-w-0 flex-col gap-2 p-4 lg:min-h-0">
          <VizTypeSwitcher columns={columns} />
          <Tabs
            value={tab}
            onValueChange={(value) => setTab(value as typeof tab)}
            className="flex min-h-0 flex-1 flex-col"
          >
            <TabsList className="self-start">
              <TabsTrigger value="viz">{t('tabs.viz')}</TabsTrigger>
              <TabsTrigger value="data">{t('tabs.data')}</TabsTrigger>
              <TabsTrigger value="sql">{t('tabs.sql')}</TabsTrigger>
            </TabsList>
            <TabsContent value="viz" className="min-h-0 flex-1 data-[state=inactive]:hidden">
              <PreviewStage preview={preview} onGoToSql={() => setTab('sql')} />
            </TabsContent>
            <TabsContent value="data" className="min-h-0 flex-1 data-[state=inactive]:hidden">
              <PreviewDataTab preview={preview} />
            </TabsContent>
            <TabsContent
              value="sql"
              forceMount
              className="flex min-h-0 flex-1 flex-col gap-2 data-[state=inactive]:hidden"
            >
              <div className="min-h-[180px] flex-1">
                <SqlEditorPane
                  value={draft.sql.text}
                  onChange={(text) => store.setSqlText(text)}
                  onRun={run}
                  running={runMutation.isPending}
                  dirty={sqlDirty}
                  canRun={canRun}
                  error={runMutation.error}
                  schema={schemaQuery.data?.schema ?? null}
                  registerInsert={(fn) => {
                    insertRef.current = fn;
                  }}
                  dataSourceUlid={draft.dataSourceUlid}
                />
              </div>
              {runResult.data && (
                <div className="max-h-[45%] min-h-0 overflow-hidden">
                  <ResultsGrid result={runResult.data} />
                </div>
              )}
            </TabsContent>
          </Tabs>
          <SpecSummaryBar preview={preview} />
        </section>

        <aside className="min-h-0 border-t border-border p-3 lg:overflow-y-auto lg:border-l lg:border-t-0">
          <Accordion type="multiple" defaultValue={['data', 'prefs', 'params']}>
            <AccordionItem value="data">
              <AccordionTrigger>{t('panel.data')}</AccordionTrigger>
              <AccordionContent>
                <ColumnMapper columns={columns} />
              </AccordionContent>
            </AccordionItem>
            <AccordionItem value="prefs">
              <AccordionTrigger>{t('panel.prefs')}</AccordionTrigger>
              <AccordionContent>
                <PreferencesPanel columns={preview.columns} preview={preview.block} />
              </AccordionContent>
            </AccordionItem>
            <AccordionItem value="params">
              <AccordionTrigger>{t('panel.params')}</AccordionTrigger>
              <AccordionContent>
                <WidgetParamsSection engine={engine} serverError={serverError} />
              </AccordionContent>
            </AccordionItem>
            <AccordionItem value="interactions">
              <AccordionTrigger>{t('panel.interactions')}</AccordionTrigger>
              <AccordionContent>
                <InteractionsSection kind="sql" />
              </AccordionContent>
            </AccordionItem>
          </Accordion>
        </aside>
      </div>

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

      {/* Mounted only while open. The last run's columns become the metric
          options — exactly the names the server will look for. */}
      {alertsOpen && widgetUlid !== null && (
        <AlertsModal
          open={alertsOpen}
          onOpenChange={setAlertsOpen}
          widgetUlid={widgetUlid}
          widgetName={draft.name}
          columns={columns.map((column) => column.name)}
        />
      )}
    </div>
  );
}
