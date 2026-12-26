import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { when } from '@/features/account/when';
import { authProblem } from '@/features/auth/password';
import { useCopy } from '@/lib/clipboard';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { useRenewSecret, useSaveWebhook, type Webhook } from './api';

/** Mounted while it is open, so the secret goes away with it. */
export function WebhookDialog({
  webhook,
  events,
  onClose,
}: {
  webhook: Webhook | null;
  events: string[];
  onClose: () => void;
}) {
  const { t, i18n } = useTranslation('webhooks');
  const save = useSaveWebhook(webhook?.ulid ?? null);
  const renew = useRenewSecret();
  const { copied, copy } = useCopy();
  const id = useId();
  const [name, setName] = useState(webhook?.name ?? '');
  const [url, setURL] = useState('');
  const [chosen, setChosen] = useState<string[]>(webhook?.events ?? []);
  const secret = save.data?.secret ?? renew.data?.secret;
  const busy = save.isPending || renew.isPending;
  const incomplete =
    name.trim() === '' || chosen.length === 0 || (webhook === null && url.trim() === '');

  return (
    <Dialog open onOpenChange={(open) => !open && !busy && onClose()}>
      <DialogContent
        className="max-h-[90dvh] overflow-y-auto sm:max-w-lg"
        // A click outside must not lose what is only shown once.
        onInteractOutside={(event) => secret !== undefined && event.preventDefault()}
      >
        <DialogHeader>
          <DialogTitle>
            {t(
              secret !== undefined ? 'secretTitle' : webhook === null ? 'createTitle' : 'editTitle',
            )}
          </DialogTitle>
          <DialogDescription className="pr-8">
            {t(secret !== undefined ? 'secretHint' : 'dialogHint')}
          </DialogDescription>
        </DialogHeader>
        {secret !== undefined ? (
          <div className="flex flex-col gap-4">
            <div className="flex items-center gap-2">
              <Input
                readOnly
                autoFocus
                aria-label={t('secret')}
                className="font-mono text-xs"
                value={secret}
                onFocus={(event) => event.currentTarget.select()}
              />
              <Button variant="outline" onClick={() => void copy(secret)}>
                {t(copied ? 'copied' : 'copy')}
              </Button>
            </div>
            {renew.data?.oldSecretUntil && (
              <p className="text-sm text-muted-foreground">
                {t('secretBoth', { at: when(renew.data.oldSecretUntil, i18n.language) })}
              </p>
            )}
            <Button onClick={onClose}>{t('done')}</Button>
          </div>
        ) : (
          <form
            className="flex flex-col gap-4"
            onSubmit={(event) => {
              event.preventDefault();
              if (incomplete || busy) return;
              save.mutate(
                {
                  name: name.trim(),
                  events: chosen,
                  ...(url.trim() === '' ? {} : { url: url.trim() }),
                },
                { onSuccess: (saved) => saved.secret === undefined && onClose() },
              );
            }}
          >
            <div className="flex flex-col gap-2">
              <Label htmlFor={`${id}-name`}>{t('name')}</Label>
              <Input
                id={`${id}-name`}
                required
                autoFocus
                maxLength={120}
                value={name}
                onChange={(event) => setName(event.target.value)}
              />
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor={`${id}-url`}>{t('url')}</Label>
              <Input
                id={`${id}-url`}
                type="url"
                inputMode="url"
                autoComplete="off"
                required={webhook === null}
                maxLength={2048}
                placeholder="https://example.com/mad-dash"
                aria-describedby={webhook === null ? undefined : `${id}-url-hint`}
                value={url}
                onChange={(event) => setURL(event.target.value)}
              />
              {webhook !== null && (
                <p id={`${id}-url-hint`} className="text-xs text-muted-foreground">
                  {t('urlKept', { host: webhook.host })}
                </p>
              )}
            </div>
            <fieldset className="flex flex-col gap-2">
              <legend className="mb-2 text-sm font-medium">{t('events')}</legend>
              <div className="grid gap-2 sm:grid-cols-2">
                {events.map((event) => (
                  <label key={event} className="flex cursor-pointer items-start gap-2 text-sm">
                    <input
                      type="checkbox"
                      className="mt-1 accent-primary"
                      checked={chosen.includes(event)}
                      onChange={(change) =>
                        setChosen((now) =>
                          change.target.checked
                            ? events.filter((one) => one === event || now.includes(one))
                            : now.filter((one) => one !== event),
                        )
                      }
                    />
                    <span>
                      {t(`event.${event.replace('.', '_')}`)}
                      <span className="block font-mono text-[11px] text-muted-foreground">
                        {event}
                      </span>
                    </span>
                  </label>
                ))}
              </div>
            </fieldset>
            {webhook !== null && (
              <Button
                type="button"
                variant="outline"
                className="self-start"
                disabled={busy}
                onClick={() => renew.mutate(webhook.ulid)}
              >
                {t('renew')}
              </Button>
            )}
            {(save.isError || renew.isError) && (
              <p role="alert" className="text-sm font-medium text-destructive">
                {authProblem(save.error ?? renew.error, t)}
              </p>
            )}
            <div className="flex justify-end gap-2">
              <Button type="button" variant="outline" disabled={busy} onClick={onClose}>
                {t('common:cancel')}
              </Button>
              <Button type="submit" disabled={incomplete || busy}>
                {t('save')}
              </Button>
            </div>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
