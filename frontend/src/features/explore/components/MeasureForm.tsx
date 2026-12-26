/** A metric that only this question has: a function over a column, or the count of the rows. */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  isCalculatedMetric,
  type AggregatedMetric,
  type MetricAgg,
  type NamedMetric,
} from '@/features/datasets/types';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { Button } from '@/shared/ui/button';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { aggregationsFor, freeName } from '../lib/stages';

const ROWS = '*';

export function MeasureForm({
  value,
  catalog,
  onSubmit,
}: {
  value?: NamedMetric;
  catalog: CatalogItem[];
  onSubmit: (measure: AggregatedMetric) => void;
}) {
  const { t } = useTranslation('explore');
  const written = value && !isCalculatedMetric(value) ? value : undefined;
  const [field, setField] = useState(written?.field ?? ROWS);
  const [agg, setAgg] = useState<MetricAgg>(written?.agg ?? 'count');
  const fields = catalog.filter((item) => item.kind === 'field');
  const chosen = fields.find((item) => item.name === field);
  const functions = aggregationsFor(chosen);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-1.5">
        <Label>{t('measure.of')}</Label>
        <Select
          value={field}
          onValueChange={(next) => {
            setField(next);
            setAgg(aggregationsFor(fields.find((item) => item.name === next))[0]);
          }}
        >
          <SelectTrigger aria-label={t('measure.of')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ROWS}>{t('measure.rows')}</SelectItem>
            {fields.map((item) => (
              <SelectItem key={item.name} value={item.name}>
                {item.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {chosen && (
        <div className="flex flex-col gap-1.5">
          <Label>{t('measure.function')}</Label>
          <Select value={agg} onValueChange={(next) => setAgg(next as MetricAgg)}>
            <SelectTrigger aria-label={t('measure.function')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {functions.map((option) => (
                <SelectItem key={option} value={option}>
                  {t(`measure.functions.${option}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {chosen.loose && <p className="text-xs text-muted-foreground">{t('measure.loose')}</p>}
        </div>
      )}
      <Button
        type="button"
        size="sm"
        onClick={() => {
          const label = chosen
            ? t(`measure.labels.${agg}`, { field: chosen.label })
            : t('measure.rows');
          const name = value?.name ?? freeName(chosen ? `${agg}_${field}` : 'rows', catalog);
          onSubmit({ name, label, agg, field });
        }}
      >
        {t('steps.apply')}
      </Button>
    </div>
  );
}
