/** How the number of a metric is written. Without a choice it follows the field it reads. */
import { useTranslation } from 'react-i18next';
import { Label } from '@/shared/ui/label';
import {
  CURRENCIES,
  NUMERIC_SEMANTIC_TYPES,
  type Currency,
  type FieldSemantics,
  type NumericSemanticType,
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
    const { decimals } = formatOptions ?? {};
    onChange({
      semanticType: next as NumericSemanticType,
      formatOptions: {
        ...(decimals !== undefined ? { decimals } : {}),
        ...(next === 'currency' ? { currency: CURRENCIES[0] } : {}),
      },
    });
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
            onChange={(event) =>
              onChange({
                semanticType,
                formatOptions: { ...formatOptions, currency: event.target.value as Currency },
              })
            }
          >
            {CURRENCIES.map((currency) => (
              <option key={currency} value={currency}>
                {currency}
              </option>
            ))}
          </NativeSelect>
        </div>
      )}
      {semanticType !== undefined && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="metric-decimals">{t('metricsTab.decimals')}</Label>
          <NativeSelect
            id="metric-decimals"
            value={formatOptions?.decimals ?? ''}
            onChange={(event) => {
              const rest = { ...formatOptions };
              delete rest.decimals;
              onChange({
                semanticType,
                formatOptions:
                  event.target.value === ''
                    ? rest
                    : { ...rest, decimals: Number(event.target.value) },
              });
            }}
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
    </div>
  );
}
