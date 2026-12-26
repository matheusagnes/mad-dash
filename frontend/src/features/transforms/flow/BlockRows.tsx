import { useQuery } from '@tanstack/react-query';
import { Rows3 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSay } from '@/features/lake/lib/say';
import { ResultsGrid } from '@/features/widgets/components/sql/ResultsGrid';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { transformsApi } from '../api';
import { find, upTo, type Flow } from './flow';

export const previewKey = (source: string, flow: Flow, id: string) => [
  'transforms',
  'flow',
  'preview',
  source,
  JSON.stringify(upTo(flow, id)),
];

/** Minutes that an answer is good for, while somebody goes from one block to another. */
const KEPT = 5 * 60_000;

/** The first rows of a block, and how many go in and out. Counting reads them all, so somebody asks for it. */
export function BlockRows({ source, flow, id }: { source: string; flow: Flow; id: string }) {
  const { t } = useTranslation('transforms');
  const key = previewKey(source, flow, id);
  const [asked, setAsked] = useState('');
  const isAsked = asked === JSON.stringify(key);
  const how = { enabled: isAsked, staleTime: KEPT, gcTime: KEPT, retry: false };
  const rows = useQuery({
    queryKey: key,
    queryFn: () => transformsApi.flowPreview(source, upTo(flow, id), id),
    ...how,
  });
  const counts = useQuery({
    queryKey: [...key, 'counts'],
    queryFn: () => transformsApi.flowCounts(source, upTo(flow, id), id),
    ...how,
  });
  const isBusy = rows.isFetching || counts.isFetching;

  return (
    <div className="flex min-w-0 flex-col gap-3 border-t border-border pt-4">
      <Button
        variant="outline"
        size="sm"
        className="self-start"
        disabled={isBusy}
        onClick={() => {
          if (!isAsked) setAsked(JSON.stringify(key));
          else {
            void rows.refetch();
            void counts.refetch();
          }
        }}
      >
        <Rows3 aria-hidden className="mr-1 h-4 w-4" />
        {t('flow.seeRows')}
      </Button>
      {isAsked && (
        <>
          <div aria-live="polite" className="text-sm">
            {counts.isFetching && t('flow.counting')}
            {!counts.isFetching && counts.isError && (
              <p className="text-muted-foreground">
                {t('flow.notCounted')} {errorText(counts.error)}
              </p>
            )}
            {!counts.isFetching && counts.data && <Counts flow={flow} id={id} {...counts.data} />}
          </div>
          {rows.isFetching && <Skeleton className="h-32" />}
          {!rows.isFetching && rows.isError && (
            <p role="alert" className="text-sm font-medium text-destructive">
              {errorText(rows.error)}
            </p>
          )}
          {!rows.isFetching && rows.data && <ResultsGrid result={rows.data} />}
        </>
      )}
    </div>
  );
}

function Counts({
  flow,
  id,
  in: ins,
  out,
  repeated,
}: {
  flow: Flow;
  id: string;
  in: { block: string; rows: number }[];
  out: number;
  repeated: number | null;
}) {
  const { t } = useTranslation('transforms');
  const say = useSay();
  const block = find(flow, id);
  return (
    <div className="flex flex-col gap-2">
      <dl className="flex flex-wrap gap-x-6 gap-y-1">
        {ins.map((one) => (
          <div key={one.block} className="flex gap-1.5">
            <dt className="text-muted-foreground">{t('flow.comesFrom', { block: one.block })}</dt>
            <dd className="font-medium tabular-nums">{say.rows(one.rows)}</dd>
          </div>
        ))}
        <div className="flex gap-1.5">
          <dt className="text-muted-foreground">{t('flow.goesOut')}</dt>
          <dd className="font-medium tabular-nums">{say.rows(out)}</dd>
        </div>
      </dl>
      {repeated !== null && repeated > 0 && (
        <p role="alert" className="rounded-md border border-destructive/50 p-3">
          {t('flow.multiplies', {
            count: repeated,
            keys: say.count(repeated),
            block: ins[1]?.block ?? block?.from[1] ?? '',
            columns: (block?.on ?? []).map(({ right }) => right).join(', '),
          })}
        </p>
      )}
    </div>
  );
}
