import { useQuery } from '@tanstack/react-query';
import { Rows3 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { exploreApi } from '@/features/explore/api';
import { stageSpec } from '@/features/explore/lib/question-spec';
import type { ExploreQuestion } from '@/features/explore/types';
import { useSay } from '@/features/lake/lib/say';
import { specHash } from '@/features/widgets/lib/spec-hash';
import type { ModelWidgetSpec, PreviewResult } from '@/features/widgets/types';
import { errorText } from '@/lib/error-text';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';

const ROWS = 50;
const KEPT = 5 * 60_000;
const COUNT = 'rows_of_the_answer';

/** One more question about the answer: how many rows it has. */
function counting(spec: ModelWidgetSpec): ModelWidgetSpec {
  const last = {
    dimensions: [],
    metrics: [COUNT],
    measures: [{ name: COUNT, label: COUNT, agg: 'count' as const, field: '*' }],
    filters: [],
    orderBy: [],
  };
  return { ...spec, query: { ...spec.query, steps: [...(spec.query.steps ?? []), last] } };
}

function countedIn({ block }: PreviewResult): number | null {
  if (block.type !== 'table') return null;
  const [column] = block.columns;
  const value = column && Number(block.rows[0]?.[column.key]);
  return typeof value === 'number' && Number.isFinite(value) ? value : null;
}

/** The first rows of one part of a question, and how many there are, as the explorer asks for them. */
export function QuestionRows({ question, stage }: { question: ExploreQuestion; stage: number }) {
  const { t } = useTranslation('transforms');
  const say = useSay();
  const spec = stageSpec(question, stage);
  const key = specHash([question.source, spec]);
  const [asked, setAsked] = useState('');
  const how = { enabled: asked === key, staleTime: KEPT, gcTime: KEPT, retry: false };
  const ask = (some: ModelWidgetSpec, size: number) => (signal: AbortSignal) =>
    exploreApi.preview({ ...question.source, kind: 'model', spec: some, size }, signal);
  const rows = useQuery({
    queryKey: ['transforms', 'question', key],
    queryFn: ({ signal }) => ask(spec, ROWS)(signal),
    ...how,
  });
  const count = useQuery({
    queryKey: ['transforms', 'question', key, 'count'],
    queryFn: async ({ signal }) => countedIn(await ask(counting(spec), 1)(signal)),
    ...how,
  });

  return (
    <div className="flex min-w-0 flex-col gap-3">
      <Button
        variant="outline"
        size="sm"
        className="self-start"
        disabled={rows.isFetching || count.isFetching}
        onClick={() => {
          if (asked !== key) setAsked(key);
          else {
            void rows.refetch();
            void count.refetch();
          }
        }}
      >
        <Rows3 aria-hidden className="mr-1 h-4 w-4" />
        {t('flow.seeRows')}
      </Button>
      {asked === key && (
        <>
          <p aria-live="polite" className="text-sm">
            {count.isFetching
              ? t('flow.counting')
              : count.isError || count.data == null
                ? t('flow.notCounted')
                : `${t('flow.goesOut')} ${say.rows(count.data)}`}
          </p>
          {rows.isFetching && <Skeleton className="h-32" />}
          {!rows.isFetching && rows.isError && (
            <p role="alert" className="text-sm font-medium text-destructive">
              {errorText(rows.error)}
            </p>
          )}
          {!rows.isFetching && rows.data && (
            <div className="md-blocks max-h-96 overflow-auto">
              <BlockRenderer block={rows.data.block} />
            </div>
          )}
        </>
      )}
    </div>
  );
}
