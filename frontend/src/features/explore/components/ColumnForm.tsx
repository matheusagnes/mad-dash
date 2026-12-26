/** A column written for this question: a name for people, a type and the expression. */
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FIELD_TYPES, type CalculatedField, type FieldType } from '@/features/datasets/types';
import { FormulaEditor } from '@/features/formulas/FormulaEditor';
import type { CheckedFormula } from '@/features/formulas/api';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { formulaNames } from '../lib/catalog';
import { freeName } from '../lib/stages';

export function ColumnForm({
  value,
  catalog,
  onSubmit,
}: {
  value?: CalculatedField;
  catalog: CatalogItem[];
  onSubmit: (column: CalculatedField) => void;
}) {
  const { t } = useTranslation('explore');
  const { t: tm } = useTranslation('models');
  const [label, setLabel] = useState(value?.label ?? '');
  /** Null until somebody says it: the formula tells the type of what it gives. */
  const [said, setType] = useState<FieldType | null>(value?.type ?? null);
  const [expression, setExpression] = useState(value?.expression ?? '');
  const [checked, setChecked] = useState<CheckedFormula | null>(null);
  const [given, setGiven] = useState<FieldType>('number');
  const type = said ?? given;
  const names = useMemo(
    () =>
      formulaNames(
        catalog.filter((item) => item.name !== value?.name),
        false,
      ),
    [catalog, value?.name],
  );
  const complete = label.trim() !== '' && expression.trim() !== '' && !checked?.problem;

  return (
    <form
      className="flex flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault();
        if (!complete) return;
        onSubmit({
          // What the later steps call it stays when only its label changes.
          name: value?.name ?? freeName(label, catalog),
          label: label.trim(),
          type,
          expression: expression.trim(),
        });
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="explore-column-label">{t('column.label')}</Label>
        <Input
          id="explore-column-label"
          value={label}
          onChange={(event) => setLabel(event.target.value)}
        />
      </div>
      <FormulaEditor
        label={t('column.expression')}
        kind="field"
        names={names}
        value={expression}
        onChange={setExpression}
        onChecked={(next) => {
          setChecked(next);
          if (next?.type) setGiven(next.type);
        }}
        placeholder={t('column.placeholder')}
      />
      <div className="flex flex-col gap-1.5">
        <Label>{t('column.type')}</Label>
        <Select value={type} onValueChange={(next) => setType(next as FieldType)}>
          <SelectTrigger aria-label={t('column.type')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {FIELD_TYPES.map((option) => (
              <SelectItem key={option} value={option}>
                {tm(`types.${option}`)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <Button type="submit" size="sm" disabled={!complete}>
        {t('steps.apply')}
      </Button>
    </form>
  );
}
