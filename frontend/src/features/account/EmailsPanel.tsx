import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import { useAccount, useChangeEmails } from './api';
import { LoadFailed } from './LoadFailed';

export function EmailsPanel() {
  const { t } = useTranslation('account');
  const account = useAccount();
  const change = useChangeEmails();
  const id = useId();

  return (
    <section className="flex flex-col gap-4">
      <h3 className="text-base font-semibold">{t('emails.title')}</h3>
      {account.isPending && <Skeleton className="h-12 w-full max-w-sm" />}
      {account.isError && <LoadFailed retry={() => void account.refetch()} />}
      {account.data && (
        <div className="flex max-w-prose items-start gap-3">
          <Switch
            id={id}
            aria-describedby={`${id}-hint`}
            checked={change.isPending ? change.variables : account.data.commentEmails}
            disabled={change.isPending}
            onCheckedChange={(comments) =>
              change.mutate(comments, {
                onSuccess: () => toast.success(t('emails.saved')),
                onError: (error) => toast.error(errorText(error, t('failed'))),
              })
            }
          />
          <div className="space-y-1">
            <Label htmlFor={id}>{t('emails.comments')}</Label>
            <p id={`${id}-hint`} className="text-sm text-muted-foreground">
              {t('emails.hint')}
            </p>
          </div>
        </div>
      )}
    </section>
  );
}
