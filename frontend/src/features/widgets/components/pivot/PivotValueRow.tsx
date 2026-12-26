/* eslint-disable react-hooks/refs -- dnd-kit's useSortable API returns
 * setNodeRef/attributes/listeners meant to be spread during render; the
 * react-hooks v7 `refs` rule misreads that contract (same exemption the
 * config grants the ported shared/ dirs). */
/**
 * PivotValueRow — one entry of the Valores zone: `Σ label · agg` resolved
 * against the dataset (named metric with fx badge, or a raw numeric field
 * with the server default agg = sum), sortable inside the zone, removable.
 * PivotRowShell is the shared sortable chrome (grip + missing-ref warning)
 * used by the axis rows too.
 */
import { useSortable } from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import { GripVertical, TriangleAlert } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { Dataset } from '@/features/datasets/types';
import { cn } from '@/lib/cn';
import { useBuilderStore } from '../../builder-store';
import { catalogFromDefinition } from '../../lib/model-fields';
import { PivotEntryActions } from './PivotEntryActions';
import { metricInfo } from '../model/metric-info';

export function PivotRowShell({
  sortableId,
  missing,
  label,
  children,
}: {
  sortableId: string;
  missing: boolean;
  label: string;
  children: React.ReactNode;
}) {
  const { t } = useTranslation('builder');
  const s = useSortable({ id: sortableId });

  return (
    <div
      ref={s.setNodeRef}
      style={{ transform: CSS.Transform.toString(s.transform), transition: s.transition }}
      className={cn(
        'flex flex-col rounded-md border bg-background px-1.5 py-1 text-sm shadow-sm',
        missing ? 'border-destructive/60' : 'border-border',
        s.isDragging && 'opacity-50',
      )}
    >
      <div className="flex items-center gap-1.5">
        <button
          type="button"
          className="flex h-8 w-6 shrink-0 cursor-grab items-center justify-center rounded text-muted-foreground focus-visible:outline focus-visible:outline-2 focus-visible:outline-ring"
          aria-label={t('pivot.actions.drag', { name: label })}
          {...s.attributes}
          {...s.listeners}
        >
          <GripVertical aria-hidden className="h-3.5 w-3.5" />
        </button>
        {children}
      </div>
      {missing && (
        <p role="alert" className="mt-0.5 flex items-center gap-1 pl-5 text-xs text-destructive">
          <TriangleAlert aria-hidden className="h-3 w-3" />
          {t('wells.missingRef')}
        </p>
      )}
    </div>
  );
}

export function PivotValueRow({ id, dataset }: { id: string; dataset: Dataset | null }) {
  const { t } = useTranslation('builder');
  const value = useBuilderStore((s) => s.draft.pivot.values.find((v) => v.id === id));
  if (!value) return null;

  const info = metricInfo(value.metric, dataset);

  return (
    <PivotRowShell sortableId={`prow:values:${id}`} missing={info.missing} label={info.label}>
      <span aria-hidden className="font-mono text-xs text-primary">
        Σ
      </span>
      <span className="min-w-0 flex-1 truncate" title={value.metric}>
        {info.label}
        <span className="text-xs text-muted-foreground"> · {t(`metric.aggs.${info.agg}`)}</span>
      </span>
      {info.named && (
        <span className="rounded bg-primary/15 px-1 font-mono text-[10px] font-semibold text-foreground">
          fx
        </span>
      )}
      <PivotEntryActions
        zone="values"
        id={id}
        label={info.label}
        item={
          dataset
            ? (catalogFromDefinition(dataset.definition).find(
                (item) => item.name === value.metric,
              ) ?? null)
            : null
        }
      />
    </PivotRowShell>
  );
}
