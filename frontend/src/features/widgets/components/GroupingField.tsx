/** Chooses how a date or a number is grouped, in the builder, the pivot and the explorer. */
import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import type { FieldType } from '@/features/datasets/types';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { bucketsFor, type Bucket, type Grouping } from '../lib/grouping';
import { bucketSampleLabel } from '../lib/model-fields';
import type { ColumnType } from '../types';

const RAW = '__raw__';

export function GroupingField({
  type,
  value,
  onChange,
}: {
  type: ColumnType | FieldType | undefined;
  value: Grouping;
  onChange: (next: Grouping) => void;
}) {
  const { t, i18n } = useTranslation('builder');
  const stepId = useId();
  const buckets = bucketsFor(type);
  if (buckets.length === 0) return null;
  const label = t(type === 'number' ? 'dimension.bucketNumbers' : 'dimension.bucket');
  const sample = value.bucket && bucketSampleLabel(value.bucket, i18n.language);

  return (
    <div className="flex flex-col gap-1.5">
      <Label>{label}</Label>
      <Select
        value={value.bucket ?? RAW}
        onValueChange={(next) => onChange(next === RAW ? {} : { bucket: next as Bucket })}
      >
        <SelectTrigger aria-label={label}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={RAW}>{t('dimension.none')}</SelectItem>
          {buckets.map((bucket) => (
            <SelectItem key={bucket} value={bucket}>
              {t(`dimension.buckets.${bucket}`)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {sample && (
        <p data-bucket-sample className="text-xs text-muted-foreground">
          {t('dimension.sample', { sample })}
        </p>
      )}
      {value.bucket === 'range' && (
        <>
          <Label htmlFor={stepId}>{t('dimension.step')}</Label>
          <Input
            id={stepId}
            type="number"
            min={0}
            step="any"
            value={value.step ?? ''}
            placeholder={t('dimension.stepAutomatic')}
            aria-describedby={`${stepId}-hint`}
            onChange={(event) => {
              const step = Number(event.target.value);
              onChange({ bucket: 'range', ...(step > 0 ? { step } : {}) });
            }}
          />
          <p id={`${stepId}-hint`} className="text-xs text-muted-foreground">
            {t('dimension.stepHint')}
          </p>
        </>
      )}
    </div>
  );
}
