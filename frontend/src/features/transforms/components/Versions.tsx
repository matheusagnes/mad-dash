import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSay } from '@/features/lake/lib/say';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { isRunning } from '../lib/state';
import { useRestoreTransform, useTransformVersions } from '../queries';
import type { Transform } from '../types';
import { ErrorBox, useProblem } from './ErrorBox';

const PAGE = 20;

/** What the table was made of each time somebody saved it. The first one is the one of now. */
export function Versions({ made }: { made: Transform }) {
  const { t } = useTranslation('transforms');
  const say = useSay();
  const problem = useProblem();
  const [page, setPage] = useState(1);
  const all = useTransformVersions(made.ulid, page);
  const restore = useRestoreTransform();

  return (
    <section className="flex flex-col gap-3">
      <h2 className="text-sm font-semibold">{t('versions.title')}</h2>
      {all.isPending && <Skeleton className="h-24" />}
      {all.isError && <ErrorBox error={all.error} retry={all.refetch} />}
      {all.isSuccess && (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border text-sm">
          {all.data.versions.map((one, i) => (
            <li key={one.version} className="flex flex-col gap-2 px-3 py-2">
              <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                <span className="font-medium">{t('versions.one', { number: one.version })}</span>
                <span className="min-w-0 flex-1 basis-48 text-xs text-muted-foreground">
                  {say.moment(one.createdAt)}
                  {one.createdBy && ` · ${one.createdBy.name}`}
                  {' · '}
                  {one.restoredFrom !== null
                    ? t('versions.restored', { number: one.restoredFrom })
                    : (one.changes[0]?.changed ?? [])
                        .map((part) => t(`versions.parts.${part}`))
                        .join(', ') || t('versions.first')}
                </span>
                {page === 1 && i === 0 ? (
                  <span className="text-xs text-muted-foreground">{t('versions.current')}</span>
                ) : (
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={restore.isPending || isRunning(made)}
                    aria-label={t('versions.restoreOne', { number: one.version })}
                    onClick={() =>
                      restore.mutate(
                        { ulid: made.ulid, version: one.version },
                        {
                          onSuccess: () => toast.success(t('versions.done')),
                          onError: (error) => toast.error(problem(error)),
                        },
                      )
                    }
                  >
                    {t('versions.restore')}
                  </Button>
                )}
              </div>
              {(one.content.sql ?? one.content.code) && (
                <details className="text-xs">
                  <summary className="w-fit cursor-pointer rounded text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
                    {t('versions.see')}
                  </summary>
                  <pre className="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-words rounded bg-muted p-2 font-mono">
                    {one.content.sql ?? one.content.code}
                  </pre>
                </details>
              )}
            </li>
          ))}
        </ul>
      )}
      {all.isSuccess && all.data.total > PAGE && (
        <div className="flex justify-end gap-2">
          <Button
            size="sm"
            variant="outline"
            disabled={page === 1}
            onClick={() => setPage(page - 1)}
          >
            {t('runs.newer')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={page * PAGE >= all.data.total}
            onClick={() => setPage(page + 1)}
          >
            {t('runs.older')}
          </Button>
        </div>
      )}
    </section>
  );
}
