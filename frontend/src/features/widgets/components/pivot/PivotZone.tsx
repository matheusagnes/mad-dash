/* eslint-disable react-hooks/refs -- dnd-kit's useDroppable API returns
 * setNodeRef meant to be spread during render; the react-hooks v7 `refs`
 * rule misreads that contract (same exemption the config grants the ported
 * shared/ dirs). */
/**
 * PivotZone — one of the three pivot drop zones (Linhas / Colunas / Valores):
 * a dnd-kit droppable + SortableContext inside the shell's DndContext. While
 * something drags, a zone that cannot take it (wrong kind, duplicate, or AT
 * ITS SERVER CAP) dims to 40% with the reason inline and as a tooltip. Axis
 * rows show the field with a bucket badge; temporal fields get a slim bucket
 * popover (segmented control + live sample — the DimensionPopover's bucket
 * section without label/sort/top-N, which don't exist for pivot). The ＋
 * button is the keyboard path (cmdk over the accepting catalog items).
 */
import { useState } from 'react';
import { useDroppable } from '@dnd-kit/core';
import { SortableContext, verticalListSortingStrategy } from '@dnd-kit/sortable';
import { CalendarRange, Plus, X } from 'lucide-react';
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
import { Label } from '@/shared/ui/label';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { useBuilderStore, type PivotAxisId, type PivotZoneId } from '../../builder-store';
import { pivotZoneAccepts, type WellAccept } from '../../lib/field-compat';
import { bucketSampleLabel, isTemporal, type CatalogItem } from '../../lib/model-fields';
import { DATE_BUCKETS, type DateBucket } from '../../types';
import { FieldTypeIcon } from '../model/DataRail';
import { PivotRowShell, PivotValueRow } from './PivotValueRow';

/** Slim bucket popover for a temporal axis field (clicking the active bucket
 *  clears it, back to raw values). */
function PivotBucketPopover({
  axis,
  entryId,
  fieldLabel,
  bucket,
}: {
  axis: PivotAxisId;
  entryId: string;
  fieldLabel: string;
  bucket: DateBucket | undefined;
}) {
  const { t, i18n } = useTranslation('builder');
  const store = useBuilderStore();

  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={t('wells.settings', { name: fieldLabel })}
          className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          <CalendarRange aria-hidden className="h-3.5 w-3.5" />
        </button>
      </PopoverTrigger>
      <PopoverContent className="flex w-72 flex-col gap-1.5" align="end">
        <Label>{t('dimension.bucket')}</Label>
        <div
          role="radiogroup"
          aria-label={t('dimension.bucket')}
          className="grid grid-cols-5 overflow-hidden rounded-md border border-border text-xs"
        >
          {DATE_BUCKETS.map((candidate) => {
            const active = bucket === candidate;
            return (
              <button
                key={candidate}
                type="button"
                role="radio"
                aria-checked={active}
                data-bucket={candidate}
                onClick={() =>
                  store.updatePivotAxisField(axis, entryId, {
                    bucket: active ? undefined : candidate,
                  })
                }
                className={cn(
                  'border-r border-border px-1 py-1.5 last:border-r-0',
                  active ? 'bg-primary text-primary-foreground' : 'hover:bg-muted',
                )}
              >
                {t(`dimension.buckets.${candidate}`)}
              </button>
            );
          })}
        </div>
        {bucket !== undefined && (
          <p data-bucket-sample className="text-xs text-muted-foreground">
            {t('dimension.sample', { sample: bucketSampleLabel(bucket, i18n.language) })}
          </p>
        )}
      </PopoverContent>
    </Popover>
  );
}

function PivotAxisRow({
  axis,
  id,
  dataset,
}: {
  axis: PivotAxisId;
  id: string;
  dataset: Dataset | null;
}) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const entry = useBuilderStore((s) => s.draft.pivot[axis].find((e) => e.id === id));
  if (!entry) return null;

  const field = dataset?.definition.fields.find((f) => f.name === entry.field) ?? null;
  const label = field?.label ?? entry.field;
  const missing = dataset !== null && field === null;
  const temporal = field !== null && isTemporal(field.type);

  return (
    <PivotRowShell sortableId={`prow:${axis}:${id}`} missing={missing}>
      <FieldTypeIcon type={field?.type ?? 'string'} />
      <span className="min-w-0 flex-1 truncate" title={entry.field}>
        {label}
      </span>
      {entry.bucket !== undefined && temporal && (
        <span className="rounded bg-muted px-1 text-[10px] text-muted-foreground">
          {t(`dimension.buckets.${entry.bucket}`)}
        </span>
      )}
      {temporal && (
        <PivotBucketPopover axis={axis} entryId={id} fieldLabel={label} bucket={entry.bucket} />
      )}
      <button
        type="button"
        onClick={() => store.removePivotAxisField(axis, id)}
        aria-label={t('wells.remove', { name: label })}
        className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
      >
        <X aria-hidden className="h-3 w-3" />
      </button>
    </PivotRowShell>
  );
}

function AddItemButton({
  zone,
  catalog,
  onAdd,
}: {
  zone: PivotZoneId;
  catalog: CatalogItem[];
  onAdd: (item: CatalogItem) => void;
}) {
  const { t } = useTranslation('builder');
  const [open, setOpen] = useState(false);
  const pivot = useBuilderStore((s) => s.draft.pivot);
  const compatible = catalog.filter((item) => pivotZoneAccepts(zone, item, pivot).ok);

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

export function PivotZone({
  zone,
  dataset,
  catalog,
  accept,
  onAdd,
}: {
  zone: PivotZoneId;
  dataset: Dataset | null;
  catalog: CatalogItem[];
  /** Accept verdict for the CURRENT drag over this zone (null = no drag). */
  accept: WellAccept | null;
  onAdd: (item: CatalogItem, zone: PivotZoneId) => void;
}) {
  const { t } = useTranslation('builder');
  const droppable = useDroppable({ id: `zone:${zone}` });
  // Select the STABLE zone array; derive ids outside (a mapped selector would
  // return a fresh array every snapshot and loop useSyncExternalStore).
  const entries = useBuilderStore((s) =>
    zone === 'values' ? s.draft.pivot.values : s.draft.pivot[zone],
  );
  const ids = entries.map((e) => e.id);

  const reason = accept !== null && !accept.ok ? accept.reasonKey : null;
  const reasonText = reason !== null ? t(reason.replace('builder:', '')) : undefined;
  const rejected = reason !== null;

  return (
    <div
      ref={droppable.setNodeRef}
      data-zone={zone}
      title={reasonText}
      className={cn(
        'flex min-w-0 flex-1 flex-col rounded-lg border border-dashed border-border p-2 transition-opacity',
        rejected && 'opacity-40',
        droppable.isOver && !rejected && 'border-primary bg-primary/5',
      )}
    >
      <div className="mb-1 flex items-center justify-between">
        <span className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
          {t(`pivot.zones.${zone}`)}
        </span>
        <AddItemButton zone={zone} catalog={catalog} onAdd={(item) => onAdd(item, zone)} />
      </div>
      <SortableContext
        items={ids.map((id) => `prow:${zone}:${id}`)}
        strategy={verticalListSortingStrategy}
      >
        <div className="flex flex-col gap-1.5">
          {zone === 'values'
            ? ids.map((id) => <PivotValueRow key={id} id={id} dataset={dataset} />)
            : ids.map((id) => <PivotAxisRow key={id} axis={zone} id={id} dataset={dataset} />)}
          {ids.length === 0 && (
            <p className="py-1 text-xs text-muted-foreground">{t(`pivot.empty.${zone}`)}</p>
          )}
        </div>
      </SortableContext>
      {reasonText !== undefined && <p className="mt-1 text-xs text-destructive">{reasonText}</p>}
    </div>
  );
}
