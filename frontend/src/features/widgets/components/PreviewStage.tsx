/**
 * 2-tier live preview.
 *
 * Tier A (query changed): POST /widgets/preview keyed on the QUERY-AFFECTING
 * spec hash, debounced 400ms — except when the target hash is already cached
 * (undo/redo), which switches instantly. keepPreviousData + a 2px progress
 * bar + 70% opacity while fetching: the chart NEVER blanks.
 *
 * Tier B (display-only edit): applyDisplay() on the cached block — zero
 * network. SQL kind: the preview only arms after the first successful run
 * with a sufficient mapping.
 *
 * Pivot kind is Tier A ONLY (v1): every pivot edit (zones, options, filters)
 * re-queries — options change server-computed totals and nothing in the spec
 * is display-only yet — so the cached block renders as-is (no applyDisplay,
 * which would strip the server-emitted title against the unused draft style).
 */
import { useEffect, useMemo, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { TableProperties } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { debounce } from '@/lib/debounce';
import { ApiError, errorKey } from '@/lib/http';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { blockToRows } from '@/shared/blocks/blockToRows';
import type { Block } from '@/shared/blocks/types';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { draftSpec, isModelRunnable, isPivotRunnable, useBuilderStore } from '../builder-store';
import { applyDisplay } from '../lib/apply-display';
import { querySpecHash } from '../lib/spec-hash';
import { mappingSatisfies } from '../lib/spec-map';
import { useWidgetPreview, widgetKeys } from '../queries';
import type { PreviewResult, ResultColumn } from '../types';

export interface TierAPreview {
  query: ReturnType<typeof useWidgetPreview>;
  enabled: boolean;
  /** The block after Tier B application (null before the first result). */
  block: Block | null;
  /** Result columns behind the block — what the preferences panel offers as
   *  groupable / summable columns for a table ([] before the first result). */
  columns: ResultColumn[];
}

/** Single Tier A subscription for the whole builder (call once, share). */
export function useTierAPreview(): TierAPreview {
  const queryClient = useQueryClient();
  const kind = useBuilderStore((s) => s.kind);
  const draft = useBuilderStore((s) => s.draft);

  const spec = useMemo(() => draftSpec(draft, kind), [draft, kind]);
  const targetHash = useMemo(() => querySpecHash(spec), [spec]);

  const scopeUlid =
    kind === 'pivot'
      ? draft.pivot.datasetUlid
      : kind === 'model'
        ? draft.model.datasetUlid
        : draft.dataSourceUlid;
  const enabled =
    kind === 'pivot'
      ? draft.pivot.datasetUlid !== null && isPivotRunnable(draft.pivot)
      : kind === 'model'
        ? draft.model.datasetUlid !== null && isModelRunnable(draft.model)
        : draft.sql.lastRunText !== null &&
          draft.dataSourceUlid !== null &&
          mappingSatisfies(draft.display.type, draft.mapping);

  // Debounced hash: the queryKey trails the draft by 400ms while typing…
  const [debouncedHash, setDebouncedHash] = useState(targetHash);
  useEffect(() => {
    const apply = debounce((hash: string) => setDebouncedHash(hash), 400);
    apply(targetHash);
    return () => apply.cancel();
  }, [targetHash]);

  // …but jumps immediately when the target result is already cached
  // (undo/redo replays hit the cache with zero delay and zero network).
  const targetCached =
    queryClient.getQueryData(widgetKeys.preview(scopeUlid ?? '', targetHash)) !== undefined;
  const effectiveHash = targetCached ? targetHash : debouncedHash;

  const query = useWidgetPreview({
    kind,
    dataSourceUlid: draft.dataSourceUlid,
    datasetUlid: kind === 'pivot' ? draft.pivot.datasetUlid : draft.model.datasetUlid,
    spec,
    queryHash: effectiveHash,
    enabled,
  });

  const data = query.data as PreviewResult | undefined;
  // Pivot: Tier A only — render the server block untouched (see docblock).
  const block = useMemo(
    () => (data ? (kind === 'pivot' ? data.block : applyDisplay(data.block, draft.display)) : null),
    [data, draft.display, kind],
  );

  return { query, enabled, block, columns: data?.columns ?? EMPTY_COLUMNS };
}

/** Stable identity so `columns` never re-triggers a memo on its own. */
const EMPTY_COLUMNS: ResultColumn[] = [];

export function PreviewStage({
  preview,
  onGoToSql,
  emptyDescriptionKey,
}: {
  preview: TierAPreview;
  /** SQL kind: the empty state's "go write SQL" action. */
  onGoToSql?: () => void;
  /** Overrides the empty-state copy (model kind has no SQL to go to). */
  emptyDescriptionKey?: string;
}) {
  const { t } = useTranslation('builder');
  const { t: tErrors } = useTranslation('errors');
  const { query, enabled, block } = preview;

  if (!enabled && block === null) {
    return (
      <EmptyState
        icon={TableProperties}
        title={t('preview.emptyTitle')}
        description={t(emptyDescriptionKey ?? 'preview.emptyDescription')}
        action={
          onGoToSql !== undefined ? (
            <Button onClick={onGoToSql}>{t('preview.goToSql')}</Button>
          ) : undefined
        }
      />
    );
  }

  const error = query.error instanceof ApiError ? query.error : null;
  const hint = typeof error?.details?.hint === 'string' ? error.details.hint : null;

  return (
    <div className="relative flex h-full min-h-0 flex-col">
      {query.isFetching && (
        <div className="absolute inset-x-0 top-0 z-10 h-0.5 overflow-hidden rounded bg-primary/20">
          <div className="h-full w-1/3 animate-pulse rounded bg-primary" />
        </div>
      )}

      {query.isError && (
        <div
          role="alert"
          className="mb-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
        >
          <p className="font-medium text-destructive">
            {error !== null
              ? tErrors(errorKey(error), { defaultValue: error.message })
              : tErrors('http.unexpected')}
          </p>
          {hint && <p className="mt-1 text-xs text-muted-foreground">{hint}</p>}
        </div>
      )}

      <div
        className={`wb-preview md-blocks min-h-0 flex-1 overflow-auto transition-opacity ${
          query.isFetching ? 'opacity-70' : 'opacity-100'
        }`}
      >
        {block !== null ? (
          <BlockRenderer block={block} />
        ) : (
          <p className="p-6 text-sm text-muted-foreground">{t('preview.loading')}</p>
        )}
      </div>
    </div>
  );
}

/** "Dados" tab — tabular view of the RENDERED block (no extra request). */
export function PreviewDataTab({ preview }: { preview: TierAPreview }) {
  const { t } = useTranslation('builder');
  const rows = preview.block !== null ? blockToRows(preview.block) : null;

  if (rows === null) {
    return <p className="p-6 text-sm text-muted-foreground">{t('preview.noData')}</p>;
  }

  return (
    <div className="min-h-0 overflow-auto rounded-md border border-border">
      <table className="w-full min-w-max border-collapse text-sm">
        <thead className="sticky top-0 bg-muted">
          <tr>
            {rows.headers.map((header, i) => (
              <th
                key={i}
                scope="col"
                className="whitespace-nowrap border-b border-border px-3 py-1.5 text-left font-medium"
              >
                {header}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.rows.map((row, i) => (
            <tr key={i} className="border-b border-border/60 last:border-0">
              {row.map((cell, j) => (
                <td
                  key={j}
                  className={`px-3 py-1.5 ${typeof cell === 'number' ? 'text-right font-mono tabular-nums' : ''}`}
                >
                  {String(cell)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
