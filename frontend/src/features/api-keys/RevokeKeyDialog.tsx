import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { LoadFailed } from '@/features/account/LoadFailed';
import { when } from '@/features/account/when';
import { authProblem } from '@/features/auth/password';
import {
  AlertDialog,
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
import { useOpenedByKey, useRevokeApiKey, type ApiKey } from './api';

/** What the key opened to people outside works without it, so the question says what that is. */
export function RevokeKeyDialog({ apiKey, onClose }: { apiKey: ApiKey; onClose: () => void }) {
  const { t, i18n } = useTranslation('apiKeys');
  const opened = useOpenedByKey(apiKey.id);
  const revoke = useRevokeApiKey();
  const [withdraw, setWithdraw] = useState(false);
  const links = opened.data?.publicLinks ?? [];
  const tokens = opened.data?.embedTokens ?? 0;

  return (
    <AlertDialog open onOpenChange={(open) => !open && !revoke.isPending && onClose()}>
      <AlertDialogContent className="max-h-[90dvh] overflow-y-auto">
        <AlertDialogHeader>
          <AlertDialogTitle>{t('revokeNamed', { name: apiKey.name })}</AlertDialogTitle>
          <AlertDialogDescription>{t('revokeHint')}</AlertDialogDescription>
        </AlertDialogHeader>
        <div className="flex flex-col gap-3 text-sm">
          {opened.isPending && <Skeleton className="h-16 w-full" />}
          {opened.isError && <LoadFailed retry={() => void opened.refetch()} />}
          {opened.data && links.length === 0 && tokens === 0 && <p>{t('openedNothing')}</p>}
          {links.length > 0 && (
            <div>
              <p id="opened-links" className="font-medium">
                {t('openedLinks', { count: links.length })}
              </p>
              <ul
                aria-labelledby="opened-links"
                className="mt-2 max-h-40 divide-y divide-border overflow-y-auto rounded-md border"
              >
                {links.map((link) => (
                  <li key={link.dashboard} className="flex flex-wrap gap-x-3 px-3 py-2">
                    <span className="min-w-0 truncate">{link.name}</span>
                    <time
                      dateTime={link.createdAt}
                      className="ml-auto text-xs leading-5 text-muted-foreground"
                    >
                      {when(link.createdAt, i18n.language)}
                    </time>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {tokens > 0 && (
            <p>
              {t('openedTokens', {
                count: tokens,
                at: when(opened.data?.embedTokensUntil ?? '', i18n.language),
              })}
            </p>
          )}
          {(links.length > 0 || tokens > 0) && (
            <label className="flex min-h-11 cursor-pointer items-start gap-3 rounded-md border p-3">
              <input
                type="checkbox"
                className="mt-1 accent-primary"
                checked={withdraw}
                aria-describedby="withdraw-hint"
                onChange={(event) => setWithdraw(event.target.checked)}
              />
              <span>
                <span className="block font-medium">{t('withdraw')}</span>
                <span id="withdraw-hint" className="block text-xs text-muted-foreground">
                  {t('withdrawHint')}
                </span>
              </span>
            </label>
          )}
        </div>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={revoke.isPending}>{t('common:cancel')}</AlertDialogCancel>
          {/* Also when the list could not be read: a key in the wrong hands cannot wait. */}
          <Button
            variant="destructive"
            disabled={opened.isPending || revoke.isPending}
            onClick={() =>
              revoke.mutate(
                { id: apiKey.id, withdraw },
                {
                  onSuccess: () => {
                    toast.success(t('revoked'));
                    onClose();
                  },
                  onError: (error) => toast.error(authProblem(error, t)),
                },
              )
            }
          >
            {t('revoke')}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
