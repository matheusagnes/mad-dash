/** Searches the analyses and takes one of them, for what goes inside of a card. */
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { useOwnWidgets, useWidgetLibrary } from '../queries';

interface Props {
  dashUlid: string;
  label: string;
  hint?: string;
  /** The ones that are somewhere in the dashboard already: each one is there only once. */
  used: ReadonlySet<string>;
  disabled?: boolean;
  onPick: (widget: { ulid: string; name: string }) => void;
}

export function WidgetPicker({ dashUlid, label, hint, used, disabled = false, onPick }: Props) {
  const { t } = useTranslation('dash');
  const id = useId();
  const [search, setSearch] = useState('');
  const own = useOwnWidgets(dashUlid, search, !disabled);
  const library = useWidgetLibrary(search, !disabled);
  const widgets = [...(own.data ?? []), ...(library.data ?? [])].filter(
    ({ ulid }) => !used.has(ulid),
  );
  const isPending = own.isPending || library.isPending;

  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={`${id}-search`}>{label}</Label>
      <Input
        id={`${id}-search`}
        type="search"
        value={search}
        disabled={disabled}
        placeholder={t('modal.searchPlaceholder')}
        aria-describedby={hint ? `${id}-hint` : undefined}
        onChange={(event) => setSearch(event.target.value)}
      />
      {hint && (
        <p id={`${id}-hint`} className="text-xs text-muted-foreground">
          {hint}
        </p>
      )}
      {!disabled && (
        <ul className="max-h-40 overflow-y-auto rounded-md border" aria-label={label}>
          {widgets.map(({ ulid, name }) => (
            <li key={ulid}>
              <button
                type="button"
                className="w-full truncate px-3 py-2 text-left text-sm hover:bg-secondary focus-visible:bg-secondary focus-visible:outline-none"
                onClick={() => onPick({ ulid, name })}
              >
                {name}
              </button>
            </li>
          ))}
          {widgets.length === 0 && (
            <li className="px-3 py-2 text-sm text-muted-foreground" role="status">
              {library.isError
                ? t('picker.failed')
                : isPending
                  ? t('picker.loading')
                  : t('modal.empty')}
            </li>
          )}
        </ul>
      )}
    </div>
  );
}
