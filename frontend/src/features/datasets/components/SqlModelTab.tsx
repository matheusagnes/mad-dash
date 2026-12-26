/**
 * SQL tab of the sql-mode model builder: connection select (create only —
 * edit shows the fixed connection in the page header), Monaco editor with
 * schema autocomplete, the params section and the probe flow:
 * "Executar / Detectar campos" (⌘↵) → POST /datasets/probe → sample grid
 * (≤20 rows, widgets' ResultsGrid) + field scaffold/merge via
 * applyProbeColumns. Probe 422s with details.missing/undeclared are merged
 * with the page-level save 422 into the params section highlights.
 */
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { askable, useDatasources } from '@/features/datasources/queries';
import { ResultsGrid } from '@/features/widgets/components/sql/ResultsGrid';
import { COLUMN_TYPES, type ColumnType, type SqlRunResult } from '@/features/widgets/types';
import { ApiError } from '@/lib/http';
import { useModelStore } from '../model-store';
import { useDatasetProbe, useModelSchema } from '../queries';
import { NativeSelect } from './NativeSelect';
import { SqlModelEditor } from './SqlModelEditor';
import { SqlParamsSection, type ParamsServerError } from './SqlParamsSection';

interface SqlModelTabProps {
  /** Edit mode: the connection is fixed — the select is hidden. */
  editing: boolean;
  /** Engine of the selected connection (placeholder walker + autocomplete). */
  engine: string | null;
  /** Save-time 422 param details from the page's server-error panel. */
  paramsServerError: ParamsServerError | null;
}

function stringArray(value: unknown): string[] {
  return Array.isArray(value)
    ? value.filter((entry): entry is string => typeof entry === 'string')
    : [];
}

export function SqlModelTab({ editing, engine, paramsServerError }: SqlModelTabProps) {
  const { t } = useTranslation('models');
  const dataSourceUlid = useModelStore((state) => state.dataSourceUlid);
  const sql = useModelStore((state) => state.definition.sql);
  const params = useModelStore((state) => state.definition.params);
  const setSql = useModelStore((state) => state.setSql);
  const declareParam = useModelStore((state) => state.declareParam);
  const setDataSource = useModelStore((state) => state.setDataSource);
  const applyProbeColumns = useModelStore((state) => state.applyProbeColumns);

  const datasourcesQuery = useDatasources();
  const schemaQuery = useModelSchema(dataSourceUlid);
  const probe = useDatasetProbe();

  const canRun = dataSourceUlid !== null && sql.trim() !== '';
  const run = () => {
    if (!canRun || probe.isPending) return;
    probe.mutate(
      {
        dataSourceUlid: dataSourceUlid as string,
        sql,
        ...(params.length > 0 ? { params } : {}),
      },
      { onSuccess: (result) => applyProbeColumns(result.data.columns) },
    );
  };

  // Probe-time placeholder 422 → same params highlights as the save 422.
  const probeParamsError = useMemo<ParamsServerError | null>(() => {
    if (!(probe.error instanceof ApiError)) return null;
    const missing = stringArray(probe.error.details?.missing);
    const undeclared = stringArray(probe.error.details?.undeclared);
    return missing.length > 0 || undeclared.length > 0 ? { missing, undeclared } : null;
  }, [probe.error]);

  const serverError = useMemo<ParamsServerError | null>(() => {
    if (!paramsServerError && !probeParamsError) return null;
    return {
      missing: [
        ...new Set([...(paramsServerError?.missing ?? []), ...(probeParamsError?.missing ?? [])]),
      ],
      undeclared: [
        ...new Set([
          ...(paramsServerError?.undeclared ?? []),
          ...(probeParamsError?.undeclared ?? []),
        ]),
      ],
    };
  }, [paramsServerError, probeParamsError]);

  const runResult = useMemo<SqlRunResult | null>(() => {
    if (!probe.data) return null;
    const { columns, rows } = probe.data.data;
    const meta = probe.data.meta;
    return {
      columns: columns.map((column) => ({
        name: column.name,
        type: (COLUMN_TYPES as readonly string[]).includes(column.type)
          ? (column.type as ColumnType)
          : 'string',
      })),
      rows,
      rowCount: typeof meta.rowCount === 'number' ? meta.rowCount : rows.length,
      execMs: typeof meta.execMs === 'number' ? meta.execMs : null,
      truncated: meta.truncated === true,
    };
  }, [probe.data]);

  return (
    <div className="flex flex-col gap-4">
      {!editing && (
        <label className="flex w-full max-w-xs flex-col gap-1 text-xs text-muted-foreground">
          {t('builder.datasource')}
          <NativeSelect
            value={dataSourceUlid ?? ''}
            onChange={(event) =>
              setDataSource(event.target.value === '' ? null : event.target.value)
            }
          >
            <option value="">{t('builder.pickDatasource')}</option>
            {askable(datasourcesQuery.data, 'sql').map((dataSource) => (
              <option key={dataSource.ulid} value={dataSource.ulid}>
                {dataSource.name}
              </option>
            ))}
          </NativeSelect>
        </label>
      )}

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_280px]">
        <SqlModelEditor
          value={sql}
          onChange={setSql}
          onRun={run}
          running={probe.isPending}
          canRun={canRun}
          error={probe.error}
          schema={schemaQuery.data?.schema ?? null}
          dataSourceUlid={dataSourceUlid}
          onValues={(values) => values.forEach(({ name, type }) => declareParam(name, type))}
        />
        <aside className="flex flex-col gap-2">
          <h3 className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
            {t('sqlTab.paramsTitle')}
          </h3>
          <SqlParamsSection engine={engine} serverError={serverError} />
        </aside>
      </div>

      {runResult && (
        <section className="flex flex-col gap-2">
          <h3 className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
            {t('sqlTab.results')}
          </h3>
          <ResultsGrid result={runResult} />
        </section>
      )}
    </div>
  );
}
