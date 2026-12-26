import { type ReactNode, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { LoadFailed } from '@/features/account/LoadFailed';
import { authProblem, brokenRule } from '@/features/auth/password';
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
import { useSignInRules, useUpdateSignInRules, type SignInRulesChange } from './api';
import { AllowedNetworks } from './AllowedNetworks';
import { OpenHours } from './OpenHours';

/** Settings › Security: what the organization asks of whoever enters it. */
export function SignInRulesPanel() {
  const { t } = useTranslation('account');
  const rules = useSignInRules();
  const update = useUpdateSignInRules();
  const [asking, setAsking] = useState(false);
  const without = rules.data?.withoutSecondFactor ?? 0;

  const save = (change: SignInRulesChange) =>
    update.mutate(change, {
      onSuccess: () => toast.success(t('rules.saved')),
      onError: (error) =>
        toast.error(
          brokenRule(error, 'refusePasswords') === 'own_session'
            ? t('rules.ownSession')
            : authProblem(error, t),
        ),
    });

  return (
    <section className="flex flex-col gap-4">
      <h3 className="text-base font-semibold">{t('rules.title')}</h3>
      {rules.isPending && <Skeleton className="h-16 w-full" />}
      {rules.isError && <LoadFailed retry={() => void rules.refetch()} />}
      {rules.data && (
        <>
          <Rule
            name={t('rules.factor')}
            hint={`${t('rules.factorHint')} ${t('rules.without', { count: without })}`}
            on={rules.data.requireSecondFactor}
            disabled={update.isPending}
            onChange={(on) =>
              on && without > 0 ? setAsking(true) : save({ requireSecondFactor: on })
            }
          />
          <Rule
            name={t('rules.passwords')}
            hint={
              <>
                {t('rules.passwordsHint')}{' '}
                {!rules.data.signOn && (
                  <Link to="/settings/sso" className="text-primary underline underline-offset-2">
                    {t('rules.noSignOn')}
                  </Link>
                )}
              </>
            }
            on={rules.data.refusePasswords}
            disabled={update.isPending || (!rules.data.signOn && !rules.data.refusePasswords)}
            onChange={(on) => save({ refusePasswords: on })}
          />
          <AllowedNetworks rules={rules.data} />
          <OpenHours rules={rules.data} />
        </>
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
            <AlertDialogAction onClick={() => save({ requireSecondFactor: true })}>
              {t('rules.confirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}

function Rule({
  name,
  hint,
  on,
  disabled,
  onChange,
}: {
  name: string;
  hint: ReactNode;
  on: boolean;
  disabled: boolean;
  onChange: (on: boolean) => void;
}) {
  const id = useId();
  return (
    <div className="flex items-start justify-between gap-4 rounded-lg border p-4">
      <div className="text-sm">
        <p id={id} className="font-medium">
          {name}
        </p>
        <p id={`${id}-hint`} className="max-w-prose text-muted-foreground">
          {hint}
        </p>
      </div>
      <Switch
        aria-labelledby={id}
        aria-describedby={`${id}-hint`}
        checked={on}
        disabled={disabled}
        onCheckedChange={onChange}
      />
    </div>
  );
}
