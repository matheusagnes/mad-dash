/** The first page of a report as the PDF will have it, while somebody writes it. */
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { useReportPages } from './useReportPages';

export function ReportPages({ enabled }: { enabled: boolean }) {
  const { t } = useTranslation(['builder', 'errors']);
  const pages = useReportPages(enabled);

  if (!enabled) {
    return <p className="p-6 text-sm text-muted-foreground">{t('report.needsQuery')}</p>;
  }
  if (pages.isError) {
    const { error } = pages;
    return (
      <div
        role="alert"
        className="flex flex-wrap items-center gap-3 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
      >
        <span>
          {error instanceof ApiError
            ? errorText(error)
            : t('errors:http.unexpected')}
        </span>
        <Button variant="outline" size="sm" onClick={() => void pages.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }

  return (
    <div className="flex h-full min-h-0 flex-col gap-2">
      <p className="text-xs text-muted-foreground">{t('report.pagesHint')}</p>
      <div
        aria-busy={pages.isFetching}
        // The region scrolls, so the keyboard has to reach it.
        tabIndex={0}
        role="region"
        aria-label={t('tabs.pages')}
        className="min-h-0 flex-1 overflow-auto rounded-md bg-muted p-3 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring sm:p-6"
      >
        {pages.data ? (
          <div
            className={`flex flex-col items-center gap-6 transition-opacity ${pages.isFetching ? 'opacity-60' : ''}`}
          >
            {pages.data.pages.map((page, at) => (
              <img
                key={at}
                src={page}
                alt={t(
                  at === pages.data.pages.length - 1 ? 'report.firstPage' : 'report.coverPage',
                )}
                className="w-full max-w-3xl bg-white shadow-md"
              />
            ))}
          </div>
        ) : (
          <Skeleton className="mx-auto aspect-[1/1.414] w-full max-w-3xl" />
        )}
      </div>
    </div>
  );
}
