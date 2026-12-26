/**
 * DimensionPopover — the ⚙ popover of a dimension row (popover, not modal):
 * label override, date-bucket segmented control with a LIVE sample label
 * ("mar/2026"), the sort control (this field asc/desc or by a metric) and the
 * top-N limit (writes the shared query limit + first orderBy entry).
 *
 * Buckets only render for temporal fields; clicking the active bucket clears
 * it (back to raw values).
 */
import { useId } from 'react';
import { Settings2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { Dataset } from '@/features/datasets/types';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { useBuilderStore } from '../../builder-store';
import { bucketSampleLabel, isTemporal } from '../../lib/model-fields';
import { DATE_BUCKETS, type DateBucket } from '../../types';

const SORT_NONE = '__none__';

export function DimensionPopover({
  dimensionId,
  dataset,
  defaultOpen,
}: {
  dimensionId: string;
  dataset: Dataset | null;
  defaultOpen?: boolean;
}) {
  const { t, i18n } = useTranslation('builder');
  const store = useBuilderStore();
  const model = useBuilderStore((s) => s.draft.model);
  const limit = useBuilderStore((s) => s.draft.limit);
  const labelId = useId();
  const topNId = useId();

  const dimension = model.dimensions.find((d) => d.id === dimensionId);
  if (!dimension) return null;

  const field = dataset?.definition.fields.find((f) => f.name === dimension.field) ?? null;
  const fieldLabel = dimension.label ?? field?.label ?? dimension.field;
  const temporal = field !== null && isTemporal(field.type);

  // The sort control edits the FIRST orderBy entry (v1: single-key ordering).
  const current = model.orderBy[0] ?? null;
  const sortValue = current === null ? SORT_NONE : `${current.ref}|${current.dir}`;
  const sortOptions: Array<{ value: string; label: string }> = [
    { value: SORT_NONE, label: t('dimension.sortNone') },
    { value: `${dimension.field}|asc`, label: t('dimension.sortFieldAsc', { field: fieldLabel }) },
    {
      value: `${dimension.field}|desc`,
      label: t('dimension.sortFieldDesc', { field: fieldLabel }),
    },
    ...[
      ...model.metrics.map(({ ref }) => ({
        ref,
        label:
          dataset?.definition.metrics.find((m) => m.name === ref)?.label ??
          dataset?.definition.fields.find((f) => f.name === ref)?.label ??
          ref,
      })),
      ...model.calculations.map((c) => ({ ref: c.name, label: c.label ?? c.name })),
    ].flatMap(({ ref, label }) => [
      { value: `${ref}|desc`, label: t('dimension.sortMetricDesc', { metric: label }) },
      { value: `${ref}|asc`, label: t('dimension.sortMetricAsc', { metric: label }) },
    ]),
  ];

  const setSort = (value: string) => {
    if (value === SORT_NONE) {
      store.setModelOrderBy([]);
      return;
    }
    const [ref, dir] = value.split('|') as [string, 'asc' | 'desc'];
    store.setModelOrderBy([{ ref, dir }]);
  };

  return (
    <Popover defaultOpen={defaultOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={t('wells.settings', { name: fieldLabel })}
          className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          <Settings2 aria-hidden className="h-3.5 w-3.5" />
        </button>
      </PopoverTrigger>
      <PopoverContent className="flex w-72 flex-col gap-3" align="end">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={labelId}>{t('dimension.label')}</Label>
          <Input
            id={labelId}
            value={dimension.label ?? ''}
            onChange={(e) =>
              store.updateDimension(
                dimensionId,
                { label: e.target.value === '' ? undefined : e.target.value },
                'label',
              )
            }
            onBlur={() => store.endCoalesce()}
            placeholder={field?.label ?? dimension.field}
          />
        </div>

        {temporal && (
          <div className="flex flex-col gap-1.5">
            <Label>{t('dimension.bucket')}</Label>
            <div
              role="radiogroup"
              aria-label={t('dimension.bucket')}
              className="grid grid-cols-5 overflow-hidden rounded-md border border-border text-xs"
            >
              {DATE_BUCKETS.map((bucket: DateBucket) => {
                const active = dimension.bucket === bucket;
                return (
                  <button
                    key={bucket}
                    type="button"
                    role="radio"
                    aria-checked={active}
                    data-bucket={bucket}
                    onClick={() =>
                      store.updateDimension(dimensionId, {
                        bucket: active ? undefined : bucket,
                      })
                    }
                    className={cn(
                      'border-r border-border px-1 py-1.5 last:border-r-0',
                      active ? 'bg-primary text-primary-foreground' : 'hover:bg-muted',
                    )}
                  >
                    {t(`dimension.buckets.${bucket}`)}
                  </button>
                );
              })}
            </div>
            {dimension.bucket !== undefined && (
              <p data-bucket-sample className="text-xs text-muted-foreground">
                {t('dimension.sample', {
                  sample: bucketSampleLabel(dimension.bucket, i18n.language),
                })}
              </p>
            )}
          </div>
        )}

        <div className="flex flex-col gap-1.5">
          <Label>{t('dimension.sort')}</Label>
          <Select value={sortValue} onValueChange={setSort}>
            <SelectTrigger aria-label={t('dimension.sort')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {sortOptions.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <div className="flex flex-col gap-1.5">
          <Label htmlFor={topNId}>{t('dimension.topN')}</Label>
          <Input
            id={topNId}
            type="number"
            min={1}
            value={limit ?? ''}
            onChange={(e) =>
              store.setLimit(e.target.value === '' ? null : Math.max(1, Number(e.target.value)))
            }
            onBlur={() => store.endCoalesce()}
            placeholder={t('dimension.topNPlaceholder')}
          />
          <p className="text-[11px] leading-snug text-muted-foreground">
            {t('dimension.topNHint')}
          </p>
        </div>

        <div className="flex justify-end">
          <Button
            variant="ghost"
            size="sm"
            className="h-7 px-2 text-xs text-destructive hover:text-destructive"
            onClick={() => store.removeDimension(dimensionId)}
          >
            {t('wells.remove', { name: fieldLabel })}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}
