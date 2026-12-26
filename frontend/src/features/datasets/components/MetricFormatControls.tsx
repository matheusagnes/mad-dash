/** How the number of a metric is written. Without a choice it follows the field it reads. */
import { useTranslation } from 'react-i18next';
import { NumberField, TextField } from '@/features/widgets/components/prefs/fields';
import { Label } from '@/shared/ui/label';
import {
  CURRENCIES,
  NUMERIC_SEMANTIC_TYPES,
  TIME_UNITS,
  type Currency,
  type FieldSemantics,
  type FormatOptions,
  type NumericSemanticType,
  type TimeUnit,
} from '../types';
import { NativeSelect } from './NativeSelect';

const DECIMALS = [0, 1, 2, 3, 4, 5, 6];

export function MetricFormatControls({
  value,
  onChange,
}: {
  value: FieldSemantics;
  onChange: (value: FieldSemantics) => void;
}) {
  const { t } = useTranslation('models');
  const { semanticType, formatOptions } = value;

  const choose = (next: string) => {
    if (next === '') return onChange({});
    const kept = { ...formatOptions };
    delete kept.currency;
    delete kept.unit;
    if (next === 'currency') kept.currency = CURRENCIES[0];
    if (next === 'duration') kept.unit = 'seconds';
    onChange({ semanticType: next as NumericSemanticType, formatOptions: kept });
  };
  const patch = (change: FormatOptions) => {
    const next = { ...formatOptions, ...change };
    for (const key of Object.keys(next) as Array<keyof FormatOptions>) {
      if (next[key] === undefined) delete next[key];
    }
    onChange({ semanticType, formatOptions: next });
  };

  return (
    <div className="flex flex-wrap items-end gap-3">
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="metric-format">{t('metricsTab.format')}</Label>
        <NativeSelect
          id="metric-format"
          value={semanticType ?? ''}
          onChange={(event) => choose(event.target.value)}
        >
          <option value="">{t('metricsTab.formatAuto')}</option>
          {NUMERIC_SEMANTIC_TYPES.map((option) => (
            <option key={option} value={option}>
              {t(`semanticTypes.${option}`)}
            </option>
          ))}
        </NativeSelect>
      </div>
      {semanticType === 'currency' && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="metric-currency">{t('fields.currency')}</Label>
          <NativeSelect
            id="metric-currency"
            value={formatOptions?.currency ?? CURRENCIES[0]}
            onChange={(event) => patch({ currency: event.target.value as Currency })}
          >
            {CURRENCIES.map((currency) => (
              <option key={currency} value={currency}>
                {currency}
              </option>
            ))}
          </NativeSelect>
        </div>
      )}
      {semanticType === 'duration' && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="metric-unit">{t('builder:format.unit')}</Label>
          <NativeSelect
            id="metric-unit"
            value={formatOptions?.unit ?? 'seconds'}
            onChange={(event) => patch({ unit: event.target.value as TimeUnit })}
          >
            {TIME_UNITS.map((unit) => (
              <option key={unit} value={unit}>
                {t(`builder:format.units.${unit}`)}
              </option>
            ))}
          </NativeSelect>
        </div>
      )}
      {semanticType !== undefined && semanticType !== 'duration' && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="metric-decimals">{t('metricsTab.decimals')}</Label>
          <NativeSelect
            id="metric-decimals"
            value={formatOptions?.decimals ?? ''}
            onChange={(event) =>
              patch({
                decimals: event.target.value === '' ? undefined : Number(event.target.value),
              })
            }
          >
            <option value="">{t('metricsTab.decimalsAuto')}</option>
            {DECIMALS.map((count) => (
              <option key={count} value={count}>
                {count}
              </option>
            ))}
          </NativeSelect>
        </div>
      )}
      {semanticType !== undefined && (
        <div className="grid w-full grid-cols-1 gap-3 sm:grid-cols-3">
          <TextField
            label={t('builder:format.prefix')}
            maxLength={12}
            value={formatOptions?.prefix}
            onChange={(prefix) => patch({ prefix })}
          />
          <TextField
            label={t('builder:format.suffix')}
            maxLength={12}
            value={formatOptions?.suffix}
            onChange={(suffix) => patch({ suffix })}
          />
          {semanticType !== 'duration' && (
            <NumberField
              label={t('builder:format.scale')}
              hint={t('builder:format.scaleHint')}
              placeholder="1"
              value={formatOptions?.scale}
              onChange={(scale) => patch({ scale: scale || undefined })}
            />
          )}
        </div>
      )}
    </div>
  );
}
