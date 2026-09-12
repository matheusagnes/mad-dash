/**
 * Server state for /explore.
 *
 * The catalog comes from the caches the studio already fills — the model
 * detail query for a dataset source, the data source schema query for a table
 * source — so opening explore after browsing models costs zero requests.
 *
 * The RESULT deliberately does not live in TanStack Query: an ephemeral
 * question changes on every keystroke, and what it needs is a debouncing,
 * cancelling, memoizing runner (lib/preview-runner). `useExplorePreview`
 * wires that runner to React and nothing else.
 */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useDataset } from '@/features/datasets/queries';
import { datasourcesApi } from '@/features/datasources/api';
import { datasourceKeys } from '@/features/datasources/queries';
import { querySpecHash } from '@/features/widgets/lib/spec-hash';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import type { PreviewResult, ResultColumn } from '@/features/widgets/types';
import { exploreApi } from './api';
import {
  catalogColumns,
  catalogFromDataset,
  catalogFromTable,
  localizedTableCatalog,
} from './lib/catalog';
import { PreviewRunner, type RunnerState } from './lib/preview-runner';
import { isQuestionRunnable, previewSpec, questionKind } from './lib/question-spec';
import type { ExploreQuestion, ExploreSource } from './types';

/** Debounce window before a step edit becomes a request. */
export const PREVIEW_DEBOUNCE_MS = 350;

/**
 * The connection's introspection, on the SAME cache key the connections
 * screen and the model builder use — so a source picked here is usually free.
 * Nullable-safe: no connection means no request (the shared hook has no
 * `enabled` guard of its own).
 */
export function useExploreSchema(ulid: string | null) {
  return useQuery({
    queryKey: datasourceKeys.schema(ulid ?? ''),
    queryFn: () => datasourcesApi.schema(ulid as string),
    enabled: ulid !== null && ulid !== '',
    staleTime: 5 * 60_000,
  });
}

export interface ExploreCatalog {
  items: CatalogItem[];
  columns: ResultColumn[];
  /** Human name of the source (model name / table name). */
  sourceName: string | null;
  isPending: boolean;
  isError: boolean;
}

/** Fields + metrics of whichever source the question reads from. */
export function useExploreCatalog(source: ExploreSource): ExploreCatalog {
  const { t } = useTranslation('explore');
  const datasetQuery = useDataset(
    source.kind === 'dataset' ? (source.datasetUlid ?? undefined) : undefined,
  );
  const schemaQuery = useExploreSchema(source.kind === 'table' ? source.dataSourceUlid : null);

  return useMemo(() => {
    if (source.kind === 'dataset') {
      const items = catalogFromDataset(datasetQuery.data);
      return {
        items,
        columns: catalogColumns(items),
        sourceName: datasetQuery.data?.name ?? null,
        isPending: source.datasetUlid !== null && datasetQuery.isPending,
        isError: datasetQuery.isError,
      };
    }
    const table = schemaQuery.data?.schema.tables.find((t) => t.name === source.table);
    const items = table ? localizedTableCatalog(catalogFromTable(table), t) : [];
    return {
      items,
      columns: catalogColumns(items),
      sourceName: table?.name ?? null,
      isPending: source.dataSourceUlid !== null && schemaQuery.isPending,
      isError: schemaQuery.isError,
    };
  }, [
    t,
    source,
    datasetQuery.data,
    datasetQuery.isPending,
    datasetQuery.isError,
    schemaQuery.data,
    schemaQuery.isPending,
    schemaQuery.isError,
  ]);
}

export interface ExplorePreview extends RunnerState<PreviewResult> {
  /** Re-runs the current question, bypassing the memo (the refresh button). */
  refresh: () => void;
}

/**
 * The live result of a question. Every question change re-keys the runner on
 * the QUERY-AFFECTING spec hash, so a pure viz switch inside one family costs
 * nothing and undo/redo replays from memory.
 */
export function useExplorePreview(question: ExploreQuestion): ExplorePreview {
  const [state, setState] = useState<RunnerState<PreviewResult>>({
    status: 'idle',
    data: null,
    key: null,
    error: null,
  });
  const [nonce, setNonce] = useState(0);

  const runnerRef = useRef<PreviewRunner<PreviewResult> | null>(null);
  useEffect(() => {
    // Each effect setup owns a live runner. StrictMode replays setup/cleanup;
    // a runner created during render would stay disposed after that replay.
    const runner = new PreviewRunner<PreviewResult>({
      wait: PREVIEW_DEBOUNCE_MS,
      onChange: setState,
    });
    runnerRef.current = runner;
    return () => {
      runner.dispose();
      if (runnerRef.current === runner) runnerRef.current = null;
    };
  }, []);

  const runnable = isQuestionRunnable(question);
  const spec = useMemo(() => (runnable ? previewSpec(question) : null), [question, runnable]);
  const kind = questionKind(question);
  const { source } = question;

  // The key folds in the source and the query-affecting spec projection; the
  // nonce lets an explicit refresh miss the memo on purpose.
  const key = useMemo(() => {
    if (spec === null) return null;
    const scope =
      source.kind === 'dataset'
        ? `d:${source.datasetUlid}`
        : `t:${source.dataSourceUlid}/${source.table}`;
    return `${nonce}|${scope}|${kind}|${querySpecHash(spec)}`;
  }, [spec, source, kind, nonce]);

  useEffect(() => {
    if (spec === null || key === null) {
      runnerRef.current?.request(null, () => Promise.reject(new Error('unreachable')));
      return;
    }
    runnerRef.current?.request(key, (signal) =>
      exploreApi.preview(
        {
          kind,
          datasetUlid: source.kind === 'dataset' ? source.datasetUlid : null,
          dataSourceUlid: source.kind === 'table' ? source.dataSourceUlid : null,
          table: source.kind === 'table' ? source.table : null,
          spec,
        },
        signal,
      ),
    );
  }, [key, spec, kind, source]);

  const refresh = useCallback(() => setNonce((n) => n + 1), []);

  return { ...state, refresh };
}
