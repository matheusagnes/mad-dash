/** The calculations of a question, under its metrics: add, change and remove. */
import { useState } from 'react';
import { Percent, Plus, Settings2, TriangleAlert, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { problemOf, type Calculation, type CalculationContext } from '../../lib/calculations';
import { CalculationForm } from './CalculationForm';

function CalculationRow({
  calculation,
  context,
  onChange,
  onRemove,
}: {
  calculation: Calculation;
  context: CalculationContext;
  onChange: (calculation: Calculation) => void;
  onRemove: () => void;
}) {
  const { t } = useTranslation('builder');
  const [open, setOpen] = useState(false);
  const label = calculation.label ?? calculation.name;
  const problem = problemOf(calculation, context);

  return (
    <li
      className={cn(
        'flex flex-col rounded-md border bg-background px-1.5 py-1 text-sm shadow-sm',
        problem !== null ? 'border-destructive/60' : 'border-border',
      )}
    >
      <div className="flex items-center gap-1.5">
        <Percent aria-hidden className="h-3.5 w-3.5 shrink-0 text-primary" />
        <span className="min-w-0 flex-1 truncate" title={label}>
          {label}
        </span>
        <Popover open={open} onOpenChange={setOpen}>
          <PopoverTrigger asChild>
            <button
              type="button"
              aria-label={t('wells.settings', { name: label })}
              className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
            >
              <Settings2 aria-hidden className="h-3.5 w-3.5" />
            </button>
          </PopoverTrigger>
          <PopoverContent className="w-72" align="end">
            <CalculationForm
              value={calculation}
              context={context}
              onSubmit={(next) => {
                onChange(next);
                setOpen(false);
              }}
            />
          </PopoverContent>
        </Popover>
        <button
          type="button"
          onClick={onRemove}
          aria-label={t('wells.remove', { name: label })}
          className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          <X aria-hidden className="h-3 w-3" />
        </button>
      </div>
      {problem !== null && (
        <p role="alert" className="mt-0.5 flex items-center gap-1 text-xs text-destructive">
          <TriangleAlert aria-hidden className="h-3 w-3 shrink-0" />
          {t(`calculations.problems.${problem}`)}
        </p>
      )}
    </li>
  );
}

export function CalculationsSection({
  calculations,
  context,
  onChange,
}: {
  calculations: Calculation[];
  context: CalculationContext;
  onChange: (calculations: Calculation[]) => void;
}) {
  const { t } = useTranslation('builder');
  const [open, setOpen] = useState(false);
  const none = context.metrics.length === 0;
  const all = {
    ...context,
    taken: [...context.taken, ...calculations.map((calculation) => calculation.name)],
  };

  return (
    <section
      aria-label={t('calculations.title')}
      className="rounded-lg border border-dashed border-border p-2"
    >
      <div className="mb-1 flex items-center justify-between">
        <span className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
          {t('calculations.title')}
        </span>
        <Popover open={open} onOpenChange={setOpen}>
          <PopoverTrigger asChild>
            <Button
              variant="ghost"
              size="sm"
              disabled={none}
              aria-label={t('calculations.addOne')}
              className="h-7 gap-1 px-2 text-xs text-muted-foreground"
            >
              <Plus aria-hidden className="h-3.5 w-3.5" />
              {t('wells.add')}
            </Button>
          </PopoverTrigger>
          <PopoverContent className="w-72" align="end">
            <CalculationForm
              context={all}
              onSubmit={(calculation) => {
                onChange([...calculations, calculation]);
                setOpen(false);
              }}
            />
          </PopoverContent>
        </Popover>
      </div>
      {calculations.length === 0 ? (
        <p className="py-1 text-xs text-muted-foreground">
          {t(none ? 'calculations.needsMetric' : 'calculations.empty')}
        </p>
      ) : (
        <ul className="flex flex-col gap-1.5">
          {calculations.map((calculation, index) => (
            <CalculationRow
              key={calculation.name}
              calculation={calculation}
              context={all}
              onChange={(next) => onChange(calculations.with(index, next))}
              onRemove={() => onChange(calculations.toSpliced(index, 1))}
            />
          ))}
        </ul>
      )}
    </section>
  );
}
