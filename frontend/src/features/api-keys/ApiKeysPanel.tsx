import { KeyRound } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { when } from '@/features/account/when';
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
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useApiKeys, useRevokeApiKey, type ApiKey } from './api';
import { CreateKeyDialog } from './CreateKeyDialog';

/** Settings › Integrations, for administrators: the keys of the servers of the customer. */
export function ApiKeysPanel() {
  const { t, i18n } = useTranslation('apiKeys');
  const keys = useApiKeys();
  const revoke = useRevokeApiKey();
  const [creating, setCreating] = useState(false);
  const [revoking, setRevoking] = useState<ApiKey | null>(null);
  const [opened] = useState(() => Date.now());

  return (
    <section
      id="api-keys"
      aria-labelledby="api-keys-title"
      className="flex scroll-mt-6 flex-col gap-4"
    >
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-64">
          <h3 id="api-keys-title" className="text-base font-semibold">
            {t('title')}
          </h3>
          <p className="max-w-3xl text-sm text-muted-foreground">{t('hint')}</p>
        </div>
        <Button onClick={() => setCreating(true)}>{t('create')}</Button>
      </header>

      {keys.isPending && <Skeleton className="h-16 w-full" />}
      {keys.isError && (
        <div
          role="alert"
          className="flex flex-wrap items-center gap-3 rounded-lg border p-4 text-sm"
        >
          {t('failed')}
          <Button size="sm" variant="outline" onClick={() => void keys.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {keys.data?.length === 0 && (
        <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
          {t('empty')}
        </p>
      )}
      {keys.data !== undefined && keys.data.length > 0 && (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
          {keys.data.map((key) => {
            const expired = key.expiresAt !== null && Date.parse(key.expiresAt) <= opened;
            return (
              <li key={key.id} className="flex flex-wrap items-center gap-3 px-4 py-3">
                <KeyRound className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                <div className="min-w-0 flex-1 basis-48">
                  <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
                    <span className="min-w-0 truncate">{key.name}</span>
                    <Badge variant="secondary">{t(`roles.${key.role}`)}</Badge>
                    {expired && <Badge variant="destructive">{t('expired')}</Badge>}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    <span className="font-mono">{key.prefix}…</span>
                    {[
                      key.lastUsedAt === null
                        ? t('unused')
                        : t('used', { at: when(key.lastUsedAt, i18n.language) }),
                      key.expiresAt !== null &&
                        !expired &&
                        t('expires', { at: when(key.expiresAt, i18n.language) }),
                      key.createdBy !== null && t('by', { name: key.createdBy }),
                    ]
                      .filter(Boolean)
                      .map((part) => ` · ${part}`)
                      .join('')}
                  </p>
                </div>
                <Button
                  size="sm"
                  variant="outline"
                  aria-label={t('revokeNamed', { name: key.name })}
                  onClick={() => setRevoking(key)}
                >
                  {t('revoke')}
                </Button>
              </li>
            );
          })}
        </ul>
      )}

      {creating && <CreateKeyDialog onClose={() => setCreating(false)} />}
      <AlertDialog open={revoking !== null} onOpenChange={(open) => !open && setRevoking(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('revokeNamed', { name: revoking?.name ?? '' })}</AlertDialogTitle>
            <AlertDialogDescription>{t('revokeHint')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() =>
                revoking &&
                revoke.mutate(revoking.id, {
                  onSuccess: () => toast.success(t('revoked')),
                  onError: (error) => toast.error(authProblem(error, t)),
                })
              }
            >
              {t('revoke')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}
