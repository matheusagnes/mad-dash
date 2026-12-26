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
import { type FormEvent, useEffect, useId, useMemo, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { TableProperties } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { tableRegionLabel } from '@/shared/blocks/accessibility';
import { debounce } from '@/lib/debounce';
import { ApiError } from '@/lib/http';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { readRows } from '@/shared/blocks/read-rows';
import type { Block } from '@/shared/blocks/types';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { draftSpec, isModelRunnable, isPivotRunnable, useBuilderStore } from '../builder-store';
import { QueryError } from './QueryError';
import { useOwnCode } from '@/features/owncode/api';
import { applyDisplay } from '../lib/apply-display';
import { scopeOf, scopeUlid } from '../lib/scope';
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
  /** Values for the parameters, only to see the analysis: they are not saved with it. */
  testValues: Record<string, string>;
  setTestValue: (param: string, value: string) => void;
}

/** Single Tier A subscription for the whole builder (call once, share). */
export function useTierAPreview(): TierAPreview {
  const queryClient = useQueryClient();
  const kind = useBuilderStore((s) => s.kind);
  const draft = useBuilderStore((s) => s.draft);

  const spec = useMemo(() => draftSpec(draft, kind), [draft, kind]);
  const targetHash = useMemo(() => querySpecHash(spec), [spec]);

  const scope = scopeOf(kind, draft);
  const enabled =
    kind === 'pivot'
      ? isPivotRunnable(draft.pivot)
      : kind === 'model'
        ? isModelRunnable(draft.model)
        : draft.sql.lastRunText !== null && mappingSatisfies(draft.display.type, draft.mapping);

  const [testValues, setTestValues] = useState<Record<string, string>>({});
  const setTestValue = (param: string, value: string) =>
    setTestValues((all) => ({ ...all, [param]: value }));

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
    queryClient.getQueryData([...widgetKeys.preview(scopeUlid(scope), targetHash), testValues]) !==
    undefined;
  const effectiveHash = targetCached ? targetHash : debouncedHash;

  const query = useWidgetPreview({
    params: testValues,
    kind,
    scope,
    spec,
    queryHash: effectiveHash,
    enabled,
  });

  const data = query.data as PreviewResult | undefined;
  // Pivot: Tier A only — render the server block untouched (see docblock).
  const own = useOwnCode(draft.display.style.html).data;
  const runs = own?.enabled === true && own.allowed;
  const block = useMemo(() => {
    if (!data || kind === 'pivot') return data?.block ?? null;
    const drawn = applyDisplay(data.block, draft.display);
    // Code that nobody let run does not run here either.
    return drawn.type === 'table' && !runs ? { ...drawn, html: undefined } : drawn;
  }, [data, draft.display, kind, runs]);

  return {
    query,
    enabled,
    block,
    columns: data?.columns ?? EMPTY_COLUMNS,
    testValues,
    setTestValue,
  };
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
  const refused = error?.code === 'params.invalid' ? error.details?.param : undefined;
  // The one that is missing, or else the ones already given, to try others.
  const asked = typeof refused === 'string' ? [refused] : Object.keys(preview.testValues);

  return (
    <div className="relative flex h-full min-h-0 flex-col">
      {query.isFetching && (
        <div className="absolute inset-x-0 top-0 z-10 h-0.5 overflow-hidden rounded bg-primary/20">
          <div className="h-full w-1/3 animate-pulse rounded bg-primary" />
        </div>
      )}

      {asked.map((param) => (
        <TestValue
          key={param}
          param={param}
          value={preview.testValues[param] ?? ''}
          isRefused={param === refused && !query.isFetching && param in preview.testValues}
          onSubmit={(value) => preview.setTestValue(param, value)}
        />
      ))}

      {query.isError && typeof refused !== 'string' && (
        <QueryError error={query.error} className="mb-2" />
      )}

      <div
        className={`wb-preview md-blocks min-h-0 flex-1 overflow-auto transition-opacity ${
          query.isFetching ? 'opacity-70' : 'opacity-100'
        }`}
      >
        {block !== null ? (
          <BlockRenderer block={block} />
        ) : (
          !query.isError && (
            <p className="p-6 text-sm text-muted-foreground">{t('preview.loading')}</p>
          )
        )}
      </div>
    </div>
  );
}

/** Asks for the value of a parameter that an analysis cannot be drawn without. */
function TestValue({
  param,
  value,
  isRefused,
  onSubmit,
}: {
  param: string;
  value: string;
  isRefused: boolean;
  onSubmit: (value: string) => void;
}) {
  const { t } = useTranslation('builder');
  const [written, setWritten] = useState(value);
  const id = useId();
  const submit = (event: FormEvent) => {
    event.preventDefault();
    onSubmit(written);
  };
  return (
    <form onSubmit={submit} className="mb-2 space-y-1.5 rounded-md border px-3 py-2">
      <Label htmlFor={id}>{t('preview.testValue', { param })}</Label>
      <div className="flex max-w-md gap-2">
        <Input
          id={id}
          value={written}
          onChange={(event) => setWritten(event.target.value)}
          aria-describedby={`${id}-hint`}
          aria-invalid={isRefused}
        />
        <Button type="submit" variant="outline" disabled={written === ''}>
          {t('preview.testValueUse')}
        </Button>
      </div>
      {isRefused && (
        <p role="alert" className="text-xs text-destructive">
          {t('preview.testValueRefused')}
        </p>
      )}
      <p id={`${id}-hint`} className="text-xs text-muted-foreground">
        {t('preview.testValueHint')}
      </p>
    </form>
  );
}

/** "Dados" tab — tabular view of the RENDERED block (no extra request). */
export function PreviewDataTab({ preview }: { preview: TierAPreview }) {
  const { t } = useTranslation('builder');
  const rows = preview.block !== null ? readRows(preview.block) : null;

  if (rows === null) {
    return <p className="p-6 text-sm text-muted-foreground">{t('preview.noData')}</p>;
  }

  return (
    <div
      role="region"
      tabIndex={0}
      aria-label={tableRegionLabel('table')}
      className="min-h-0 overflow-auto rounded-md border border-border focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
    >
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
                  className={`px-3 py-1.5 ${cell.isNumber ? 'text-right font-mono tabular-nums' : ''}`}
                >
                  {cell.text}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
