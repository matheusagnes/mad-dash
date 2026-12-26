/** The records found in the models that were marked for it. */
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { TextSearch } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { questionHref } from '@/features/explore/lib/links';
import { CommandGroup, CommandItem } from '@/shared/ui/command';
import { searchApi } from '../api';
import { searchKeys } from '../queries';

const SHORTEST = 3;

/** Asks the databases of the customers, so it does not hold the rest of the search. */
export function useRecords(term: string, enabled: boolean) {
  const trimmed = term.trim();
  return useQuery({
    queryKey: [...searchKeys.all, 'records', trimmed],
    queryFn: ({ signal }) => searchApi.records(trimmed, signal),
    enabled: enabled && trimmed.length >= SHORTEST,
    placeholderData: keepPreviousData,
    staleTime: 30_000,
    retry: false,
  });
}

export function RecordHits({
  records: { data },
  onNavigate,
}: {
  records: ReturnType<typeof useRecords>;
  onNavigate: (href: string) => void;
}) {
  const { t } = useTranslation('common');
  if (!data || data.records.length === 0) return null;
  return (
    <CommandGroup heading={t('palette.records')}>
      {data.records.flatMap(({ dataset, field, label, values }) =>
        values.map((value) => (
          <CommandItem
            key={`${dataset.ulid}:${String(value)}`}
            value={`record:${dataset.ulid}:${String(value)}`}
            onSelect={() =>
              onNavigate(
                questionHref({ kind: 'dataset', datasetUlid: dataset.ulid }, [
                  {
                    kind: 'filter',
                    field,
                    fieldType: 'string',
                    op: '=',
                    value: String(value),
                    value2: '',
                  },
                ]),
              )
            }
          >
            <TextSearch aria-hidden className="shrink-0 text-muted-foreground" />
            <span className="min-w-0 flex-1">
              <span className="block truncate">{String(value)}</span>
              <span className="block truncate text-xs text-muted-foreground">
                {`${dataset.name} · ${label}`}
              </span>
            </span>
          </CommandItem>
        )),
      )}
      {!data.whole && (
        <p className="px-2 py-1.5 text-xs text-muted-foreground">{t('palette.recordsPartly')}</p>
      )}
    </CommandGroup>
  );
}
