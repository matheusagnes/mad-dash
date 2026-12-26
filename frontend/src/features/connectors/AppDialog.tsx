import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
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
import { Skeleton } from '@/shared/ui/skeleton';
import { problem, useApps, useForgetApp, useSaveApp } from './api';

/** Where an administrator registers this installation at a service, step by step. */
export function AppDialog({ app, onClose }: { app: string; onClose: () => void }) {
  const { t } = useTranslation('connectors');
  const apps = useApps(true);
  const save = useSaveApp();
  const forget = useForgetApp();
  const { copied, copy } = useCopy();
  const id = useId();
  const state = apps.data?.find((one) => one.app === app);
  const [typedId, setClientId] = useState<string | null>(null);
  const [clientSecret, setSecret] = useState('');
  const [fields, setFields] = useState<Record<string, string>>({});
  const clientId = typedId ?? (state?.from === 'organization' ? state.clientId : '');
  const steps = t(`apps.${app}.steps`, { returnObjects: true, defaultValue: [] }) as unknown;
  const busy = save.isPending || forget.isPending;

  return (
    <Dialog open onOpenChange={(open) => !open && !busy && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t('app.title', { app: t(`apps.${app}.name`) })}</DialogTitle>
          <DialogDescription className="pr-8">{t('app.hint')}</DialogDescription>
        </DialogHeader>
        {apps.isPending && <Skeleton className="h-40 w-full" />}
        {apps.isError && (
          <p role="alert" className="text-sm font-medium text-destructive">
            {problem(apps.error, t)}
          </p>
        )}
        {state && (
          <form
            className="flex flex-col gap-4"
            onSubmit={(event) => {
              event.preventDefault();
              save.mutate(
                { app, clientId: clientId.trim(), clientSecret: clientSecret.trim(), fields },
                { onSuccess: onClose },
              );
            }}
          >
            {Array.isArray(steps) && steps.length > 0 && (
              <ol className="flex list-decimal flex-col gap-2 pl-5 text-sm">
                {(steps as string[]).map((step) => (
                  <li key={step}>{step}</li>
                ))}
              </ol>
            )}
            <div className="flex flex-col gap-2">
              <Label htmlFor={`${id}-callback`}>{t('app.callback')}</Label>
              <div className="flex gap-2">
                <Input
                  id={`${id}-callback`}
                  readOnly
                  className="font-mono text-xs"
                  value={state.callback}
                  onFocus={(event) => event.currentTarget.select()}
                />
                <Button type="button" variant="outline" onClick={() => void copy(state.callback)}>
                  {t(copied ? 'app.copied' : 'app.copy')}
                </Button>
              </div>
            </div>
            {state.from === 'installation' && (
              <p className="rounded-md border p-3 text-sm text-muted-foreground">
                {t('app.fromInstallation')}
              </p>
            )}
            <div className="flex flex-col gap-2">
              <Label htmlFor={`${id}-client`}>{t('app.clientId')}</Label>
              <Input
                id={`${id}-client`}
                required
                autoComplete="off"
                value={clientId}
                onChange={(event) => setClientId(event.target.value)}
              />
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor={`${id}-secret`}>{t('app.clientSecret')}</Label>
              <Input
                id={`${id}-secret`}
                type="password"
                autoComplete="new-password"
                required={state.from !== 'organization'}
                placeholder={state.from === 'organization' ? t('keptSecret') : undefined}
                value={clientSecret}
                onChange={(event) => setSecret(event.target.value)}
              />
            </div>
            {state.fields.map((field) => (
              <div key={field} className="flex flex-col gap-2">
                <Label htmlFor={`${id}-${field}`}>{t(`fields.${field}`)}</Label>
                <Input
                  id={`${id}-${field}`}
                  type="password"
                  autoComplete="new-password"
                  placeholder={state.from === 'organization' ? t('keptSecret') : undefined}
                  value={fields[field] ?? ''}
                  onChange={(event) => setFields({ ...fields, [field]: event.target.value })}
                />
              </div>
            ))}
            {(save.isError || forget.isError) && (
              <p role="alert" className="text-sm font-medium text-destructive">
                {problem(save.error ?? forget.error, t)}
              </p>
            )}
            <div className="flex flex-wrap justify-end gap-2">
              {state.from === 'organization' && (
                <Button
                  type="button"
                  variant="ghost"
                  className="mr-auto text-destructive"
                  disabled={busy || state.connections > 0}
                  title={state.connections > 0 ? t('app.inUse') : undefined}
                  onClick={() => forget.mutate(app, { onSuccess: onClose })}
                >
                  {t('app.forget')}
                </Button>
              )}
              <Button type="button" variant="outline" disabled={busy} onClick={onClose}>
                {t('common:cancel')}
              </Button>
              <Button type="submit" disabled={busy}>
                {t('common:save')}
              </Button>
            </div>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
