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
import { queryOptions, useQueries, useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useDataset } from '@/features/datasets/queries';
import { datasourcesApi } from '@/features/datasources/api';
import { datasourceKeys } from '@/features/datasources/queries';
import { querySpecHash, specHash } from '@/features/widgets/lib/spec-hash';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import type { PreviewResult, QuestionSource, ResultColumn } from '@/features/widgets/types';
import { exploreApi } from './api';
import {
  catalogColumns,
  catalogFromDataset,
  catalogFromTable,
  localizedTableCatalog,
} from './lib/catalog';
import { PreviewRunner, type RunnerState } from './lib/preview-runner';
import { isQuestionRunnable, previewSpec, questionKind, saveSpec } from './lib/question-spec';
import { sourceItems, sourceKey, stageCatalogs, type SourceFields } from './lib/stages';
import { isJoinStep, namedSource, type ExploreQuestion, type ExploreSource } from './types';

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

/** The name and the fields of something that a question can read. */
const described = (source: QuestionSource, dataSource: string | null) =>
  queryOptions({
    queryKey: ['explore', 'source', sourceKey(source), source.table ? dataSource : null] as const,
    queryFn: () => exploreApi.source(source, dataSource),
    staleTime: 60_000,
    retry: false,
  });

export const useQuestionSource = (source: QuestionSource | null, dataSource: string | null) =>
  useQuery({ ...described(source ?? {}, dataSource), enabled: source !== null });

export const useSuggestedJoins = (source: QuestionSource, dataSource: string | null) =>
  useQuery({
    queryKey: ['explore', 'joins', sourceKey(source), source.table ? dataSource : null] as const,
    queryFn: () => exploreApi.joins(source, dataSource),
    staleTime: 60_000,
    retry: false,
  });

/** What each step of the chain can name, with the fields that it joins as they arrive. */
export function useStageCatalogs(
  question: ExploreQuestion,
  { items, dataSourceUlid }: Pick<ExploreCatalog, 'items' | 'dataSourceUlid'>,
): CatalogItem[][] {
  const { source, steps } = question;
  const joins = useMemo(
    () => [...new Map(steps.filter(isJoinStep).map(({ join }) => [sourceKey(join.source), join]))],
    [steps],
  );
  const answers = useQueries({
    queries: joins.map(([, join]) => ({
      ...described(join.source, dataSourceUlid),
      enabled: !join.source.table || dataSourceUlid !== null,
    })),
    combine: (results) => results.map((result) => result.data),
  });
  return useMemo(() => {
    const fields: SourceFields = Object.fromEntries(
      joins.map(([key], at) => [key, answers[at]?.fields]),
    );
    return stageCatalogs({ source, steps }, items, fields);
  }, [source, steps, items, joins, answers]);
}

export interface ExploreCatalog {
  /** The connection, which is the only one that the question can read. */
  dataSourceUlid: string | null;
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
  const questionQuery = useQuestionSource(
    source.kind === 'question' ? namedSource(source) : null,
    source.dataSourceUlid,
  );

  return useMemo(() => {
    if (source.kind === 'question') {
      const items = sourceItems(questionQuery.data?.fields ?? []);
      return {
        items,
        dataSourceUlid: source.dataSourceUlid,
        columns: catalogColumns(items),
        sourceName: questionQuery.data?.name ?? null,
        isPending: questionQuery.isPending,
        isError: questionQuery.isError,
      };
    }
    if (source.kind === 'dataset') {
      const items = catalogFromDataset(datasetQuery.data);
      return {
        items,
        dataSourceUlid: datasetQuery.data?.dataSource.ulid ?? null,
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
      dataSourceUlid: source.dataSourceUlid,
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
    questionQuery.data,
    questionQuery.isPending,
    questionQuery.isError,
    schemaQuery.data,
    schemaQuery.isPending,
    schemaQuery.isError,
  ]);
}

/** Where a question reads from, as the server takes it. */
const placeOf = (source: ExploreSource) => ({
  datasetUlid: source.kind === 'dataset' ? source.datasetUlid : null,
  dataSourceUlid: source.kind === 'dataset' ? null : source.dataSourceUlid,
  table: source.kind === 'table' ? source.table : null,
});

/** The SQL of the question, as it is now. */
export function useWrittenSql(question: ExploreQuestion) {
  const spec = saveSpec(question);
  return useQuery({
    queryKey: ['explore', 'sql', placeOf(question.source), specHash(spec)] as const,
    queryFn: () =>
      exploreApi.sql({ kind: questionKind(question), ...placeOf(question.source), spec }),
    // The model may have changed since, and so may the day.
    staleTime: 0,
    retry: false,
  });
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
        : `${source.kind}:${source.dataSourceUlid}/${source.table}`;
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
          ...placeOf(source),
          spec,
        },
        signal,
      ),
    );
  }, [key, spec, kind, source]);

  const refresh = useCallback(() => setNonce((n) => n + 1), []);

  return { ...state, refresh };
}
