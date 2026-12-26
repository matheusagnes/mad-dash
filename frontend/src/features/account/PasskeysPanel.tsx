import { Fingerprint } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { passkeysWork } from '@/features/auth/passkey';
import { authProblem } from '@/features/auth/password';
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
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import {
  useAccount,
  useAddPasskey,
  usePasskeys,
  useRemovePasskey,
  useSessions,
  type Passkeys,
} from './api';
import { LoadFailed } from './LoadFailed';
import { when } from './when';

/** Settings › My account: signing in with what unlocks the phone or the computer. */
export function PasskeysPanel() {
  const { t, i18n } = useTranslation('account');
  const mine = usePasskeys();
  const remove = useRemovePasskey();
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<Passkeys['passkeys'][number] | null>(null);
  const works = passkeysWork();

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h3 className="text-base font-semibold">{t('passkeys.title')}</h3>
        <p className="max-w-prose text-sm text-muted-foreground">{t('passkeys.hint')}</p>
      </header>
      {mine.isPending && <Skeleton className="h-16 w-full max-w-sm" />}
      {mine.isError && <LoadFailed retry={() => void mine.refetch()} />}
      {mine.data !== undefined && mine.data.passkeys.length > 0 && (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
          {mine.data.passkeys.map((one) => (
            <li key={one.id} className="flex flex-wrap items-center gap-3 px-4 py-3">
              <Fingerprint className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
              <div className="min-w-0 flex-1 basis-48">
                <p className="break-words text-sm font-medium">{one.name}</p>
                <p className="text-xs text-muted-foreground">
                  {[
                    t('passkeys.added', { at: when(one.createdAt, i18n.language) }),
                    one.lastUsedAt === null
                      ? t('passkeys.unused')
                      : t('passkeys.used', { at: when(one.lastUsedAt, i18n.language) }),
                  ].join(' · ')}
                </p>
              </div>
              <Button
                size="sm"
                variant="outline"
                aria-label={t('passkeys.removeOne', { name: one.name })}
                onClick={() => setRemoving(one)}
              >
                {t('passkeys.remove')}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {mine.data?.mine === false && (
        <p className="max-w-prose text-sm text-muted-foreground">{t('passkeys.provider')}</p>
      )}
      {mine.data?.mine && !works && (
        <p className="max-w-prose text-sm text-muted-foreground">{t('passkeys.unsupported')}</p>
      )}
      {mine.data?.mine && works && !adding && (
        <Button className="self-start" variant="outline" onClick={() => setAdding(true)}>
          {t('passkeys.add')}
        </Button>
      )}
      {mine.data?.mine && adding && <NewPasskey onEnd={() => setAdding(false)} />}

      <AlertDialog open={removing !== null} onOpenChange={(open) => !open && setRemoving(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('passkeys.removeTitle', { name: removing?.name })}
            </AlertDialogTitle>
            <AlertDialogDescription>{t('passkeys.removeHint')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (removing === null) return;
                remove.mutate(removing.id, {
                  onSuccess: () => toast.success(t('passkeys.removed')),
                  onError: (error) => toast.error(authProblem(error, t)),
                });
              }}
            >
              {t('passkeys.remove')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}

function NewPasskey({ onEnd }: { onEnd: () => void }) {
  const { t } = useTranslation('account');
  const id = useId();
  const account = useAccount();
  const here = useSessions(null).data?.find((session) => session.current)?.device ?? '';
  const add = useAddPasskey();
  const [name, setName] = useState<string | null>(null);

  if (!account.data) return <Skeleton className="h-24 w-full max-w-sm" />;
  return (
    <ProofForm
      hasPassword={account.data.hasPassword}
      hasFactor={account.data.secondFactor.on}
      hint={t('passkeys.addHint')}
      action={t(add.isPending ? 'passkeys.waiting' : 'passkeys.add')}
      pending={add.isPending}
      error={add.error}
      onSubmit={(proof) =>
        add.mutate(
          { name: (name ?? here).trim() || t('passkeys.unnamed'), ...proof },
          {
            onSuccess: () => {
              toast.success(t('passkeys.done'));
              onEnd();
            },
          },
        )
      }
      onCancel={onEnd}
    >
      <div className="flex flex-col gap-2">
        <Label htmlFor={id}>{t('passkeys.name')}</Label>
        <Input
          id={id}
          autoFocus
          maxLength={80}
          placeholder={t('passkeys.unnamed')}
          value={name ?? here}
          onChange={(event) => setName(event.target.value)}
        />
      </div>
    </ProofForm>
  );
}
