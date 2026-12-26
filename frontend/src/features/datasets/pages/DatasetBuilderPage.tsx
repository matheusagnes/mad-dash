/**
 * /models/new + /models/:ulid — the semantic model builder, two base modes
 * (creation-time choice via /models/new?mode=sql, locked afterwards — see
 * model-store):
 * - tables: ?tab= tables|joins|fields|segments|metrics|preview. Pick a datasource →
 *   choose tables (alias + primary) → joins (FK suggestions) → fields
 *   (include toggles + calculated) → named metrics → preview.
 * - sql: ?tab= sql|fields|segments|metrics|preview. Write the base SQL (+ :params) →
 *   probe ("Detectar campos") scaffolds the fields → metrics → preview.
 *
 * Save = client-side zod gate (mirror of engine/model, rendered in the
 * issues panel) then POST /datasets (create) or PATCH {name, description,
 * definition} (edit); the draft is projected to the wire definition of the
 * active mode (toWireDefinition). Server 422s (validation.failed /
 * dataset.invalid_expression / dataset.unknown_field) land in a readable
 * error panel; expression details also feed the calculated-field modal, and
 * placeholder-mismatch details (missing/undeclared) highlight the params
 * section of the SQL tab.
 */
import {
  ArrowLeft,
  Compass,
  History,
  ListChecks,
  Pencil,
  Plus,
  Redo2,
  Sparkles,
  Trash2,
  Undo2,
  Cable,
} from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router';
import { toast } from 'sonner';
import { useInsightActions } from '@/features/assistant/insights';
import { SearchFieldPicker } from '../components/SearchFieldPicker';
import { ModelMenu } from '@/features/history/SavedContentMenu';
import { useDatasetSaveGuard } from '@/features/lineage/components/DatasetSaveGuard';
import { LineagePanel } from '@/features/lineage/components/LineagePanel';
import { errorText } from '@/lib/error-text';
import { ApiError } from '@/lib/http';
import { ConvertButton } from '@/features/transforms/components/ConvertButton';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs';
import type { ExpressionIssue } from '../components/CalculatedFieldModal';
import { DatasetPreviewPane } from '../components/DatasetPreviewPane';
import { MaterializationPanel } from '../components/MaterializationPanel';
import { RollupPanel } from '../components/RollupPanel';
import { FieldList } from '../components/FieldList';
import { JoinEditor } from '../components/JoinEditor';
import { NamedMetricModal } from '../components/NamedMetricModal';
import { NativeSelect } from '../components/NativeSelect';
import { SegmentsSection } from '../components/SegmentsSection';
import { SqlFieldList } from '../components/SqlFieldList';
import { SqlModelTab } from '../components/SqlModelTab';
import type { ParamsServerError } from '../components/SqlParamsSection';
import { useMetadataMap } from '@/features/metadata/queries';
import { TablePicker } from '../components/TablePicker';
import { isModelDirty, toWireDefinition, useModelStore } from '../model-store';
import { useCreateDataset, useDataset, useModelSchema, useUpdateDataset } from '../queries';
import { askable, useDatasources } from '@/features/datasources/queries';
import { datasetDefinitionSchema, sqlDatasetDefinitionSchema } from '../schemas';
import { isCalculatedMetric, type DatasetMode, type NamedMetric } from '../types';

const TABLES_TABS = ['tables', 'joins', 'fields', 'segments', 'metrics', 'preview'] as const;
const SQL_TABS = ['sql', 'fields', 'segments', 'metrics', 'preview'] as const;
type Tab = (typeof TABLES_TABS)[number] | (typeof SQL_TABS)[number];

function stringArray(value: unknown): string[] {
  return Array.isArray(value)
    ? value.filter((entry): entry is string => typeof entry === 'string')
    : [];
}

function ServerErrorPanel({ error }: { error: ApiError }) {
  const { t } = useTranslation('models');
  const details = error.details ?? {};
  const line = typeof details.line === 'number' ? details.line : undefined;
  const col = typeof details.col === 'number' ? details.col : undefined;
  const rest = Object.entries(details).filter(([key]) => key !== 'line' && key !== 'col');
  return (
    <div
      role="alert"
      className="flex flex-col gap-2 rounded-lg border border-destructive/50 bg-destructive/5 p-4 text-sm"
    >
      <p className="font-medium text-destructive">{t('builder.serverErrorTitle')}</p>
      <p className="text-foreground">{errorText(error)}</p>
      <p className="font-mono text-xs text-muted-foreground">
        {error.code}
        {line !== undefined && ` · ${t('builder.expressionAt', { line, col: col ?? 1 })}`}
      </p>
      {rest.length > 0 && (
        <ul className="flex flex-col gap-1">
          {rest.map(([key, value]) => (
            <li key={key} className="flex gap-2 text-xs">
              <span className="shrink-0 font-mono text-muted-foreground">{key}</span>
              <span className="break-all text-foreground">
                {typeof value === 'string' ? value : JSON.stringify(value)}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function MetricsSection() {
  const { t } = useTranslation('models');
  const metrics = useModelStore((state) => state.definition.metrics);
  const ulid = useModelStore((state) => state.datasetUlid);
  const removeMetric = useModelStore((state) => state.removeMetric);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<NamedMetric | null>(null);

  return (
    <div className="flex flex-col gap-3">
      {metrics.length === 0 && (
        <p className="text-sm text-muted-foreground">{t('metricsTab.empty')}</p>
      )}
      <ul className="flex flex-col gap-1">
        {metrics.map((metric) => (
          <li
            key={metric.name}
            className="flex flex-wrap items-center gap-3 rounded-md border border-border px-3 py-2"
          >
            <span className="font-mono text-xs text-foreground">{metric.name}</span>
            <span className="text-sm text-muted-foreground">{metric.label}</span>
            {isCalculatedMetric(metric) ? (
              <code className="min-w-0 break-words text-xs text-muted-foreground">
                {metric.expression}
              </code>
            ) : (
              <Badge variant="secondary">
                {t(`metricsTab.aggs.${metric.agg}`)} · {metric.field}
              </Badge>
            )}
            {!isCalculatedMetric(metric) && (metric.filter?.length ?? 0) > 0 && (
              <Badge variant="outline">
                {t('metricsTab.conditions', { count: metric.filter?.length ?? 0 })}
              </Badge>
            )}
            <span className="ml-auto flex items-center gap-1">
              {ulid && (
                <Button variant="ghost" size="sm" asChild>
                  <Link
                    to={`/models/${ulid}/versions?name=${metric.name}`}
                    aria-label={t('metricsTab.history', { name: metric.name })}
                  >
                    <History aria-hidden className="h-4 w-4" />
                  </Link>
                </Button>
              )}
              <Button
                variant="ghost"
                size="sm"
                aria-label={t('metricsTab.edit', { name: metric.name })}
                onClick={() => {
                  setEditing(metric);
                  setModalOpen(true);
                }}
              >
                <Pencil aria-hidden className="h-4 w-4" />
              </Button>
              <Button
                variant="ghost"
                size="sm"
                aria-label={t('metricsTab.remove', { name: metric.name })}
                onClick={() => removeMetric(metric.name)}
              >
                <Trash2 aria-hidden className="h-4 w-4" />
              </Button>
            </span>
          </li>
        ))}
      </ul>
      <Button
        variant="outline"
        size="sm"
        className="self-start"
        onClick={() => {
          setEditing(null);
          setModalOpen(true);
        }}
      >
        <Plus aria-hidden className="h-4 w-4" />
        {t('namedMetric')}
      </Button>
      <NamedMetricModal open={modalOpen} onOpenChange={setModalOpen} initial={editing} />
    </div>
  );
}

export function DatasetBuilderPage() {
  const { ulid } = useParams<{ ulid: string }>();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const { t } = useTranslation('models');
  const { t: tCommon } = useTranslation('common');
  const { t: tAssistant } = useTranslation('assistant');
  const { t: tExplore } = useTranslation('explore');

  const mode = useModelStore((state) => state.mode);
  const tabs: readonly Tab[] = mode === 'sql' ? SQL_TABS : TABLES_TABS;
  const tabParam = searchParams.get('tab') ?? '';
  const tab: Tab = (tabs as readonly string[]).includes(tabParam)
    ? (tabParam as Tab)
    : mode === 'sql'
      ? 'sql'
      : 'tables';
  const setTab = (value: string) => {
    const next = new URLSearchParams(searchParams);
    next.set('tab', value);
    setSearchParams(next, { replace: true });
  };

  const hydrated = useModelStore((state) => state.hydrated);
  const storeUlid = useModelStore((state) => state.datasetUlid);
  const dataSourceUlid = useModelStore((state) => state.dataSourceUlid);
  const name = useModelStore((state) => state.name);
  const description = useModelStore((state) => state.description);
  const definition = useModelStore((state) => state.definition);
  const canUndo = useModelStore((state) => state.past.length > 0);
  const canRedo = useModelStore((state) => state.future.length > 0);
  const dirty = useModelStore((state) => isModelDirty(state));
  const init = useModelStore((state) => state.init);
  const setName = useModelStore((state) => state.setName);
  const setDescription = useModelStore((state) => state.setDescription);
  const setDataSource = useModelStore((state) => state.setDataSource);
  const undo = useModelStore((state) => state.undo);
  const redo = useModelStore((state) => state.redo);
  const markSaved = useModelStore((state) => state.markSaved);

  const datasetQuery = useDataset(ulid);
  const datasourcesQuery = useDatasources();
  const schemaQuery = useModelSchema(dataSourceUlid);
  // Table metadata for the whole connection, in ONE request: display names,
  // hidden columns and semantic types the pickers below render from. Advisory
  // presentation only — it never changes what a saved model queries.
  const metadataMap = useMetadataMap(dataSourceUlid ?? undefined).data?.map;
  const createMutation = useCreateDataset();
  const updateMutation = useUpdateDataset(ulid ?? '');

  const [clientIssues, setClientIssues] = useState<string[]>([]);
  const [serverError, setServerError] = useState<ApiError | null>(null);
  const insights = useInsightActions();

  // Create mode reads the chooser's pick from ?mode=sql; editing derives the
  // mode from the persisted definition (the URL param is ignored then).
  const modeParam: DatasetMode = searchParams.get('mode') === 'sql' ? 'sql' : 'tables';
  useEffect(() => {
    if (!ulid) {
      if (!hydrated || storeUlid !== null || mode !== modeParam) init({ mode: modeParam });
      return;
    }
    if (datasetQuery.data && storeUlid !== ulid) init({ dataset: datasetQuery.data });
  }, [ulid, datasetQuery.data, hydrated, storeUlid, mode, modeParam, init]);

  const expressionIssue = useMemo<ExpressionIssue | null>(() => {
    if (!serverError || serverError.code !== 'dataset.invalid_expression') return null;
    const details = serverError.details ?? {};
    return {
      message: typeof details.message === 'string' ? details.message : serverError.message,
      line: typeof details.line === 'number' ? details.line : undefined,
      col: typeof details.col === 'number' ? details.col : undefined,
      field: typeof details.field === 'string' ? details.field : undefined,
    };
  }, [serverError]);

  // Save-time placeholder mismatch (widget-style details) → params section.
  const paramsServerError = useMemo<ParamsServerError | null>(() => {
    const missing = stringArray(serverError?.details?.missing);
    const undeclared = stringArray(serverError?.details?.undeclared);
    return missing.length > 0 || undeclared.length > 0 ? { missing, undeclared } : null;
  }, [serverError]);

  const engine = ulid
    ? (datasetQuery.data?.dataSource.engine ?? null)
    : ((datasourcesQuery.data ?? []).find((entry) => entry.ulid === dataSourceUlid)?.engine ??
      null);
  // What a model of the lake reads is a copy already.
  const isOfTheLake = engine === 'lake';

  const withheld = Boolean(ulid && datasetQuery.data?.withheld);
  const saving = createMutation.isPending || updateMutation.isPending;

  const payload = () => ({
    name: name.trim(),
    description: description.trim() === '' ? null : description.trim(),
    definition: toWireDefinition(definition, mode),
  });
  // Widgets that would lose something or have other numbers are confirmed first.
  const saveGuard = useDatasetSaveGuard();
  function update(anyway: boolean) {
    updateMutation.mutate(
      { ...payload(), anyway },
      {
        onSuccess: () => {
          markSaved();
          toast.success(t('builder.saved'));
        },
        onError: (error) => {
          if (saveGuard.catches(error, () => update(true))) return;
          if (error instanceof ApiError) setServerError(error);
        },
      },
    );
  }

  const handleSave = () => {
    const issues: string[] = [];
    if (name.trim() === '') issues.push(t('validation.nameRequired'));
    if (!ulid && !dataSourceUlid) issues.push(t('builder.pickDatasource'));
    const wire = payload();
    const parsed = (
      mode === 'sql' ? sqlDatasetDefinitionSchema(t, engine) : datasetDefinitionSchema(t)
    ).safeParse(wire.definition);
    if (!parsed.success) {
      issues.push(
        ...parsed.error.issues.map((issue) =>
          issue.path.length > 0 ? `${issue.path.join('.')} — ${issue.message}` : issue.message,
        ),
      );
    }
    setClientIssues(issues);
    if (issues.length > 0) return;
    setServerError(null);

    if (ulid) {
      update(false);
    } else {
      createMutation.mutate(
        { ...wire, dataSourceUlid: dataSourceUlid as string },
        {
          onSuccess: (dataset) => {
            markSaved();
            toast.success(t('builder.created'));
            void navigate(`/models/${dataset.ulid}`, { replace: true });
          },
          onError: (error) => {
            if (error instanceof ApiError) setServerError(error);
          },
        },
      );
    }
  };

  if (ulid && datasetQuery.isError) {
    return (
      <div className="mx-auto flex w-full max-w-5xl flex-col items-start gap-4">
        <p role="alert" className="text-sm text-destructive">
          {t('builder.notFound')}
        </p>
        <Button variant="outline" asChild>
          <Link to="/models">{t('builder.back')}</Link>
        </Button>
      </div>
    );
  }

  if (!hydrated || (ulid && storeUlid !== ulid)) {
    return (
      <div className="mx-auto flex w-full max-w-5xl flex-col gap-4" aria-hidden>
        <Skeleton className="h-9 w-64" />
        <Skeleton className="h-40" />
      </div>
    );
  }

  const schemaTables = schemaQuery.data?.schema.tables;

  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-6">
      {withheld && (
        <p role="status" className="rounded-lg border p-3 text-sm">
          {tCommon('withheld')}
        </p>
      )}
      <header className="flex flex-col gap-4">
        <h1 className="sr-only">{name || t('new')}</h1>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="ghost" size="sm" asChild>
            <Link to="/models">
              <ArrowLeft aria-hidden className="h-4 w-4" />
              {t('builder.back')}
            </Link>
          </Button>
          <span className="ml-auto flex flex-wrap items-center gap-2">
            {ulid && <ModelMenu ulid={ulid} owner={datasetQuery.data?.owner} />}
            {ulid && (
              <Button variant="ghost" size="sm" asChild>
                <Link to={`/models/${ulid}/tests`}>
                  <ListChecks aria-hidden className="h-4 w-4" />
                  {t('builder.tests')}
                </Link>
              </Button>
            )}
            {dirty && <Badge variant="outline">{t('builder.unsaved')}</Badge>}
            {/* Same handoff as the card menu, and gated the same way: the
                explorer seeds from a ulid it has to be able to read back, so
                an unsaved model has nothing to hand over yet. */}
            {ulid && (
              <Button variant="outline" size="sm" asChild>
                <Link to={`/explore?model=${ulid}`}>
                  <Compass aria-hidden className="h-4 w-4" />
                  {tExplore('fromModel.action')}
                </Link>
              </Button>
            )}
            {ulid && datasetQuery.data && (
              <ConvertButton
                model={{ ulid, label: datasetQuery.data.name }}
                engine={datasetQuery.data.dataSource.engine}
              />
            )}
            {/* Auto-insights needs a PERSISTED model: the prompt hands the
                assistant a ulid it has to be able to read back. */}
            {ulid && (
              <Button
                variant="outline"
                size="sm"
                disabled={insights.busy}
                title={insights.busy ? tAssistant('insights.busy') : undefined}
                onClick={() => insights.analyzeDataset({ ulid, name })}
              >
                <Sparkles aria-hidden className="h-4 w-4" />
                {tAssistant('insights.dataset')}
              </Button>
            )}
            <Button
              variant="ghost"
              size="sm"
              aria-label={t('builder.undo')}
              disabled={!canUndo}
              onClick={undo}
            >
              <Undo2 aria-hidden className="h-4 w-4" />
            </Button>
            <Button
              variant="ghost"
              size="sm"
              aria-label={t('builder.redo')}
              disabled={!canRedo}
              onClick={redo}
            >
              <Redo2 aria-hidden className="h-4 w-4" />
            </Button>
            <Button onClick={handleSave} disabled={saving || withheld}>
              {saving ? t('builder.saving') : tCommon('save')}
            </Button>
          </span>
        </div>

        <div className="flex flex-wrap items-end gap-4">
          <label className="flex w-full max-w-sm flex-col gap-1 text-xs text-muted-foreground">
            {t('builder.nameLabel')}
            <Input
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder={t('builder.namePlaceholder')}
            />
          </label>
          <label className="flex w-full max-w-md flex-col gap-1 text-xs text-muted-foreground">
            {t('builder.descriptionLabel')}
            <Input
              value={description}
              onChange={(event) => setDescription(event.target.value)}
              placeholder={t('builder.descriptionPlaceholder')}
            />
          </label>
          {!ulid && mode === 'tables' ? (
            <label className="flex w-full max-w-xs flex-col gap-1 text-xs text-muted-foreground">
              {t('builder.datasource')}
              <NativeSelect
                value={dataSourceUlid ?? ''}
                onChange={(event) =>
                  setDataSource(event.target.value === '' ? null : event.target.value)
                }
              >
                <option value="">{t('builder.pickDatasource')}</option>
                {askable(datasourcesQuery.data, 'builder').map((dataSource) => (
                  <option key={dataSource.ulid} value={dataSource.ulid}>
                    {dataSource.name}
                  </option>
                ))}
              </NativeSelect>
            </label>
          ) : (
            datasetQuery.data && (
              <Badge variant="outline">
                {datasetQuery.data.dataSource.name} ·{' '}
                {t(`connections:engines.${datasetQuery.data.dataSource.engine}`)}
              </Badge>
            )
          )}
        </div>
        {datasetQuery.data && <SearchFieldPicker dataset={datasetQuery.data} />}
      </header>

      {clientIssues.length > 0 && (
        <div role="alert" className="rounded-lg border border-destructive/50 bg-destructive/5 p-4">
          <p className="text-sm font-medium text-destructive">{t('builder.issuesTitle')}</p>
          <ul className="mt-2 list-disc pl-5 text-sm text-foreground">
            {clientIssues.map((issue, index) => (
              <li key={index}>{issue}</li>
            ))}
          </ul>
        </div>
      )}

      {serverError && <ServerErrorPanel error={serverError} />}

      <Tabs value={tab} onValueChange={setTab}>
        {/* The triggers are ~520px of tabs; on a phone they scroll sideways
            inside their own strip instead of widening the page. */}
        <TabsList className="max-w-full justify-start overflow-x-auto">
          {tabs.map((value) => (
            <TabsTrigger key={value} value={value} className="shrink-0">
              {t(`tabs.${value}`)}
            </TabsTrigger>
          ))}
        </TabsList>
        {mode === 'sql' ? (
          <TabsContent value="sql" className="pt-4">
            <SqlModelTab
              editing={Boolean(ulid)}
              engine={engine}
              paramsServerError={paramsServerError}
            />
          </TabsContent>
        ) : (
          <>
            <TabsContent value="tables" className="pt-4">
              {dataSourceUlid === null ? (
                askable(datasourcesQuery.data, 'builder').length === 0 &&
                datasourcesQuery.isSuccess ? (
                  <EmptyState
                    icon={Cable}
                    title={t('browse:empty.title')}
                    action={
                      <Button asChild>
                        <Link to="/connections/new">{t('browse:empty.action')}</Link>
                      </Button>
                    }
                  />
                ) : (
                  <p className="text-sm text-muted-foreground">{t('tables.pickDatasourceFirst')}</p>
                )
              ) : (
                <TablePicker
                  schemaTables={schemaTables}
                  loading={schemaQuery.isPending}
                  error={schemaQuery.isError}
                  metadata={metadataMap}
                />
              )}
            </TabsContent>
            <TabsContent value="joins" className="pt-4">
              <JoinEditor schemaTables={schemaTables} />
            </TabsContent>
          </>
        )}
        <TabsContent value="fields" className="pt-4">
          {mode === 'sql' ? (
            <SqlFieldList expressionIssue={expressionIssue} />
          ) : (
            <FieldList schemaTables={schemaTables} expressionIssue={expressionIssue} />
          )}
        </TabsContent>
        <TabsContent value="segments" className="pt-4">
          <SegmentsSection />
        </TabsContent>
        <TabsContent value="metrics" className="pt-4">
          <MetricsSection />
        </TabsContent>
        <TabsContent value="preview" className="pt-4">
          <DatasetPreviewPane datasetUlid={ulid ?? null} onError={setServerError} />
        </TabsContent>
      </Tabs>

      {/* Persistence sits BELOW the builder tabs rather than inside them: it
          is a property of the saved model, not another step in defining it. */}
      {!isOfTheLake && <MaterializationPanel datasetUlid={ulid ?? ''} />}

      {/* Pre-aggregations sit right below persistence: same idea (store the
          answer instead of recomputing it), one level finer — and the panel
          leads with what the dashboards actually ask for. */}
      {!isOfTheLake && <RollupPanel datasetUlid={ulid ?? ''} />}

      {/* Governance: who reads this model today, before you change it. */}
      {ulid && <LineagePanel node={`dataset:${ulid}`} />}
      {saveGuard.dialog}
    </div>
  );
}
