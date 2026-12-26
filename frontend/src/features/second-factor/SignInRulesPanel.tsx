import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { LoadFailed } from '@/features/account/LoadFailed';
import { authProblem } from '@/features/auth/password';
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
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import { useSignInRules, useUpdateSignInRules } from './api';

/** Settings › Security: what the organization asks of whoever enters it. */
export function SignInRulesPanel() {
  const { t } = useTranslation('account');
  const rules = useSignInRules();
  const update = useUpdateSignInRules();
  const [asking, setAsking] = useState(false);
  const without = rules.data?.withoutSecondFactor ?? 0;

  const save = (requireSecondFactor: boolean) =>
    update.mutate(
      { requireSecondFactor },
      {
        onSuccess: () => toast.success(t('rules.saved')),
        onError: (error) => toast.error(authProblem(error, t)),
      },
    );

  return (
    <section className="flex flex-col gap-4">
      <h3 className="text-base font-semibold">{t('rules.title')}</h3>
      {rules.isPending && <Skeleton className="h-16 w-full" />}
      {rules.isError && <LoadFailed retry={() => void rules.refetch()} />}
      {rules.data && (
        <div className="flex items-start justify-between gap-4 rounded-lg border p-4">
          <div className="text-sm">
            <p id="require-factor" className="font-medium">
              {t('rules.factor')}
            </p>
            <p id="require-factor-hint" className="max-w-prose text-muted-foreground">
              {t('rules.factorHint')} {t('rules.without', { count: without })}
            </p>
          </div>
          <Switch
            aria-labelledby="require-factor"
            aria-describedby="require-factor-hint"
            checked={rules.data.requireSecondFactor}
            disabled={update.isPending}
            onCheckedChange={(on) => (on && without > 0 ? setAsking(true) : save(on))}
          />
        </div>
      )}
      <AlertDialog open={asking} onOpenChange={setAsking}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('rules.confirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('rules.confirmHint', { count: without })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => save(true)}>{t('rules.confirm')}</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}
