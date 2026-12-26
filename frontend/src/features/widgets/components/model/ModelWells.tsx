/* eslint-disable react-hooks/refs -- dnd-kit's useDroppable/useSortable API
 * returns setNodeRef/attributes/listeners meant to be spread during render;
 * the react-hooks v7 `refs` rule misreads that contract (same exemption the
 * config grants the ported shared/ dirs). */
/**
 * Model-kind wells: DimensionWell (any field, sortable rows, bucket badge) +
 * MetricWell (named metrics / numeric fields, `Σ label · agg` rows). Both are
 * dnd-kit droppables inside the shell's DndContext; while a catalog chip
 * drags, a well that cannot accept it dims to 40% with the inline reason. A
 * ref that no longer exists in the dataset gets the error anchored on ITS row
 * (remove is the fix). The ＋ button is the keyboard path (cmdk).
 */
import { useState } from 'react';
import { useDroppable } from '@dnd-kit/core';
import { SortableContext, useSortable, verticalListSortingStrategy } from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import { GripVertical, Plus, TriangleAlert, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { Dataset } from '@/features/datasets/types';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/shared/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { useBuilderStore } from '../../builder-store';
import { modelWellAccepts, type WellId } from '../../lib/field-compat';
import { isTemporal, type CatalogItem } from '../../lib/model-fields';
import { calculationContext } from '../../lib/calculations';
import { CalculationsSection } from '../calculations/CalculationsSection';
import { FieldTypeIcon } from './DataRail';
import { DimensionPopover } from './DimensionPopover';
import { MetricPopover } from './MetricPopover';
import { metricInfo } from './metric-info';

function AddItemButton({
  well,
  items,
  onAdd,
}: {
  well: WellId;
  items: CatalogItem[];
  onAdd: (item: CatalogItem) => void;
}) {
  const { t } = useTranslation('builder');
  const [open, setOpen] = useState(false);
  const compatible = items.filter((item) => modelWellAccepts(well, item).ok);

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="sm" className="h-7 gap-1 px-2 text-xs text-muted-foreground">
          <Plus aria-hidden className="h-3.5 w-3.5" />
          {t('wells.add')}
        </Button>
      </PopoverTrigger>
      <PopoverContent className="w-64 p-0" align="start">
        <Command>
          <CommandInput placeholder={t('wells.searchField')} />
          <CommandList>
            <CommandEmpty>{t('wells.noField')}</CommandEmpty>
            <CommandGroup>
              {compatible.map((item) => (
                <CommandItem
                  key={`${item.kind}:${item.name}`}
                  value={`${item.label} ${item.name}`}
                  onSelect={() => {
                    onAdd(item);
                    setOpen(false);
                  }}
                >
                  <FieldTypeIcon type={item.type} className="mr-1" />
                  {item.label}
                  {item.kind === 'metric' && (
                    <span className="ml-auto font-mono text-[10px] font-semibold text-primary">
                      fx
                    </span>
                  )}
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

function RowShell({
  sortableId,
  missing,
  children,
}: {
  sortableId: string;
  missing: boolean;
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
          className="cursor-grab text-muted-foreground"
          aria-label={t('wells.reorder')}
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

function DimensionRow({ id, dataset }: { id: string; dataset: Dataset | null }) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const dimension = useBuilderStore((s) => s.draft.model.dimensions.find((d) => d.id === id));
  if (!dimension) return null;

  const field = dataset?.definition.fields.find((f) => f.name === dimension.field) ?? null;
  const label = dimension.label ?? field?.label ?? dimension.field;
  const missing = dataset !== null && field === null;

  return (
    <RowShell sortableId={`row:dimension:${id}`} missing={missing}>
      <FieldTypeIcon type={field?.type ?? 'string'} />
      <span className="min-w-0 flex-1 truncate" title={dimension.field}>
        {label}
      </span>
      {dimension.bucket !== undefined && field !== null && isTemporal(field.type) && (
        <span className="rounded bg-muted px-1 text-[10px] text-muted-foreground">
          {t(`dimension.buckets.${dimension.bucket}`)}
        </span>
      )}
      <DimensionPopover dimensionId={id} dataset={dataset} />
      <button
        type="button"
        onClick={() => store.removeDimension(id)}
        aria-label={t('wells.remove', { name: label })}
        className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
      >
        <X aria-hidden className="h-3 w-3" />
      </button>
    </RowShell>
  );
}

function MetricRow({ id, dataset }: { id: string; dataset: Dataset | null }) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const metric = useBuilderStore((s) => s.draft.model.metrics.find((m) => m.id === id));
  if (!metric) return null;

  const info = metricInfo(metric.ref, dataset);

  return (
    <RowShell sortableId={`row:metric:${id}`} missing={info.missing}>
      <span aria-hidden className="font-mono text-xs text-primary">
        Σ
      </span>
      <span className="min-w-0 flex-1 truncate" title={metric.ref}>
        {info.label}
        <span className="text-xs text-muted-foreground"> · {t(`metric.aggs.${info.agg}`)}</span>
      </span>
      {info.named && (
        <span className="rounded bg-primary/15 px-1 font-mono text-[10px] font-semibold text-primary">
          fx
        </span>
      )}
      <MetricPopover metricId={id} dataset={dataset} />
      <button
        type="button"
        onClick={() => store.removeModelMetric(id)}
        aria-label={t('wells.remove', { name: info.label })}
        className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
      >
        <X aria-hidden className="h-3 w-3" />
      </button>
    </RowShell>
  );
}

function Well({
  well,
  title,
  ids,
  catalog,
  activeItem,
  onAdd,
  children,
}: {
  well: WellId;
  title: string;
  ids: string[];
  catalog: CatalogItem[];
  activeItem: CatalogItem | null;
  onAdd: (item: CatalogItem) => void;
  children: React.ReactNode;
}) {
  const { t } = useTranslation('builder');
  const droppable = useDroppable({ id: `well:${well}` });
  const accept = activeItem ? modelWellAccepts(well, activeItem) : null;
  const reason = accept !== null && !accept.ok ? accept.reasonKey : null;
  const rejected = reason !== null;

  return (
    <div
      ref={droppable.setNodeRef}
      data-well={well}
      className={cn(
        'rounded-lg border border-dashed border-border p-2 transition-opacity',
        rejected && 'opacity-40',
        droppable.isOver && !rejected && 'border-primary bg-primary/5',
      )}
    >
      <div className="mb-1 flex items-center justify-between">
        <span className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
          {title}
        </span>
        <AddItemButton well={well} items={catalog} onAdd={onAdd} />
      </div>
      <SortableContext
        items={ids.map((id) => `row:${well}:${id}`)}
        strategy={verticalListSortingStrategy}
      >
        <div className="flex flex-col gap-1.5">
          {children}
          {ids.length === 0 && (
            <p className="py-1 text-xs text-muted-foreground">{t(`wells.emptyModel.${well}`)}</p>
          )}
        </div>
      </SortableContext>
      {reason !== null && (
        <p className="mt-1 text-xs text-destructive">{t(reason.replace('builder:', ''))}</p>
      )}
    </div>
  );
}

export function ModelWells({
  dataset,
  catalog,
  activeItem,
  onAdd,
}: {
  dataset: Dataset | null;
  catalog: CatalogItem[];
  /** Catalog item currently dragged from the rail (null otherwise). */
  activeItem: CatalogItem | null;
  onAdd: (item: CatalogItem, well: WellId) => void;
}) {
  const { t } = useTranslation('builder');
  const dimensionIds = useBuilderStore((s) => s.draft.model.dimensions).map((d) => d.id);
  const metricIds = useBuilderStore((s) => s.draft.model.metrics).map((m) => m.id);
  const model = useBuilderStore((s) => s.draft.model);
  const setCalculations = useBuilderStore((s) => s.setModelCalculations);

  return (
    <div className="flex flex-col gap-2">
      <Well
        well="dimension"
        title={t('wells.dimensions')}
        ids={dimensionIds}
        catalog={catalog}
        activeItem={activeItem}
        onAdd={(item) => onAdd(item, 'dimension')}
      >
        {dimensionIds.map((id) => (
          <DimensionRow key={id} id={id} dataset={dataset} />
        ))}
      </Well>
      <Well
        well="metric"
        title={t('wells.metrics')}
        ids={metricIds}
        catalog={catalog}
        activeItem={activeItem}
        onAdd={(item) => onAdd(item, 'metric')}
      >
        {metricIds.map((id) => (
          <MetricRow key={id} id={id} dataset={dataset} />
        ))}
      </Well>
      {!model.goal && (
        <CalculationsSection
          calculations={model.calculations}
          context={calculationContext(
            catalog,
            model.metrics.map((m) => m.ref),
            model.dimensions,
          )}
          onChange={setCalculations}
        />
      )}
    </div>
  );
}
