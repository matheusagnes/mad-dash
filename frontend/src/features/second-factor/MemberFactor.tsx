import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { LoadFailed } from '@/features/account/LoadFailed';
import { when } from '@/features/account/when';
import { authProblem } from '@/features/auth/password';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useMemberFactor, useResetFactor } from './api';

/** For administrators: whether a member has a second factor, and a way out when it is lost. */
export function MemberFactor({ ulid }: { ulid: string }) {
  const { t, i18n } = useTranslation('account');
  const factor = useMemberFactor(ulid);
  const reset = useResetFactor(ulid);
  const [asking, setAsking] = useState(false);

  if (factor.isPending) return <Skeleton className="h-16 w-full" />;
  if (factor.isError) return <LoadFailed retry={() => void factor.refetch()} />;
  const { on, hasPassword, since, kept } = factor.data;

  return (
    <section className="flex flex-col gap-3 rounded-lg border p-4 text-sm">
      <div>
        <h3 className="font-medium">{t('factor.title')}</h3>
        <p className="text-muted-foreground">
          {on
            ? since !== null && t('factor.since', { at: when(since, i18n.language) })
            : t(hasPassword ? 'factor.memberOff' : 'factor.memberProvider')}
          {on && kept !== null && ` ${t(`factor.keptBecause.${kept}`)}`}
        </p>
      </div>
      {on && kept === null && !asking && (
        <Button size="sm" variant="outline" className="self-start" onClick={() => setAsking(true)}>
          {t('factor.reset')}
        </Button>
      )}
      {on && kept === null && asking && (
        <div className="flex flex-col gap-3">
          <p>{t('factor.resetHint')}</p>
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              variant="destructive"
              autoFocus
              disabled={reset.isPending}
              onClick={() =>
                reset.mutate(undefined, {
                  onSuccess: () => {
                    setAsking(false);
                    toast.success(t('factor.resetDone'));
                  },
                  onError: (error) => toast.error(authProblem(error, t)),
                })
              }
            >
              {t('factor.resetConfirm')}
            </Button>
            <Button size="sm" variant="outline" onClick={() => setAsking(false)}>
              {t('common:cancel')}
            </Button>
          </div>
        </div>
      )}
    </section>
  );
}
