/**
 * Searchable IANA time-zone picker.
 *
 * The catalog is ~400 identifiers, so a plain <Select> is unusable — this is
 * the same searchable `cmdk` palette the BYOK model picker uses. Two
 * deviations from cmdk's defaults, both for the size of the list:
 *
 * - `shouldFilter={false}` + our own filter, so we can CAP the rendered rows
 *   (cmdk mounts every item it is given, matched or not).
 * - With an empty search we show the head of the server's order, which puts
 *   the common zones (America/Sao_Paulo first, then BR, UTC, US, EU, Asia)
 *   on top — so the useful ones are visible before anyone types.
 *
 * Clearing is a first-class row, not an empty search: picking it sends `null`,
 * which is what turns date bucketing back off.
 */
import { Check, Loader2, X } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  Command,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
} from '@/shared/ui/command';
import { useTimezones } from '../queries';

/** How many rows we mount at once; the search narrows to what matters. */
const MAX_VISIBLE = 50;

/** "America/Sao_Paulo" → "america sao paulo", so plain-language search hits. */
function normalize(text: string): string {
  return text.toLowerCase().replace(/[_/]/g, ' ');
}

export function TimezoneSelect({
  value,
  disabled = false,
  onChange,
}: {
  value: string | null;
  disabled?: boolean;
  onChange: (zone: string | null) => void;
}) {
  const { t } = useTranslation('settings');
  const [search, setSearch] = useState('');
  const query = useTimezones(!disabled);

  const zones = useMemo(() => query.data ?? [], [query.data]);

  const { visible, total } = useMemo(() => {
    const needle = normalize(search.trim());
    const matches =
      needle === '' ? zones : zones.filter((zone) => normalize(zone).includes(needle));
    return { visible: matches.slice(0, MAX_VISIBLE), total: matches.length };
  }, [zones, search]);

  if (query.isPending && !disabled) {
    return (
      <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
        <Loader2 aria-hidden className="h-3 w-3 animate-spin" />
        {t('organization.timezone.loading')}
      </p>
    );
  }

  if (query.isError) {
    const code = query.error instanceof ApiError ? query.error.code : 'http.unexpected';
    return (
      <div className="flex items-center gap-2">
        <p className="text-xs text-destructive">
          {t(`errors:${code}`, { defaultValue: t('errors:http.unexpected') })}
        </p>
        <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }

  return (
    <Command shouldFilter={false} className="rounded-md border border-border">
      <CommandInput
        value={search}
        onValueChange={setSearch}
        placeholder={t('organization.timezone.search')}
      />
      <CommandList className="max-h-56">
        <CommandGroup>
          <CommandItem value="__clear__" onSelect={() => onChange(null)}>
            <X aria-hidden />
            <span className="flex-1 truncate">{t('organization.timezone.clear')}</span>
            {value === null && <Check aria-hidden className="h-3.5 w-3.5" />}
          </CommandItem>
        </CommandGroup>

        <CommandSeparator />

        <CommandGroup>
          {visible.map((zone) => (
            <CommandItem key={zone} value={zone} onSelect={() => onChange(zone)}>
              <span className="flex-1 truncate font-mono text-xs">{zone}</span>
              {value === zone && <Check aria-hidden className="h-3.5 w-3.5" />}
            </CommandItem>
          ))}
        </CommandGroup>

        {/* Our own empty state, not <CommandEmpty>: with shouldFilter={false}
            cmdk counts every mounted item as a match, and the clear row is
            always mounted — so its built-in empty state would never fire. */}
        {total === 0 && (
          <p className="px-3 py-4 text-center text-xs text-muted-foreground">
            {t('organization.timezone.noMatch')}
          </p>
        )}

        {total > visible.length && (
          <p className="px-3 py-2 text-xs text-muted-foreground">
            {t('organization.timezone.narrow', { shown: visible.length, total })}
          </p>
        )}
      </CommandList>
    </Command>
  );
}
