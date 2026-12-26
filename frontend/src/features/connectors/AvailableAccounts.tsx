import type { UseQueryResult } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { problem, type Adding, type Available, type Service } from './api';
import { Fields, startingValues } from './Fields';

/** The accounts that a connection opens, for somebody to choose which are read. */
export function AvailableAccounts({
  service,
  available,
  onChosen,
}: {
  service: Pick<Service, 'title' | 'options'>;
  available: UseQueryResult<Available[]>;
  onChosen: (accounts: Adding['accounts'], name: string) => void;
}) {
  const { t } = useTranslation('connectors');
  const [chosen, setChosen] = useState<string[]>([]);
  const [search, setSearch] = useState('');
  const [options, setOptions] = useState(() => startingValues(service.options));
  const list = available.data ?? [];
  const wanted = search.trim().toLowerCase();

  if (available.isPending) return <Skeleton className="h-32 w-full" />;
  if (available.isError) {
    return (
      <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
        {problem(available.error, t)}
        <Button size="sm" variant="outline" onClick={() => void available.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }
  if (list.length === 0) return <p className="text-sm">{t('noAvailable')}</p>;

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        onChosen(
          chosen.map((reference) => ({ reference, options })),
          (chosen.length === 1 && list.find((one) => one.id === chosen[0])?.name) || service.title,
        );
      }}
    >
      {list.length > 10 && (
        <Input
          type="search"
          className="max-w-sm"
          aria-label={t('searchAccount')}
          placeholder={t('searchAccount')}
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
      )}
      <ul className="max-h-80 divide-y divide-border overflow-y-auto rounded-md border">
        {list
          .filter((one) => `${one.name} ${one.id}`.toLowerCase().includes(wanted))
          .map((one) => (
            <li key={one.id}>
              <label className="flex min-h-11 cursor-pointer items-center gap-3 px-3 py-2 text-sm">
                <input
                  type="checkbox"
                  className="h-4 w-4 shrink-0 accent-primary"
                  checked={chosen.includes(one.id)}
                  onChange={(event) =>
                    setChosen(
                      event.target.checked
                        ? [...chosen, one.id]
                        : chosen.filter((id) => id !== one.id),
                    )
                  }
                />
                <span className="min-w-0">
                  <span className="block truncate font-medium">{one.name || one.id}</span>
                  <span className="block truncate text-xs text-muted-foreground">
                    {[one.id, one.currency, one.timezone].filter(Boolean).join(' · ')}
                  </span>
                </span>
              </label>
            </li>
          ))}
      </ul>
      <Fields fields={service.options} values={options} wrong={[]} onChange={setOptions} />
      <div>
        <Button type="submit" disabled={chosen.length === 0}>
          {t('next')}
        </Button>
      </div>
    </form>
  );
}
