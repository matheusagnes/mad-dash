/**
 * SpecSummaryBar — one plain-language line describing what the widget shows
 * (spec-summary.ts), plus the live preview meta (rows · ms · truncated).
 * SQL kind reads the two-well mapping; model kind resolves labels/aggs from
 * the dataset definition ("Soma de Revenue por Country · top 12").
 */
import { useTranslation } from 'react-i18next';
import type { Dataset } from '@/features/datasets/types';
import { useBuilderStore } from '../builder-store';
import { modelSummary, pivotSummary, specSummary } from '../lib/spec-summary';
import type { PreviewMeta } from '../types';
import { metricInfo } from './model/metric-info';
import type { TierAPreview } from './PreviewStage';
import { ResultFreshness } from './ResultFreshness';

function useSummaryParts(dataset: Dataset | null | undefined): {
  parts: string[];
  ready: boolean;
  notReadyKey: string;
} {
  const { t } = useTranslation('builder');
  const kind = useBuilderStore((s) => s.kind);
  const draft = useBuilderStore((s) => s.draft);

  if (kind === 'pivot') {
    // "revenue por country × quarter (trimestre)" — values, then rows × cols.
    const { pivot } = draft;
    const fieldLabel = (name: string): string =>
      dataset?.definition.fields.find((f) => f.name === name)?.label ?? name;
    const summary = pivotSummary({
      values: pivot.values.map((v) => metricInfo(v.metric, dataset ?? null).label),
      axes: [...pivot.rows, ...pivot.cols].map((e) => ({
        label: fieldLabel(e.field),
        bucketKey: e.bucket !== undefined ? `builder:dimension.buckets.${e.bucket}` : null,
      })),
      filterCount: pivot.filters.filter((f) => f.segment || f.field !== '').length,
      ready: pivot.datasetUlid !== null && pivot.rows.length > 0 && pivot.values.length > 0,
    });

    const parts: string[] = [];
    if (summary.values.length > 0) parts.push(summary.values.join(', '));
    if (summary.axes.length > 0) {
      parts.push(
        t('summary.byDimensionOnly', {
          dimension: summary.axes
            .map((a) =>
              a.bucketKey !== null
                ? `${a.label} (${t(a.bucketKey.replace('builder:', ''))})`
                : a.label,
            )
            .join(' × '),
        }),
      );
    }
    if (summary.filterCount > 0) {
      parts.push(t('summary.filters', { count: summary.filterCount }));
    }
    return { parts, ready: summary.ready, notReadyKey: 'summary.pivotNotReady' };
  }

  if (kind === 'model') {
    const { model } = draft;
    const summary = modelSummary({
      type: draft.display.type,
      metrics: model.metrics.map((m) => {
        const info = metricInfo(m.ref, dataset ?? null);
        return { label: info.label, aggKey: `builder:metric.aggs.${info.agg}` };
      }),
      dimensions: model.dimensions.map((d) => ({
        label:
          d.label ?? dataset?.definition.fields.find((f) => f.name === d.field)?.label ?? d.field,
        bucketKey: d.bucket !== undefined ? `builder:dimension.buckets.${d.bucket}` : null,
      })),
      limit: draft.limit,
      ordered: model.orderBy.length > 0,
      filterCount: model.filters.filter((f) => f.segment || f.field !== '').length,
      ready:
        model.datasetUlid !== null && (model.dimensions.length > 0 || model.metrics.length > 0),
    });

    const parts: string[] = [t(summary.vizKey.replace('builder:', ''))];
    if (summary.metrics.length > 0) {
      parts.push(
        summary.metrics
          .map((m) =>
            m.aggKey !== null
              ? t('summary.aggOf', { agg: t(m.aggKey.replace('builder:', '')), metric: m.label })
              : m.label,
          )
          .join(', '),
      );
    }
    if (summary.dimensions.length > 0) {
      parts.push(
        t('summary.byDimensionOnly', {
          dimension: summary.dimensions
            .map((d) =>
              d.bucketKey !== null
                ? `${d.label} (${t(d.bucketKey.replace('builder:', ''))})`
                : d.label,
            )
            .join(', '),
        }),
      );
    }
    if (summary.limit !== null && summary.limit > 0) {
      parts.push(
        summary.topN
          ? t('summary.topN', { n: summary.limit })
          : t('summary.limit', { limit: summary.limit }),
      );
    }
    if (summary.filterCount > 0) {
      parts.push(t('summary.filters', { count: summary.filterCount }));
    }
    return { parts, ready: summary.ready, notReadyKey: 'summary.modelNotReady' };
  }

  const summary = specSummary({
    type: draft.display.type,
    mapping: draft.mapping,
    params: draft.params,
    limit: draft.limit,
    ready: true, // caller decides via preview.enabled (kept below)
  });

  const parts: string[] = [t(summary.vizKey.replace('builder:', ''))];
  if (summary.dimension && summary.metrics.length > 0) {
    parts.push(
      t('summary.byDimension', {
        metrics: summary.metrics.join(', '),
        dimension: summary.dimension,
      }),
    );
  } else if (summary.metrics.length > 0) {
    parts.push(summary.metrics.join(', '));
  } else if (summary.dimension) {
    parts.push(summary.dimension);
  }
  if (summary.limit !== null && summary.limit > 0) {
    parts.push(t('summary.limit', { limit: summary.limit }));
  }
  if (summary.paramCount > 0) {
    parts.push(t('summary.params', { count: summary.paramCount }));
  }
  return { parts, ready: true, notReadyKey: 'summary.notReady' };
}

/**
 * "respondido por pré-agregação (dados de 04:00)".
 *
 * A preview that comes back from a stored summary instead of from the fact
 * rows is a different claim about the numbers on screen, so it says so — with
 * the name of the pre-aggregation that answered and the instant it was built.
 * Silence here would present a snapshot as live data.
 */
function RollupBadge({ meta }: { meta: PreviewMeta }) {
  const { t, i18n } = useTranslation('rollups');

  if (meta.rollup === undefined || meta.materializedAt === undefined) {
    return null;
  }

  const at = new Date(meta.materializedAt).toLocaleTimeString(i18n.language, {
    hour: '2-digit',
    minute: '2-digit',
  });

  return (
    <span
      title={`${meta.rollup.name} · ${new Date(meta.materializedAt).toLocaleString(i18n.language)}`}
      className="rounded-full bg-secondary px-1.5 py-px text-[10px] font-medium text-muted-foreground"
    >
      {t('answeredBy', { at })}
    </span>
  );
}

export function SpecSummaryBar({
  preview,
  dataset,
}: {
  preview: TierAPreview;
  /** Model kind: resolves ref labels/aggs (omit for the SQL kind). */
  dataset?: Dataset | null;
}) {
  const { t } = useTranslation('builder');
  const kind = useBuilderStore((s) => s.kind);
  const { parts, ready, notReadyKey } = useSummaryParts(dataset);

  // SQL kind keeps its historical gate: ready = the preview is armed.
  const effectiveReady = kind === 'sql' ? preview.enabled : ready;

  const meta = preview.query.data?.meta;

  return (
    <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border pt-2 text-xs text-muted-foreground">
      <p className="truncate">{effectiveReady ? parts.join(' · ') : t(notReadyKey)}</p>
      <ResultFreshness meta={meta} />
      {meta && (
        <p className="flex flex-wrap items-center gap-1 whitespace-nowrap">
          <span>
            {t('sql.rowCount', { count: meta.rowCount })}
            {meta.execMs !== null && ` · ${t('sql.execMs', { ms: meta.execMs })}`}
            {meta.truncated && ` · ${t('sql.truncated')}`}
          </span>
          <RollupBadge meta={meta} />
        </p>
      )}
    </div>
  );
}
