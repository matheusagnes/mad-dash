import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { hrefOf, PAGE_SIZE, type Subject } from './api';

export const selectClass =
  'h-11 min-w-0 rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring sm:h-9';

export function useErrorText() {
  const { t } = useTranslation('errors');
  return (error: unknown) =>
    t(error instanceof ApiError ? error.code : 'http.unexpected', {
      defaultValue: t('http.unexpected'),
    });
}

export function SubjectLink({ of }: { of: Subject | null }) {
  const { t } = useTranslation('operations');
  if (of === null) return <span className="text-muted-foreground">{t('center.noSubject')}</span>;
  const href = hrefOf(of);
  if (href === null)
    return (
      <span className="break-words text-muted-foreground">
        {of.name} {of.deleted && t('center.deleted')}
      </span>
    );
  return (
    <Link to={href} className="break-words font-medium hover:underline">
      {of.name}
    </Link>
  );
}

/** The states of a list, so that every one of them has the three. */
export function Listed({
  query,
  count,
  empty,
  children,
}: {
  query: { isPending: boolean; isError: boolean; error: unknown; refetch: () => unknown };
  count: number;
  empty: string;
  children: ReactNode;
}) {
  const { t } = useTranslation('common');
  const errorText = useErrorText();
  if (query.isError)
    return (
      <div role="alert" className="flex flex-wrap items-center gap-3 rounded-lg border p-4 text-sm">
        {errorText(query.error)}
        <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
          {t('retry')}
        </Button>
      </div>
    );
  if (query.isPending) return <Skeleton className="h-40 w-full" />;
  if (count === 0)
    return (
      <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
        {empty}
      </p>
    );
  return (
    <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
      {children}
    </ul>
  );
}

export function Pages({
  page,
  total,
  onChange,
}: {
  page: number;
  total: number;
  onChange: (page: number) => void;
}) {
  const { t } = useTranslation('operations');
  if (total <= PAGE_SIZE) return null;
  return (
    <nav aria-label={t('pagination')} className="flex items-center gap-3">
      <Button variant="outline" size="sm" disabled={page === 1} onClick={() => onChange(page - 1)}>
        {t('previous')}
      </Button>
      <span className="text-sm">{t('page', { page })}</span>
      <Button
        variant="outline"
        size="sm"
        disabled={page * PAGE_SIZE >= total}
        onClick={() => onChange(page + 1)}
      >
        {t('next')}
      </Button>
    </nav>
  );
}
