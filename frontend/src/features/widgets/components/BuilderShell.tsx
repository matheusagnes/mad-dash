/**
 * SQL analysis editor: result workspace and one task-based inspector.
 * Query execution, save validation, undo and navigation protection stay here.
 */
import { useCallback, useEffect, useRef, useState } from 'react';
import { Link, useBlocker, useNavigate } from 'react-router';
import { ArrowLeft, BellRing, TableProperties, Compass, Redo2, Save, Undo2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useShortcutAction } from '@/features/shortcuts/useShortcuts';
import { toast } from 'sonner';
import { IDENTIFIER_RE } from '@/features/datasets/lib/definition';
import { useDatasources } from '@/features/datasources/queries';
import { useMayDownload } from '@/features/downloads/api';
import { AlertsModal } from '@/features/notifications/components/AlertsModal';
import { OUTLETS_OPEN, OutletsModal } from '@/features/notifications/components/OutletsModal';
import { errorText } from '@/lib/error-text';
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
import { WidgetMenu } from '@/features/history/SavedContentMenu';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs';
import { draftIdentityHash, draftSpec, isDirty, useBuilderStore } from '../builder-store';
import {
  useBuilderSchema,
  useCreateWidget,
  useRunPart,
  useRunSql,
  useSqlRunResult,
  useUpdateWidget,
} from '../queries';
import { extractPlaceholders, paramNames } from '../lib/sql-params';
import type { Widget, WidgetPayload } from '../types';
import { InteractionsSection } from './interactions/InteractionsSection';
import { PreferencesPanel } from './prefs/PreferencesPanel';
import { PreviewDataTab, PreviewStage, useTierAPreview } from './PreviewStage';
import { BuilderInspector } from './BuilderInspector';
import { ReportPages } from './report/ReportPages';
import { ReportPanel } from './report/ReportPanel';
import { SchemaRail } from './SchemaRail';
import { SpecSummaryBar } from './SpecSummaryBar';
import { VizTypeSwitcher } from './VizTypeSwitcher';
import { ColumnMapper } from './sql/ColumnMapper';
import { ResultsGrid } from './sql/ResultsGrid';
import { SqlEditorPane } from './sql/SqlEditorPane';
import { SqlReads } from './sql/SqlReads';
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

  const [tab, setTab] = useState<'viz' | 'data' | 'sql' | 'pages'>(
    draft.sql.lastRunText === null ? 'sql' : 'viz',
  );
  const isReport = draft.display.type === 'table' && draft.display.report !== undefined;
  const [serverError, setServerError] = useState<ParamsServerError | null>(null);
  const [alertsOpen, setAlertsOpen] = useState(false);
  const [outletsOpen, setOutletsOpen] = useState(() =>
    new URLSearchParams(window.location.search).has(OUTLETS_OPEN),
  );
  const canSend = useMayDownload() && widgetUlid !== null && draft.display.type === 'table';
  const insertRef = useRef<(text: string) => void>(() => undefined);

  const datasources = useDatasources();
  const engine =
    (datasources.data ?? []).find((ds) => ds.ulid === draft.dataSourceUlid)?.engine ?? null;

  const runMutation = useRunSql(draft.dataSourceUlid);
  const partMutation = useRunPart(draft.dataSourceUlid);
  const runResult = useSqlRunResult(draft.dataSourceUlid, draft.sql.lastRunText);
  const schemaQuery = useBuilderSchema(draft.dataSourceUlid);
  const preview = useTierAPreview();
  const answered = runResult.data?.columns ?? preview.query.data?.columns ?? [];
  const columns = answered.map((column) => ({
    ...column,
    label: draft.sql.labels[column.name] ?? column.label,
  }));

  const create = useCreateWidget();
  const update = useUpdateWidget(widgetUlid ?? '');
  const saving = create.isPending || update.isPending;

  // Nobody can ask for a column like the one of `count(*)`.
  const unnamed = draft.sql.columns
    .map(({ name }) => name)
    .filter((name) => !IDENTIFIER_RE.test(name));
  const sqlDirty =
    draft.sql.lastRunText !== null && draft.sql.text.trim() !== draft.sql.lastRunText.trim();
  const canRun =
    draft.dataSourceUlid !== null &&
    draft.sql.text.trim() !== '' &&
    !runMutation.isPending &&
    !partMutation.isPending;
  const canSave =
    !saving && draft.dataSourceUlid !== null && draft.sql.lastRunText !== null && !sqlDirty;

  const run = useCallback(() => {
    const state = useBuilderStore.getState();
    const text = state.draft.sql.text;
    if (!state.draft.dataSourceUlid || text.trim() === '') return;
    partMutation.reset();
    runMutation.mutate(
      { sql: text, params: state.draft.params, reads: state.draft.sql.reads },
      {
        onSuccess: ({ columns: answered }) => {
          useBuilderStore.getState().markRun(text, answered);
          // History is no longer written here: the run itself was audited
          // server-side (`query_runs`), and QueryHistoryPanel reads it back
          // from /api/v1/query-runs. Writing a second, browser-local copy
          // would show every query twice — and only to this browser.
        },
      },
    );
  }, [runMutation, partMutation]);

  /** A part has only some of the names, and its answer is not the one of the chart. */
  const runPart = (part: string) => {
    const { params, sql, dataSourceUlid } = useBuilderStore.getState().draft;
    if (!dataSourceUlid) return;
    const used = new Set(extractPlaceholders(part, engine));
    runMutation.reset();
    partMutation.mutate({
      sql: part,
      params: params.filter((param) => paramNames(param).some((name) => used.has(name))),
      reads: sql.reads.filter((read) => used.has(read.name)),
    });
  };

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
      toast.error(errorText(error, t('save.failed')));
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
        <Badge variant="secondary">{t(`kinds.${kind}`)}</Badge>
        {(dirty || widgetUlid) && (
          <span role="status" className="text-xs text-muted-foreground">
            {t(dirty ? 'save.unsaved' : 'save.clean')}
          </span>
        )}
        <div className="ml-auto flex flex-wrap items-center gap-1">
          {widgetUlid && <WidgetMenu ulid={widgetUlid} />}
          {widgetUlid !== null &&
            (dirty || sqlDirty || draft.sql.columns.length === 0 ? (
              <Button variant="outline" size="sm" disabled title={t('explore.saveFirst')}>
                <Compass aria-hidden className="h-4 w-4" />
                {t('explore.action')}
              </Button>
            ) : (
              <Button variant="outline" size="sm" asChild>
                <Link to={`/explore?question=${widgetUlid}`}>
                  <Compass aria-hidden className="h-4 w-4" />
                  {t('explore.action')}
                </Link>
              </Button>
            ))}
          {/* Alerts need a PERSISTED widget to hang off — hidden until saved. */}
          {widgetUlid !== null && (
            <Button variant="outline" size="sm" onClick={() => setAlertsOpen(true)}>
              <BellRing aria-hidden className="h-4 w-4" />
              {t('notifications:alerts.button')}
            </Button>
          )}
          {canSend && (
            <Button variant="outline" size="sm" onClick={() => setOutletsOpen(true)}>
              <TableProperties aria-hidden className="h-4 w-4" />
              {t('notifications:outlets.button')}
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
            title={canSave ? '⌘S' : sqlDirty ? t('save.runFirstChanged') : t('save.runFirst')}
          >
            <Save aria-hidden className="h-4 w-4" />
            {saving ? t('save.saving') : t('save.action')}
          </Button>
        </div>
      </header>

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
              <TabsTrigger value="sql">{t('tabs.sql')}</TabsTrigger>
            </TabsList>
            <TabsContent value="viz" className="min-h-0 flex-1 data-[state=inactive]:hidden">
              <PreviewStage preview={preview} onGoToSql={() => setTab('sql')} />
            </TabsContent>
            <TabsContent value="data" className="min-h-0 flex-1 data-[state=inactive]:hidden">
              <PreviewDataTab preview={preview} />
            </TabsContent>
            {isReport && (
              <TabsContent value="pages" className="min-h-0 flex-1 data-[state=inactive]:hidden">
                <ReportPages enabled={preview.enabled} />
              </TabsContent>
            )}
            <TabsContent
              value="sql"
              forceMount
              className="flex min-h-0 flex-1 flex-col gap-2 data-[state=inactive]:hidden"
            >
              <div className="min-h-[180px] flex-1">
                <SqlEditorPane
                  value={draft.sql.text}
                  onChange={(text) => store.setSqlText(text)}
                  onRun={(part) => (part === undefined ? run() : runPart(part))}
                  running={runMutation.isPending || partMutation.isPending}
                  dirty={sqlDirty}
                  canRun={canRun}
                  error={runMutation.error ?? partMutation.error}
                  schema={schemaQuery.data?.schema ?? null}
                  registerInsert={(fn) => {
                    insertRef.current = fn;
                  }}
                  dataSourceUlid={draft.dataSourceUlid}
                  onValues={(values) => {
                    const { params, sql } = useBuilderStore.getState().draft;
                    const taken = new Set([...params, ...sql.reads].map(({ name }) => name));
                    store.setParams([
                      ...params,
                      ...values
                        .filter(({ name }) => !taken.has(name))
                        .map(({ name, type, label }) => ({
                          name,
                          label,
                          kind: 'search' as const,
                          type,
                          default: null,
                        })),
                    ]);
                  }}
                />
              </div>
              {partMutation.data ? (
                <section
                  aria-label={t('sql.partResult')}
                  className="flex max-h-[45%] min-h-0 flex-col gap-1 overflow-hidden"
                >
                  <div className="flex items-center gap-2 text-xs text-muted-foreground">
                    <span role="status">{t('sql.partResult')}</span>
                    <Button
                      variant="ghost"
                      size="sm"
                      className="h-6 px-2 text-xs"
                      onClick={() => partMutation.reset()}
                    >
                      {t('sql.closePart')}
                    </Button>
                  </div>
                  <ResultsGrid result={partMutation.data} />
                </section>
              ) : (
                runResult.data && (
                  <div className="flex max-h-[45%] min-h-0 flex-col gap-1 overflow-hidden">
                    {unnamed.length > 0 && (
                      <p className="text-xs text-muted-foreground">
                        {t('explore.unnamed', { count: unnamed.length, names: unnamed.join(', ') })}
                      </p>
                    )}
                    <ResultsGrid result={runResult.data} />
                  </div>
                )
              )}
            </TabsContent>
          </Tabs>
          <SpecSummaryBar preview={preview} />
        </section>

        <BuilderInspector
          data={
            <>
              <ColumnMapper columns={columns} />
              <SqlReads
                engine={engine}
                onInsert={(text) => {
                  insertRef.current(text);
                  setTab('sql');
                }}
              />
              <div className="h-80 min-h-0 border-t border-border pt-3">
                <SchemaRail
                  dataSourceUlid={draft.dataSourceUlid}
                  onSelectDataSource={(ulid) => store.setDataSource(ulid)}
                  onInsert={(text) => {
                    insertRef.current(text);
                    setTab('sql');
                  }}
                />
              </div>
            </>
          }
          visual={
            <div className="flex flex-col gap-4">
              <PreferencesPanel columns={preview.columns} preview={preview.block} />
              <ReportPanel columns={preview.columns} onStart={() => setTab('pages')} />
            </div>
          }
          interactions={
            <>
              <Accordion type="multiple" defaultValue={['params']}>
                <AccordionItem value="params">
                  <AccordionTrigger>{t('panel.params')}</AccordionTrigger>
                  <AccordionContent>
                    <WidgetParamsSection engine={engine} serverError={serverError} />
                  </AccordionContent>
                </AccordionItem>
              </Accordion>
              <InteractionsSection kind="sql" />
            </>
          }
        />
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

      {/* Alerts discover their metrics from the saved analysis, independently of unsaved edits. */}
      {outletsOpen && canSend && (
        <OutletsModal
          widgetUlid={widgetUlid}
          widgetName={draft.name}
          onOpenChange={setOutletsOpen}
        />
      )}
      {alertsOpen && widgetUlid !== null && (
        <AlertsModal
          open={alertsOpen}
          onOpenChange={setAlertsOpen}
          widgetUlid={widgetUlid}
          widgetName={draft.name}
        />
      )}
    </div>
  );
}
