/* eslint-disable react-hooks/refs -- dnd-kit's useDroppable/useSortable API
 * returns setNodeRef/attributes/listeners meant to be spread during render;
 * the react-hooks v7 `refs` rule misreads that contract (same exemption the
 * config grants the ported shared/ dirs). */
/**
 * The two mapping wells (Dimension / Metrics) — droppable targets inside the
 * ColumnMapper's DndContext. While a column chip is dragged, a well that
 * cannot accept it dims to 40% and shows the wellAccepts() reason inline.
 * Metric chips are sortable (series order). The "＋" button is the keyboard
 * path: a cmdk popover listing the compatible result columns.
 */
import { useState } from 'react';
import { useDroppable } from '@dnd-kit/core';
import { SortableContext, useSortable, verticalListSortingStrategy } from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import { GripVertical, Plus, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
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
import { wellAccepts, type WellId } from '../../lib/field-compat';
import { groupsOf } from '../../lib/spec-map';
import type { ResultColumn, WellMapping } from '../../types';
import { vizMeta } from '../../viz-registry';

interface WellsProps {
  columns: ResultColumn[];
  mapping: WellMapping;
  /** Column currently being dragged from the source list (null otherwise). */
  activeColumn: ResultColumn | null;
  onAdd: (well: WellId, col: string) => void;
  onRemove: (well: WellId, col: string) => void;
}

function AddFieldButton({
  well,
  columns,
  onAdd,
}: {
  well: WellId;
  columns: ResultColumn[];
  onAdd: (col: string) => void;
}) {
  const { t } = useTranslation('builder');
  const [open, setOpen] = useState(false);
  const compatible = columns.filter((c) => wellAccepts(well, c).ok);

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
          <CommandInput placeholder={t('wells.searchColumn')} />
          <CommandList>
            <CommandEmpty>{t('wells.noColumn')}</CommandEmpty>
            <CommandGroup>
              {compatible.map((col) => (
                <CommandItem
                  key={col.name}
                  value={col.name}
                  keywords={col.label ? [col.label] : undefined}
                  onSelect={() => {
                    onAdd(col.name);
                    setOpen(false);
                  }}
                >
                  {col.label ?? col.name}
                  <span className="ml-auto text-xs text-muted-foreground">
                    {t(`browse:types.${col.type}`)}
                  </span>
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

function WellChip({
  id,
  label,
  sortable,
  onRemove,
}: {
  id: string;
  label: string;
  sortable: boolean;
  onRemove: () => void;
}) {
  const { t } = useTranslation('builder');
  const s = useSortable({ id, disabled: !sortable });

  return (
    <div
      ref={s.setNodeRef}
      style={{ transform: CSS.Transform.toString(s.transform), transition: s.transition }}
      className={cn(
        'flex items-center gap-1.5 rounded-md border border-border bg-background px-2 py-1 text-sm shadow-sm',
        s.isDragging && 'opacity-50',
      )}
    >
      {sortable && (
        <button
          type="button"
          className="cursor-grab text-muted-foreground"
          aria-label={t('wells.reorder')}
          {...s.attributes}
          {...s.listeners}
        >
          <GripVertical aria-hidden className="h-3.5 w-3.5" />
        </button>
      )}
      <span className="truncate">{label}</span>
      <button
        type="button"
        onClick={onRemove}
        aria-label={t('wells.remove', { name: label })}
        className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
      >
        <X aria-hidden className="h-3 w-3" />
      </button>
    </div>
  );
}

function Well({
  well,
  title,
  columns,
  chips,
  activeColumn,
  onAdd,
  onRemove,
  sortable,
  hint,
}: {
  well: WellId;
  title: string;
  hint?: string;
  columns: ResultColumn[];
  chips: string[];
  activeColumn: ResultColumn | null;
  onAdd: (col: string) => void;
  onRemove: (col: string) => void;
  sortable: boolean;
}) {
  const { t } = useTranslation('builder');
  const droppable = useDroppable({ id: `well:${well}` });
  const accept = activeColumn ? wellAccepts(well, activeColumn) : null;
  const reason = accept !== null && !accept.ok ? accept.reasonKey : null;
  const rejected = reason !== null;

  const body = (
    <div className="flex flex-col gap-1.5">
      {chips.map((col) => (
        <WellChip
          key={col}
          id={`chip:${well}:${col}`}
          label={columns.find(({ name }) => name === col)?.label ?? col}
          sortable={sortable}
          onRemove={() => onRemove(col)}
        />
      ))}
      {chips.length === 0 && (
        <p className="py-1 text-xs text-muted-foreground">{t(`wells.empty.${well}`)}</p>
      )}
    </div>
  );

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
        <AddFieldButton well={well} columns={columns} onAdd={onAdd} />
      </div>
      {sortable ? (
        <SortableContext
          items={chips.map((c) => `chip:${well}:${c}`)}
          strategy={verticalListSortingStrategy}
        >
          {body}
        </SortableContext>
      ) : (
        body
      )}
      {hint && <p className="mt-1 text-xs text-muted-foreground">{hint}</p>}
      {reason !== null && (
        <p className="mt-1 text-xs text-destructive">{t(reason.replace('builder:', ''))}</p>
      )}
    </div>
  );
}

export function MappingWells({ columns, mapping, activeColumn, onAdd, onRemove }: WellsProps) {
  const { t } = useTranslation('builder');
  const type = useBuilderStore((s) => s.draft.display.type);
  // A table and a list read the columns, and not the wells.
  const used = type === 'table' || type === 'list' ? Infinity : vizMeta(type).dims.max;
  return (
    <div className="flex flex-col gap-2">
      <Well
        well="dimension"
        title={t('wells.dimensions')}
        columns={columns}
        chips={groupsOf(mapping)}
        hint={
          groupsOf(mapping).length > used ? t('wells.unusedDimensions', { count: used }) : undefined
        }
        activeColumn={activeColumn}
        onAdd={(col) => onAdd('dimension', col)}
        onRemove={(col) => onRemove('dimension', col)}
        sortable={false}
      />
      <Well
        well="metric"
        title={t('wells.metrics')}
        columns={columns}
        chips={mapping.valueCols}
        activeColumn={activeColumn}
        onAdd={(col) => onAdd('metric', col)}
        onRemove={(col) => onRemove('metric', col)}
        sortable
      />
    </div>
  );
}
