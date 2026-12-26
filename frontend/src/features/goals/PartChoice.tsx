/** Whose the values of the grid are: everything together, or one branch, person or customer. */
import { Plus } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { useDatasetFieldValues } from '@/features/datasets/queries';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { EACH_CUSTOMER, type OpenGoal } from './api';

export function PartChoice({
  goal,
  added,
  value,
  onChange,
  onAdd,
}: {
  goal: OpenGoal;
  /** The ones that somebody typed, or that came in a spreadsheet. */
  added: string[];
  value: string;
  onChange: (part: string) => void;
  onAdd: (part: string) => void;
}) {
  const { t } = useTranslation('goals');
  const id = useId();
  const [typed, setTyped] = useState('');
  const isByCustomer = goal.by === EACH_CUSTOMER;
  const found = useDatasetFieldValues(goal.dataset.ulid, isByCustomer ? null : goal.by);

  const has = new Set(goal.values.flatMap(({ part }) => part ?? []));
  const parts = isByCustomer
    ? (goal.customers ?? []).map(({ ulid, name }) => ({ part: ulid, name }))
    : [
        ...new Set([
          ...has,
          ...added,
          ...(found.data?.values ?? []).flatMap((one) =>
            typeof one === 'string' || typeof one === 'number' ? String(one) : [],
          ),
        ]),
      ]
        .filter((part) => part !== '')
        .sort((a, b) => a.localeCompare(b, undefined, { numeric: true }))
        .map((part) => ({ part, name: part }));

  return (
    <div className="flex flex-wrap items-end gap-3">
      <div className="flex min-w-0 flex-1 basis-56 flex-col gap-1.5">
        <Label htmlFor={`${id}-part`}>{t('partOf')}</Label>
        <NativeSelect
          id={`${id}-part`}
          value={value}
          onChange={(event) => onChange(event.target.value)}
        >
          <option value="">{t('whole')}</option>
          {parts.map(({ part, name }) => (
            <option key={part} value={part}>
              {has.has(part) ? `${name} ✓` : name}
            </option>
          ))}
        </NativeSelect>
      </div>
      {!isByCustomer && goal.canEdit && (
        <form
          className="flex min-w-0 flex-1 basis-56 items-end gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            if (!typed.trim()) return;
            onAdd(typed.trim());
            setTyped('');
          }}
        >
          <div className="flex min-w-0 flex-1 flex-col gap-1.5">
            <Label htmlFor={`${id}-other`}>{t('otherPart')}</Label>
            <Input
              id={`${id}-other`}
              maxLength={191}
              value={typed}
              onChange={(event) => setTyped(event.target.value)}
            />
          </div>
          <Button type="submit" variant="outline" disabled={!typed.trim()}>
            <Plus aria-hidden className="h-4 w-4" />
            {t('addPart')}
          </Button>
        </form>
      )}
      <p className="basis-full text-xs text-muted-foreground">{t('partHint')}</p>
    </div>
  );
}
