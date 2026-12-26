/**
 * The live result.
 *
 * Same renderer as everywhere else (shared/blocks), same click plumbing the
 * dashboards use — but a click here does not jump anywhere: it offers the two
 * moves that keep you inside the question ("filtrar por isto" / "ver
 * detalhe"). The offer is an inline bar rather than a context menu so it works
 * the same on a chart, a table row and a pivot cell, and on touch.
 *
 * The previous block stays on screen while the next one loads (dimmed, with a
 * progress hairline): exploring is a conversation, and the screen going blank
 * mid-sentence is what makes a builder feel like a form.
 */
import { useEffect, useRef, useState } from 'react';
import { TableProperties } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { DrillHit } from '@/shared/blocks/drill';
import type { TableColumn } from '@/shared/blocks/types';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { ApiError, errorKey } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { labelOf } from '../lib/catalog';
import { hitFor, type ClickTarget } from '../lib/drill-steps';
import { readableColumns } from '../lib/header-steps';
import type { ExplorePreview } from '../queries';
import type { ExploreQuestion, ExploreStepInput } from '../types';
import { ColumnHeaderMenu } from './ColumnHeaderMenu';

export function ResultStage({
  preview,
  catalog,
  runnable,
  joins,
  question,
  onAdd,
  onFilterBy,
  onDetail,
}: {
  preview: ExplorePreview;
  catalog: CatalogItem[];
  runnable: boolean;
  /** Whether it reads another source, which can repeat rows. */
  joins: boolean;
  question: ExploreQuestion;
  /** Adds to the last question of the chain, as one thing to undo. */
  onAdd: (steps: ExploreStepInput[]) => void;
  onFilterBy: (hit: DrillHit) => void;
  /** Absent when the numbers are of other answers, and not of rows of the source. */
  onDetail?: (hit: DrillHit) => void;
}) {
  const { t } = useTranslation('explore');
  const { t: tErrors } = useTranslation('errors');
  const firstAction = useRef<HTMLButtonElement>(null);
  const resultRegion = useRef<HTMLDivElement>(null);
  const returnTo = useRef<HTMLElement | null>(null);
  const [pending, setPending] = useState<DrillHit | null>(null);

  useEffect(() => {
    if (pending !== null) firstAction.current?.focus();
    else if (returnTo.current) {
      (returnTo.current.isConnected ? returnTo.current : resultRegion.current)?.focus();
      returnTo.current = null;
    }
  }, [pending]);

  const block = preview.data?.block ?? null;
  const meta = preview.data?.meta ?? null;

  const readable = readableColumns(preview.data?.columns ?? [], catalog);
  const headerOf = ({ key }: TableColumn) => {
    const column = readable.get(key);
    // An old answer stays while the next one comes, and its columns are of another question.
    if (!column || preview.status !== 'success' || block?.type !== 'table') return null;
    return (
      <ColumnHeaderMenu
        column={column}
        values={block.rows.map((row) => row[key])}
        others={[...readable.values()].filter((one) => one !== column)}
        question={question}
        catalog={catalog}
        onAdd={onAdd}
      />
    );
  };

  const onClick = (target: ClickTarget) => {
    const hit = hitFor(block, target);
    if (hit)
      returnTo.current =
        document.activeElement instanceof HTMLElement
          ? document.activeElement
          : resultRegion.current;
    setPending(hit);
  };

  if (!runnable && block === null) {
    return (
      <EmptyState
        icon={TableProperties}
        title={t('result.emptyTitle')}
        description={t('result.emptyDescription')}
      />
    );
  }

  const error = preview.error instanceof ApiError ? preview.error : null;
  const step = typeof error?.details?.step === 'number' ? error.details.step + 1 : null;
  const hint = typeof error?.details?.hint === 'string' ? error.details.hint : null;

  return (
    <div className="relative flex h-full min-h-0 flex-col gap-2">
      {preview.status === 'loading' && (
        <div className="absolute inset-x-0 top-0 z-10 h-0.5 overflow-hidden rounded bg-primary/20">
          <div className="h-full w-1/3 animate-pulse rounded bg-primary" />
        </div>
      )}

      {preview.status === 'error' && (
        <div
          role="alert"
          className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
        >
          <p className="font-medium text-destructive">
            {step !== null && `${t('stage.name', { n: step })}: `}
            {error !== null
              ? tErrors(errorKey(error), { ...error.details, defaultValue: error.message })
              : tErrors('http.unexpected')}
          </p>
          {hint && <p className="mt-1 text-xs text-muted-foreground">{hint}</p>}
        </div>
      )}

      {joins && meta?.joins && (meta.joins.dedupedAliases.length > 0 || !meta.joins.fanoutSafe) && (
        <p role="status" className="rounded-md bg-muted/50 px-3 py-2 text-xs text-muted-foreground">
          {t(meta.joins.fanoutSafe ? 'join.repeatedOnce' : 'join.repeated')}
        </p>
      )}

      {pending !== null && (
        <div
          className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-muted/50 px-3 py-2 text-sm"
          onKeyDown={(event) => {
            if (event.key === 'Escape') {
              event.preventDefault();
              event.stopPropagation();
              setPending(null);
            }
          }}
        >
          <span className="text-muted-foreground">
            {t('drill.clicked', {
              values: Object.entries(pending)
                .map(([ref, value]) => `${labelOf(catalog, ref)} = ${value}`)
                .join(' · '),
            })}
          </span>
          <div className="ml-auto flex items-center gap-2">
            <Button
              type="button"
              size="sm"
              ref={firstAction}
              onClick={() => {
                returnTo.current = resultRegion.current;
                onFilterBy(pending);
                setPending(null);
              }}
            >
              {t('drill.filterBy')}
            </Button>
            {onDetail && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => {
                  returnTo.current = resultRegion.current;
                  onDetail(pending);
                  setPending(null);
                }}
              >
                {t('drill.seeDetail')}
              </Button>
            )}
            <Button type="button" size="sm" variant="ghost" onClick={() => setPending(null)}>
              {t('drill.dismiss')}
            </Button>
          </div>
        </div>
      )}

      <div
        ref={resultRegion}
        tabIndex={-1}
        className={`md-blocks min-h-0 flex-1 overflow-auto transition-opacity focus-visible:outline focus-visible:outline-2 focus-visible:outline-ring ${
          preview.status === 'loading' ? 'opacity-70' : 'opacity-100'
        }`}
      >
        {block !== null ? (
          <BlockRenderer
            block={block}
            tableHeader={headerOf}
            onDataClick={(p) => onClick({ kind: 'chart', dataIndex: p.dataIndex, data: p.data })}
            onTableRowClick={(rowIndex) => onClick({ kind: 'table', rowIndex })}
            onPivotCellClick={(info) =>
              onClick({ kind: 'pivot', rowPath: info.rowPath, colPath: info.colPath })
            }
          />
        ) : (
          <p className="p-6 text-sm text-muted-foreground">{t('result.loading')}</p>
        )}
      </div>

      {meta !== null && (
        <p className="text-xs text-muted-foreground">
          {t('result.meta', {
            rows: meta.rowCount,
            ms: meta.execMs ?? 0,
          })}
          {meta.truncated ? ` · ${t('result.truncated')}` : ''}
        </p>
      )}
    </div>
  );
}
