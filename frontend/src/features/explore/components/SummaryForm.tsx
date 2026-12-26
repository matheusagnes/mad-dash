/** A metric that only this question has, written as a formula over summaries and metrics. */
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { CalculatedMetric } from '@/features/datasets/types';
import { FormulaEditor } from '@/features/formulas/FormulaEditor';
import type { CheckedFormula } from '@/features/formulas/api';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { formulaNames } from '../lib/catalog';
import { freeName } from '../lib/stages';

export function SummaryForm({
  value,
  catalog,
  onSubmit,
}: {
  value?: CalculatedMetric;
  catalog: CatalogItem[];
  onSubmit: (measure: CalculatedMetric) => void;
}) {
  const { t } = useTranslation('explore');
  const [label, setLabel] = useState(value?.label ?? '');
  const [expression, setExpression] = useState(value?.expression ?? '');
  const [checked, setChecked] = useState<CheckedFormula | null>(null);
  const names = useMemo(
    () =>
      formulaNames(
        catalog.filter((item) => item.name !== value?.name),
        true,
      ),
    [catalog, value?.name],
  );
  const complete = expression.trim() !== '' && !checked?.problem;

  return (
    <form
      className="flex flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault();
        if (!complete) return;
        const text = expression.trim();
        const called = label.trim() || text;
        onSubmit({
          ...value,
          name: value?.name ?? freeName(called, catalog),
          label: called,
          expression: text,
        });
      }}
    >
      <FormulaEditor
        label={t('measure.expression')}
        kind="summary"
        names={names}
        value={expression}
        onChange={setExpression}
        onChecked={setChecked}
        autoFocus={!value}
      />
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="explore-measure-label">{t('measure.name')}</Label>
        <Input
          id="explore-measure-label"
          maxLength={100}
          value={label}
          placeholder={expression.trim()}
          onChange={(event) => setLabel(event.target.value)}
        />
      </div>
      <Button type="submit" size="sm" disabled={!complete}>
        {t('steps.apply')}
      </Button>
    </form>
  );
}
