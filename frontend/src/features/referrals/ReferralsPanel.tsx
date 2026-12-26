import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { when } from '@/features/account/when';
import { useCopy } from '@/lib/clipboard';
import { api } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';

interface Referrals {
  /** Null until somebody asks for the link. */
  url: string | null;
  brought: { createdAt: string; active: boolean }[];
}

const path = '/api/v1/referrals';

/** Settings › Referrals, for administrators: the link to bring others, and who came with it. */
export function ReferralsPanel() {
  const { t, i18n } = useTranslation('referrals');
  const client = useQueryClient();
  const query = useQuery({ queryKey: ['referrals'], queryFn: () => api.get<Referrals>(path) });
  const join = useMutation({
    mutationFn: () => api.post<Referrals>(path),
    onSuccess: (now) => client.setQueryData(['referrals'], now),
  });
  const { copied, copy } = useCopy();
  const url = query.data?.url ?? null;
  const brought = query.data?.brought ?? [];

  return (
    <section aria-labelledby="referrals-title" className="flex flex-col gap-4">
      <header>
        <h2 id="referrals-title" className="text-base font-semibold">
          {t('title')}
        </h2>
        <p className="max-w-3xl text-sm text-muted-foreground">{t('hint')}</p>
      </header>

      {query.isPending && <Skeleton className="h-16 w-full" />}
      {(query.isError || join.isError) && (
        <p role="alert" className="text-sm font-medium text-destructive">
          {t('failed')}
        </p>
      )}
      {query.isSuccess && url === null && (
        <Button className="self-start" disabled={join.isPending} onClick={() => join.mutate()}>
          {t('start')}
        </Button>
      )}
      {url !== null && (
        <>
          <div className="flex max-w-xl flex-col gap-1.5">
            <label htmlFor="referral-link" className="text-sm font-medium">
              {t('link')}
            </label>
            <div className="flex gap-2">
              <Input
                id="referral-link"
                readOnly
                value={url}
                onFocus={(event) => event.target.select()}
              />
              <Button variant="outline" onClick={() => void copy(url)}>
                {t(copied ? 'copied' : 'copy')}
              </Button>
            </div>
          </div>
          <div className="rounded-lg border bg-card">
            <p className="p-4 text-sm font-medium">
              {brought.length === 0 ? t('empty') : t('total', { count: brought.length })}
            </p>
            {brought.length > 0 && (
              <ul className="divide-y border-t text-sm">
                {brought.map((one, at) => (
                  <li key={at} className="flex justify-between gap-3 px-4 py-2.5">
                    {t('joined', { at: when(one.createdAt, i18n.language) })}
                    {!one.active && <span className="text-muted-foreground">{t('left')}</span>}
                  </li>
                ))}
              </ul>
            )}
          </div>
          <p className="text-xs text-muted-foreground">{t('privacy')}</p>
        </>
      )}
    </section>
  );
}
