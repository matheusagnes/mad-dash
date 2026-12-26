import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { Button } from '@/shared/ui/button';
import { Label } from '@/shared/ui/label';
import { keyOf, type Draft } from '../lib/draft';

/** What tells one row from another, where the database does not say. The copy proves it. */
export function KeyFields({
  id,
  draft,
  onChange,
}: {
  id: string;
  draft: Draft;
  onChange: (draft: Draft) => void;
}) {
  const { t } = useTranslation('lake');
  const free = draft.keyChoices.filter(
    (name) => !draft.key.includes(name) && keyOf({ ...draft, key: [name] }).length > 0,
  );
  const change = (key: string[]) =>
    onChange({
      ...draft,
      key,
      unique: key.length > 0,
      mode: key.length > 0 ? draft.mode : 'whole',
    });

  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{t('key.title')}</Label>
      {draft.key.length > 0 && (
        <ul className="flex flex-wrap gap-1.5">
          {draft.key.map((name) => (
            <li
              key={name}
              className="flex max-w-full items-center gap-1 rounded-md border border-border bg-muted pl-2 text-sm"
            >
              <span className="min-w-0 break-all">{name}</span>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="h-7 w-7 shrink-0"
                aria-label={t('key.remove', { column: name })}
                onClick={() => change(draft.key.filter((one) => one !== name))}
              >
                <X aria-hidden className="h-3.5 w-3.5" />
              </Button>
            </li>
          ))}
        </ul>
      )}
      <NativeSelect
        id={id}
        className="max-w-xs"
        value=""
        disabled={free.length === 0}
        aria-describedby={`${id}-hint`}
        onChange={(event) => change([...draft.key, event.target.value])}
      >
        <option value="">{t(draft.key.length > 0 ? 'key.another' : 'key.choose')}</option>
        {free.map((name) => (
          <option key={name} value={name}>
            {name}
          </option>
        ))}
      </NativeSelect>
      <p id={`${id}-hint`} className="text-xs text-muted-foreground">
        {t('key.hint')}
      </p>
    </div>
  );
}
