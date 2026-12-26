/**
 * The calculation of a metric made of others. Whoever does not write formulas picks the
 * metrics and the operations from buttons, which go where the cursor is.
 */
import { useLayoutEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Label } from '@/shared/ui/label';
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
}: {
  value: string;
  onChange: (value: string) => void;
  metrics: NamedMetric[];
  error?: string;
}) {
  const { t } = useTranslation('models');
  const input = useRef<HTMLTextAreaElement>(null);
  const cursor = useRef<number | null>(null);
  useLayoutEffect(() => {
    if (cursor.current === null) return;
    input.current?.focus();
    input.current?.setSelectionRange(cursor.current, cursor.current);
    cursor.current = null;
  }, [value]);

  const replace = (before: string, after = '') => {
    const { selectionStart: from, selectionEnd: to } = input.current ?? {
      selectionStart: value.length,
      selectionEnd: value.length,
    };
    const inside = after === '' ? '' : value.slice(from, to);
    onChange(value.slice(0, from) + before + inside + after + value.slice(to));
    cursor.current = from + before.length + inside.length;
  };

  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor="metric-expression">{t('metricsTab.expression')}</Label>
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
      <textarea
        id="metric-expression"
        ref={input}
        rows={3}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        placeholder={t('metricsTab.expressionPlaceholder')}
        spellCheck={false}
        aria-invalid={error !== undefined}
        aria-describedby={error ? 'metric-expression-error' : undefined}
        className="flex w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-sm ring-offset-background placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
      />
      {error && (
        <p id="metric-expression-error" role="alert" className="text-xs text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}
