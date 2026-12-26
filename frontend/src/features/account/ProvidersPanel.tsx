import { Link2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { authProblem, brokenRule } from '@/features/auth/password';
import { ProofForm } from '@/features/second-factor/ProofForm';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import {
  useAccount,
  useAllowProvider,
  useProviders,
  useRefuseProvider,
  type LinkedProvider,
} from './api';
import { LoadFailed } from './LoadFailed';
import { when } from './when';

type Provider = LinkedProvider['provider'];

/** Settings › My account: which accounts of Google, Microsoft or GitHub open this one. */
export function ProvidersPanel() {
  const { t, i18n } = useTranslation('account');
  const all = useProviders();
  const refuse = useRefuseProvider();
  const [refusing, setRefusing] = useState<Provider | null>(null);
  const [allowing, setAllowing] = useState<Provider | null>(null);

  // An installation without any of them has nothing to say.
  if (all.data?.providers.length === 0) return null;
  return (
    <section className="flex flex-col gap-4">
      <header>
        <h3 className="text-base font-semibold">{t('providers.title')}</h3>
        <p className="max-w-prose text-sm text-muted-foreground">{t('providers.hint')}</p>
      </header>
      {all.isPending && <Skeleton className="h-16 w-full max-w-sm" />}
      {all.isError && <LoadFailed retry={() => void all.refetch()} />}
      {all.data?.mine === false && (
        <p className="max-w-prose text-sm text-muted-foreground">{t('providers.company')}</p>
      )}
      {all.data?.mine && (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
          {all.data.providers.map((one) => {
            const name = t(`signIns.methods.${one.provider}`);
            return (
              <li
                key={`${one.provider} ${one.linkedAt}`}
                className="flex flex-wrap items-center gap-3 px-4 py-3"
              >
                <Link2 className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                <div className="min-w-0 flex-1 basis-48">
                  <p className="break-words text-sm font-medium">
                    {[name, one.email].filter(Boolean).join(' · ')}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {!one.opens
                      ? t('providers.refused')
                      : one.linkedAt === null
                        ? t('providers.byAddress')
                        : t('providers.linked', { at: when(one.linkedAt, i18n.language) })}
                  </p>
                </div>
                <Button
                  size="sm"
                  variant="outline"
                  aria-label={t(one.opens ? 'providers.refuseOne' : 'providers.allowOne', { name })}
                  onClick={() => (one.opens ? setRefusing : setAllowing)(one.provider)}
                >
                  {t(one.opens ? 'providers.refuse' : 'providers.allow')}
                </Button>
                {allowing === one.provider && (
                  <div className="basis-full">
                    <Allow provider={one.provider} onEnd={() => setAllowing(null)} />
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}

      <AlertDialog open={refusing !== null} onOpenChange={(open) => !open && setRefusing(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('providers.refuseTitle', {
                name: refusing === null ? '' : t(`signIns.methods.${refusing}`),
              })}
            </AlertDialogTitle>
            <AlertDialogDescription>{t('providers.refuseHint')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (refusing === null) return;
                refuse.mutate(refusing, {
                  onSuccess: () => toast.success(t('providers.done')),
                  onError: (error) =>
                    toast.error(
                      brokenRule(error, 'provider') === 'only_way_in'
                        ? t('providers.onlyWayIn')
                        : authProblem(error, t),
                    ),
                });
              }}
            >
              {t('providers.refuse')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}

function Allow({ provider, onEnd }: { provider: Provider; onEnd: () => void }) {
  const { t } = useTranslation('account');
  const account = useAccount();
  const allow = useAllowProvider();
  const name = t(`signIns.methods.${provider}`);

  if (!account.data) return <Skeleton className="h-24 w-full max-w-sm" />;
  return (
    <ProofForm
      hasPassword={account.data.hasPassword}
      hasFactor={account.data.secondFactor.on}
      hint={t('providers.allowHint', { name })}
      action={t('providers.allow')}
      pending={allow.isPending}
      error={allow.error}
      onSubmit={(proof) =>
        allow.mutate(
          { provider, ...proof },
          {
            onSuccess: () => {
              toast.success(t('providers.allowed', { name }));
              onEnd();
            },
          },
        )
      }
      onCancel={onEnd}
    />
  );
}
