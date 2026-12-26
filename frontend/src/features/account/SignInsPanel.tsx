import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { Switch } from '@/shared/ui/switch';
import { useSignIns, type SignIn } from './api';
import { LoadFailed } from './LoadFailed';
import { when } from './when';

const REFUSED: SignIn['outcome'][] = ['wrong_password', 'wrong_code', 'too_many'];

/** Who signed in and who tried to: to one account, or to the whole organization. */
export function SignInsPanel({ team = false }: { team?: boolean }) {
  const { t, i18n } = useTranslation('account');
  const [page, setPage] = useState(1);
  const [refused, setRefused] = useState(false);
  const signIns = useSignIns(team, page, refused);

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h3 className="text-base font-semibold">{t('signIns.title')}</h3>
          <p className="text-sm text-muted-foreground">
            {t(team ? 'signIns.teamHint' : 'signIns.hint')}
          </p>
        </div>
        {team && (
          <label className="flex min-h-11 items-center gap-2 text-sm">
            <Switch
              checked={refused}
              onCheckedChange={(on) => {
                setRefused(on);
                setPage(1);
              }}
            />
            {t('signIns.only')}
          </label>
        )}
      </header>

      {signIns.isPending && <Skeleton className="h-24 w-full" />}
      {signIns.isError && <LoadFailed retry={() => void signIns.refetch()} />}
      {signIns.data?.items.length === 0 && (
        <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
          {t('signIns.empty')}
        </p>
      )}
      {signIns.data !== undefined && signIns.data.items.length > 0 && (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
          {signIns.data.items.map((one) => (
            <li
              key={one.id}
              className="flex flex-wrap items-baseline gap-x-3 gap-y-1 px-4 py-3 text-sm"
            >
              <span
                className={
                  REFUSED.includes(one.outcome) ? 'font-medium text-destructive' : 'font-medium'
                }
              >
                {t(`signIns.outcomes.${one.outcome}`)}
              </span>
              {one.user && (
                <span className="min-w-0 truncate" title={one.user.email}>
                  {one.user.name}
                </span>
              )}
              <span className="text-xs text-muted-foreground">
                {[
                  one.by
                    ? t('signIns.by', { name: one.by.name })
                    : t(`signIns.methods.${one.method}`),
                  one.device,
                  one.ipAddress,
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </span>
              <time dateTime={one.createdAt} className="ml-auto text-xs text-muted-foreground">
                {when(one.createdAt, i18n.language)}
              </time>
            </li>
          ))}
        </ul>
      )}
      {signIns.data !== undefined && signIns.data.pages > 1 && (
        <div className="flex items-center gap-3 text-sm">
          <Button
            size="sm"
            variant="outline"
            disabled={page === 1}
            onClick={() => setPage(page - 1)}
          >
            {t('signIns.previous')}
          </Button>
          <span className="text-muted-foreground">
            {t('signIns.page', { page, pages: signIns.data.pages })}
          </span>
          <Button
            size="sm"
            variant="outline"
            disabled={page >= signIns.data.pages}
            onClick={() => setPage(page + 1)}
          >
            {t('signIns.next')}
          </Button>
        </div>
      )}
    </section>
  );
}
