import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { when } from '@/features/account/when';
import { authProblem } from '@/features/auth/password';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Label } from '@/shared/ui/label';
import { useRenewApiKey, type ApiKey } from './api';
import { SecretOnce } from './SecretOnce';

const KEEPS = [24, 1, 0] as const;
const LASTS = ['same', '90', '365', 'never'] as const;
type Lasts = (typeof LASTS)[number];

/** Another secret for the same key: what uses it changes over without stopping. */
export function RenewKeyDialog({
  apiKey,
  expired,
  onClose,
}: {
  apiKey: ApiKey;
  expired: boolean;
  onClose: () => void;
}) {
  const { t, i18n } = useTranslation('apiKeys');
  const renew = useRenewApiKey();
  const id = useId();
  const [keep, setKeep] = useState<(typeof KEEPS)[number]>(24);
  // One that ended cannot keep its end.
  const choices = LASTS.filter((one) => one !== 'same' || (!expired && apiKey.expiresAt !== null));
  const [lasts, setLasts] = useState<Lasts>(
    expired ? '365' : apiKey.expiresAt === null ? 'never' : 'same',
  );
  const secret = renew.data?.key;

  return (
    <Dialog open onOpenChange={(open) => !open && !renew.isPending && onClose()}>
      <DialogContent
        className="max-h-[90dvh] overflow-y-auto sm:max-w-lg"
        // A click outside must not lose what is only shown once.
        onInteractOutside={(event) => secret !== undefined && event.preventDefault()}
      >
        <DialogHeader>
          <DialogTitle>
            {secret === undefined ? t('renewNamed', { name: apiKey.name }) : t('secretTitle')}
          </DialogTitle>
          <DialogDescription className="pr-8">
            {t(secret === undefined ? 'renewHint' : 'secretHint')}
          </DialogDescription>
        </DialogHeader>
        {secret !== undefined ? (
          <>
            <p className="text-sm">
              {renew.data?.previousUntil
                ? t('previousWorks', { at: when(renew.data.previousUntil, i18n.language) })
                : t('previousEnded')}
            </p>
            <SecretOnce secret={secret} onClose={onClose} />
          </>
        ) : (
          <form
            className="flex flex-col gap-4"
            onSubmit={(event) => {
              event.preventDefault();
              if (renew.isPending) return;
              renew.mutate({
                id: apiKey.id,
                keepHours: expired ? 0 : keep,
                ...(lasts === 'same' ? {} : { ttlDays: lasts === 'never' ? null : Number(lasts) }),
              });
            }}
          >
            {!expired && (
              <fieldset className="flex flex-col gap-2">
                <legend className="mb-2 text-sm font-medium">{t('keep')}</legend>
                {KEEPS.map((hours) => (
                  <label
                    key={hours}
                    className="flex min-h-11 cursor-pointer items-start gap-3 rounded-md border p-3 has-[:checked]:border-primary"
                  >
                    <input
                      type="radio"
                      name={`${id}-keep`}
                      className="mt-1 accent-primary"
                      checked={keep === hours}
                      aria-describedby={`${id}-${hours}`}
                      aria-label={t(`keeps.${hours}`)}
                      onChange={() => setKeep(hours)}
                    />
                    <span>
                      <span className="block text-sm font-medium">{t(`keeps.${hours}`)}</span>
                      <span id={`${id}-${hours}`} className="block text-xs text-muted-foreground">
                        {t(hours === 0 ? 'keepNoneHint' : 'keepHint')}
                      </span>
                    </span>
                  </label>
                ))}
              </fieldset>
            )}
            <div className="flex flex-col gap-2">
              <Label htmlFor={`${id}-lasts`}>{t('lasts')}</Label>
              <select
                id={`${id}-lasts`}
                className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm"
                value={lasts}
                onChange={(event) => setLasts(event.target.value as Lasts)}
              >
                {choices.map((one) => (
                  <option key={one} value={one}>
                    {one === 'same'
                      ? t('sameEnd', { at: when(apiKey.expiresAt ?? '', i18n.language) })
                      : t(`days.${one}`)}
                  </option>
                ))}
              </select>
            </div>
            {renew.isError && (
              <p role="alert" className="text-sm font-medium text-destructive">
                {authProblem(renew.error, t)}
              </p>
            )}
            <div className="flex justify-end gap-2">
              <Button type="button" variant="outline" disabled={renew.isPending} onClick={onClose}>
                {t('common:cancel')}
              </Button>
              <Button type="submit" disabled={renew.isPending}>
                {t('renew')}
              </Button>
            </div>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
