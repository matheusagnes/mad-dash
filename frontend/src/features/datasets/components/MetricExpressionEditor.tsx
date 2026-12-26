/**
 * The calculation of a metric made of others. Whoever does not write formulas picks the
 * metrics and the operations from buttons, which go where the cursor is.
 */
import { useMemo, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { FormulaEditor, type FormulaWriter } from '@/features/formulas/FormulaEditor';
import type { CheckedFormula } from '@/features/formulas/api';
import { Button } from '@/shared/ui/button';
import type { NamedMetric } from '../types';

const OPERATIONS = [
  ['add', '+', ' + '],
  ['subtract', '−', ' - '],
  ['multiply', '×', ' * '],
  ['divide', '÷', ' / '],
  ['open', '(', '('],
  ['close', ')', ')'],
] as const;

export function MetricExpressionEditor({
  value,
  onChange,
  metrics,
  error,
  onChecked,
}: {
  value: string;
  onChange: (value: string) => void;
  metrics: NamedMetric[];
  error?: string;
  onChecked?: (checked: CheckedFormula | null) => void;
}) {
  const { t } = useTranslation('models');
  const editor = useRef<FormulaWriter>(null);
  const replace = (before: string, after?: string) => editor.current?.insert(before, after);
  const names = useMemo(
    () =>
      metrics.map(({ name, label }) => ({ name, label, type: 'number' as const, metric: true })),
    [metrics],
  );

  return (
    <div className="flex flex-col gap-2">
      <p className="text-xs text-muted-foreground">{t('metricsTab.expressionHelp')}</p>
      {metrics.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('metricsTab.expressionEmpty')}</p>
      ) : (
        <div
          role="group"
          aria-label={t('metricsTab.insertMetric')}
          className="flex max-h-28 flex-wrap gap-1.5 overflow-y-auto"
        >
          {metrics.map((metric) => (
            <Button
              key={metric.name}
              type="button"
              variant="outline"
              size="sm"
              className="h-7 max-w-full px-2 text-xs"
              onClick={() => replace(metric.name)}
            >
              <span className="truncate">{metric.label}</span>
            </Button>
          ))}
        </div>
      )}
      <div role="group" aria-label={t('metricsTab.operations')} className="flex flex-wrap gap-1.5">
        {OPERATIONS.map(([key, sign, text]) => (
          <Button
            key={key}
            type="button"
            variant="secondary"
            size="sm"
            className="h-7 min-w-8 px-2"
            aria-label={t(`metricsTab.operation.${key}`)}
            onClick={() => replace(text)}
          >
            {sign}
          </Button>
        ))}
        <Button
          type="button"
          variant="secondary"
          size="sm"
          className="h-7 px-2 text-xs"
          title={t('metricsTab.totalHelp')}
          onClick={() => replace('total(', ')')}
        >
          {t('metricsTab.operation.total')}
        </Button>
      </div>
      <FormulaEditor
        ref={editor}
        label={t('metricsTab.expression')}
        kind="metric"
        names={names}
        value={value}
        onChange={onChange}
        onChecked={onChecked}
        placeholder={t('metricsTab.expressionPlaceholder')}
        error={error}
      />
    </div>
  );
}
