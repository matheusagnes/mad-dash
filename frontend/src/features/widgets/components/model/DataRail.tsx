/* eslint-disable react-hooks/refs -- dnd-kit's useDraggable API returns
 * setNodeRef/attributes/listeners meant to be spread during render; the
 * react-hooks v7 `refs` rule misreads that contract (same exemption the
 * config grants the ported shared/ dirs). */
/**
 * DataRail — the model/pivot-kind left rail: searchable dataset select on top,
 * then the field catalog: named metrics pinned first (fx badge), fields
 * grouped by table origin with type glyphs. Chips are dnd-kit draggables into
 * the wells (model) or zones (pivot); clicking one adds it to its first
 * accepting well, and Enter in the search adds the best fuzzy match. The rail
 * reads the store kind to know which draft holds the dataset + mapped refs
 * (the pivot shell maps the WellId onto its zones).
 */
import { useEffect, useMemo, useRef, useState } from 'react';
import { useDraggable } from '@dnd-kit/core';
import { Calendar, Check, ChevronsUpDown, Database, Hash, ToggleLeft, Type } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { Dataset } from '@/features/datasets/types';
import { useReadableDatasets } from '@/features/datasets/queries';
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
import { Input } from '@/shared/ui/input';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { Skeleton } from '@/shared/ui/skeleton';
import { useBuilderStore } from '../../builder-store';
import { modelDefaultWell, type WellId } from '../../lib/field-compat';
import {
  CALCULATED_ORIGIN,
  QUERY_ORIGIN,
  catalogFromDefinition,
  searchCatalog,
  type CatalogItem,
} from '../../lib/model-fields';
import type { ColumnType } from '../../types';

/** Type glyph shared by catalog chips and well rows. */
export function FieldTypeIcon({ type, className }: { type: ColumnType; className?: string }) {
  const cls = cn('h-3.5 w-3.5 shrink-0 text-muted-foreground', className);
  switch (type) {
    case 'number':
      return <Hash aria-hidden className={cls} />;
    case 'date':
    case 'datetime':
      return <Calendar aria-hidden className={cls} />;
    case 'boolean':
      return <ToggleLeft aria-hidden className={cls} />;
    default:
      return <Type aria-hidden className={cls} />;
  }
}

function DatasetSelect({
  datasets,
  value,
  onChange,
}: {
  datasets: Dataset[];
  value: string | null;
  onChange: (ulid: string) => void;
}) {
  const { t } = useTranslation('builder');
  const [open, setOpen] = useState(false);
  const selected = datasets.find((d) => d.ulid === value) ?? null;

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          variant="outline"
          role="combobox"
          aria-expanded={open}
          aria-label={t('dataRail.dataset')}
          className="w-full justify-between font-normal"
        >
          <span className="flex min-w-0 items-center gap-1.5">
            <Database aria-hidden className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
            <span className="truncate">{selected?.name ?? t('dataRail.pickDataset')}</span>
          </span>
          <ChevronsUpDown aria-hidden className="h-3.5 w-3.5 shrink-0 opacity-50" />
        </Button>
      </PopoverTrigger>
      <PopoverContent className="w-[248px] p-0" align="start">
        <Command>
          <CommandInput placeholder={t('dataRail.searchDataset')} />
          <CommandList>
            <CommandEmpty>{t('dataRail.noDataset')}</CommandEmpty>
            <CommandGroup>
              {datasets.map((dataset) => (
                <CommandItem
                  key={dataset.ulid}
                  value={dataset.name}
                  onSelect={() => {
                    onChange(dataset.ulid);
                    setOpen(false);
                  }}
                >
                  <Check
                    aria-hidden
                    className={cn(
                      'mr-1 h-3.5 w-3.5',
                      dataset.ulid === value ? 'opacity-100' : 'opacity-0',
                    )}
                  />
                  {dataset.name}
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

function CatalogChip({
  item,
  mapped,
  onAdd,
}: {
  item: CatalogItem;
  mapped: boolean;
  onAdd: (item: CatalogItem, well: WellId) => void;
}) {
  const { t } = useTranslation('builder');
  const drag = useDraggable({ id: `cat:${item.kind}:${item.name}`, data: { item } });

  return (
    <button
      type="button"
      ref={drag.setNodeRef}
      {...drag.attributes}
      {...drag.listeners}
      onClick={() => onAdd(item, modelDefaultWell(item))}
      aria-label={t('dataRail.addAria', { name: item.label })}
      title={item.name}
      className={cn(
        'flex w-full cursor-grab items-center gap-1.5 rounded-md border border-transparent px-1.5 py-1 text-left text-xs hover:border-border hover:bg-muted',
        mapped && 'border-primary/40 bg-primary/10',
        drag.isDragging && 'opacity-40',
      )}
    >
      <FieldTypeIcon type={item.type} />
      <span className="truncate">{item.label}</span>
      {item.kind === 'metric' && (
        <span className="ml-auto rounded bg-primary/15 px-1 font-mono text-[10px] font-semibold text-foreground">
          fx
        </span>
      )}
    </button>
  );
}

export function DataRail({
  dataset,
  datasetLoading,
  onAdd,
}: {
  dataset: Dataset | null;
  datasetLoading: boolean;
  onAdd: (item: CatalogItem, well: WellId) => void;
}) {
  const { t } = useTranslation('builder');
  const datasets = useReadableDatasets();
  const [search, setSearch] = useState('');
  const searchRef = useRef<HTMLInputElement | null>(null);
  const kind = useBuilderStore((s) => s.kind);
  const setDataset = useBuilderStore((s) => s.setDataset);
  const setPivotDataset = useBuilderStore((s) => s.setPivotDataset);
  const model = useBuilderStore((s) => s.draft.model);
  const pivot = useBuilderStore((s) => s.draft.pivot);

  const datasetUlid = kind === 'pivot' ? pivot.datasetUlid : model.datasetUlid;
  const onDatasetChange = kind === 'pivot' ? setPivotDataset : setDataset;

  const catalog = useMemo(
    () => (dataset ? catalogFromDefinition(dataset.definition) : []),
    [dataset],
  );
  const visible = useMemo(() => searchCatalog(catalog, search), [catalog, search]);

  const mappedRefs = useMemo(
    () =>
      kind === 'pivot'
        ? new Set([
            ...pivot.rows.map((r) => r.field),
            ...pivot.cols.map((c) => c.field),
            ...pivot.values.map((v) => v.metric),
          ])
        : new Set([...model.dimensions.map((d) => d.field), ...model.metrics.map((m) => m.ref)]),
    [kind, model, pivot],
  );

  // Groups keep catalog order: metrics pinned, then one group per table origin.
  const groups = useMemo(() => {
    const out: Array<{ origin: string; items: CatalogItem[] }> = [];
    for (const item of visible) {
      const origin = item.kind === 'metric' ? '__metrics__' : item.origin;
      const group = out.find((g) => g.origin === origin);
      if (group) group.items.push(item);
      else out.push({ origin, items: [item] });
    }
    return out;
  }, [visible]);

  const groupTitle = (origin: string): string => {
    if (origin === '__metrics__') return t('dataRail.metricsGroup');
    if (origin === QUERY_ORIGIN) return t('dataRail.queryGroup');
    if (origin === CALCULATED_ORIGIN) return t('dataRail.calculatedGroup');
    return origin;
  };

  // "/" focuses the search from anywhere in the builder (keyboard path).
  useSlashFocus(searchRef);

  return (
    <div className="flex h-full min-h-0 flex-col gap-2">
      <DatasetSelect
        datasets={datasets.data ?? []}
        value={datasetUlid}
        onChange={(ulid) => onDatasetChange(ulid)}
      />

      {datasetUlid !== null && (
        <>
          <Input
            ref={searchRef}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && visible.length > 0) {
                e.preventDefault();
                const best = visible[0];
                onAdd(best, modelDefaultWell(best));
                setSearch('');
              }
            }}
            placeholder={t('dataRail.searchFields')}
            aria-label={t('dataRail.searchFieldsAria')}
            className="h-8"
          />
          <div className="min-h-0 flex-1 overflow-y-auto pr-1">
            {datasetLoading && (
              <div className="flex flex-col gap-2" aria-hidden>
                <Skeleton className="h-5" />
                <Skeleton className="h-5" />
                <Skeleton className="h-5" />
              </div>
            )}
            {dataset !== null && catalog.length === 0 && (
              <p className="text-xs text-muted-foreground">
                {t('dataRail.emptyDataset')}{' '}
                <Link to={`/models/${dataset.ulid}`} className="text-primary underline">
                  {t('dataRail.openModel')}
                </Link>
              </p>
            )}
            {dataset !== null && catalog.length > 0 && visible.length === 0 && (
              <p className="text-xs text-muted-foreground">{t('dataRail.noFields')}</p>
            )}
            {groups.map((group) => (
              <div key={group.origin} className="mb-2">
                <p className="mb-0.5 px-1.5 text-[10px] font-semibold uppercase tracking-wide text-muted-foreground">
                  {groupTitle(group.origin)}
                </p>
                <div className="flex flex-col">
                  {group.items.map((item) => (
                    <CatalogChip
                      key={`${item.kind}:${item.name}`}
                      item={item}
                      mapped={mappedRefs.has(item.name)}
                      onAdd={onAdd}
                    />
                  ))}
                </div>
              </div>
            ))}
          </div>
        </>
      )}
    </div>
  );
}

/** "/" focuses the field search from anywhere outside an editable element. */
function useSlashFocus(ref: React.RefObject<HTMLInputElement | null>) {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== '/' || event.metaKey || event.ctrlKey || event.altKey) return;
      const target = event.target as HTMLElement | null;
      if (target?.closest('input, textarea, [contenteditable="true"]')) return;
      event.preventDefault();
      ref.current?.focus();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [ref]);
}
