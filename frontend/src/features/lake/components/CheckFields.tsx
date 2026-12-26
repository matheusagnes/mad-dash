import { useTranslation } from 'react-i18next';
import { Checkbox } from '@/shared/ui/checkbox';
import { Label } from '@/shared/ui/label';
import { copiedOf, keyOf, type Draft } from '../lib/draft';

/** What has to be true before the new rows are shown to anybody. */
export function CheckFields({
  id,
  draft,
  onChange,
}: {
  id: string;
  draft: Draft;
  onChange: (draft: Draft) => void;
}) {
  const { t } = useTranslation('lake');
  const key = keyOf(draft);
  const boxes = [
    ...(key.length > 0
      ? [
          {
            name: 'unique',
            label: t('checks.unique', { columns: key.join(', ') }),
            checked: draft.unique,
            change: (unique: boolean) => onChange({ ...draft, unique }),
          },
        ]
      : []),
    {
      name: 'drop',
      label: t('checks.drop'),
      checked: draft.drop,
      change: (drop: boolean) => onChange({ ...draft, drop }),
    },
  ];

  return (
    <div className="flex flex-col gap-3">
      {boxes.map(({ name, label, checked, change }) => (
        <div key={name} className="flex items-start gap-2">
          <Checkbox
            id={`${id}-${name}`}
            className="mt-0.5"
            checked={checked}
            onCheckedChange={(value) => change(value === true)}
          />
          <Label htmlFor={`${id}-${name}`} className="leading-5">
            {label}
          </Label>
        </div>
      ))}
      <details className="text-sm">
        <summary className="cursor-pointer rounded text-sm font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
          {t('checks.filled', { count: draft.filled.length })}
        </summary>
        <ul className="mt-2 grid gap-2 sm:grid-cols-2">
          {copiedOf(draft).map((column) => (
            <li key={column.name} className="flex items-center gap-2">
              <Checkbox
                id={`${id}-filled-${column.name}`}
                checked={draft.filled.includes(column.name)}
                onCheckedChange={(checked) =>
                  onChange({
                    ...draft,
                    filled:
                      checked === true
                        ? [...draft.filled, column.name]
                        : draft.filled.filter((name) => name !== column.name),
                  })
                }
              />
              <Label htmlFor={`${id}-filled-${column.name}`} className="min-w-0 break-all">
                {column.name}
              </Label>
            </li>
          ))}
        </ul>
      </details>
    </div>
  );
}

/** What happens when one of them is not true. */
export function WhenItFails({
  holds,
  onChange,
}: {
  holds: boolean;
  onChange: (holds: boolean) => void;
}) {
  const { t } = useTranslation('lake');
  return (
    <fieldset className="flex flex-col gap-2 rounded-lg border border-border p-4">
      <legend className="px-1 text-sm font-medium">{t('checks.fails')}</legend>
      {[true, false].map((value) => (
        <label key={String(value)} className="flex items-start gap-2 text-sm">
          <input
            type="radio"
            name="lake-holds"
            className="mt-0.5 h-4 w-4 accent-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring dark:[color-scheme:dark]"
            checked={holds === value}
            onChange={() => onChange(value)}
          />
          {t(value ? 'checks.holds' : 'checks.anyway')}
        </label>
      ))}
    </fieldset>
  );
}
