import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { when } from '@/features/account/when';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { toast } from '@/shared/ui/sonner';
import {
  explain,
  problem,
  useCheckConnection,
  useDisconnect,
  useEditConnection,
  useStartLogin,
  wrongFields,
  type Connection,
  type Service,
} from './api';
import { goTo } from './login';
import { ConfirmDialog } from './ConfirmDialog';
import { Fields, startingValues } from './Fields';

/** Changes a key or its address. The server asks for the key again when the address changes. */
function KeyDialog({
  connection,
  service,
  onClose,
}: {
  connection: Connection;
  service: Service;
  onClose: () => void;
}) {
  const { t } = useTranslation('connectors');
  const edit = useEditConnection();
  const [values, setValues] = useState(() => ({
    ...startingValues(service.fields),
    ...connection.fields,
  }));
  return (
    <Dialog open onOpenChange={(open) => !open && !edit.isPending && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t('changeNamed', { name: connection.name })}</DialogTitle>
          <DialogDescription className="pr-8">{t('changeKeyHint')}</DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            // A secret that nobody typed stays as it is.
            const fields = Object.fromEntries(
              service.fields
                .filter((field) => !field.secret || values[field.name])
                .map((field) => [field.name, values[field.name] ?? '']),
            );
            edit.mutate({ ulid: connection.ulid, fields }, { onSuccess: onClose });
          }}
        >
          <Fields
            kept
            fields={service.fields.map((field) =>
              field.secret ? { ...field, required: false } : field,
            )}
            values={values}
            wrong={wrongFields(edit.error)}
            onChange={setValues}
          />
          {edit.isError && (
            <p role="alert" className="text-sm font-medium text-destructive">
              {problem(edit.error, t)}
            </p>
          )}
          <div className="flex justify-end gap-2">
            <Button type="button" variant="outline" disabled={edit.isPending} onClick={onClose}>
              {t('common:cancel')}
            </Button>
            <Button type="submit" disabled={edit.isPending}>
              {t('common:save')}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export function ConnectionRow({
  connection,
  service,
}: {
  connection: Connection;
  service: Service | undefined;
}) {
  const { t, i18n } = useTranslation('connectors');
  const check = useCheckConnection();
  const login = useStartLogin();
  const disconnect = useDisconnect();
  const [open, setOpen] = useState<'key' | 'login' | 'remove' | null>(null);
  const byPage = service?.app != null;
  const failed = { onError: (error: Error) => void toast.error(problem(error, t)) };

  const signIn = () =>
    login.mutate(
      { connector: connection.connector, connection: connection.ulid, fields: {} },
      { ...failed, onSuccess: ({ url }) => goTo(url) },
    );
  const change = () => {
    if (!byPage) setOpen('key');
    else if (service.writesToo) setOpen('login');
    else signIn();
  };

  return (
    <li className="flex flex-wrap items-center gap-3 px-4 py-3">
      <div className="min-w-0 flex-1 basis-56">
        <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
          <span className="min-w-0 truncate">{connection.name}</span>
          {connection.status !== 'active' && (
            <Badge variant={connection.status === 'reconnect' ? 'destructive' : 'outline'}>
              {t(`connectionStates.${connection.status}`)}
            </Badge>
          )}
        </p>
        <p className="truncate text-xs text-muted-foreground">
          {[
            service?.title ?? connection.connector,
            connection.identity,
            t('accountCount', { count: connection.accounts }),
            connection.status === 'expiring' &&
              connection.endsAt !== null &&
              t('ends', { at: when(connection.endsAt, i18n.language) }),
          ]
            .filter(Boolean)
            .join(' · ')}
        </p>
        {connection.error !== null && (
          <p className="text-xs text-destructive">
            {explain(connection.error, connection.errorReason, t)}
          </p>
        )}
      </div>
      <div className="flex flex-wrap gap-2">
        {service !== undefined && (
          <Button
            size="sm"
            variant={connection.status === 'active' ? 'outline' : 'default'}
            disabled={login.isPending || login.isSuccess}
            aria-label={t(byPage ? 'reconnectNamed' : 'changeNamed', { name: connection.name })}
            onClick={change}
          >
            {t(byPage ? 'reconnect' : 'changeKey')}
          </Button>
        )}
        <Button
          size="sm"
          variant="outline"
          disabled={check.isPending}
          aria-label={t('checkNamed', { name: connection.name })}
          onClick={() =>
            check.mutate(connection.ulid, {
              ...failed,
              onSuccess: () => void toast.success(t('works')),
            })
          }
        >
          {t('check')}
        </Button>
        <Button
          size="sm"
          variant="ghost"
          aria-label={t('disconnectNamed', { name: connection.name })}
          onClick={() => setOpen('remove')}
        >
          {t('disconnect')}
        </Button>
      </div>
      {open === 'key' && service !== undefined && (
        <KeyDialog connection={connection} service={service} onClose={() => setOpen(null)} />
      )}
      {open === 'login' && service !== undefined && (
        <ConfirmDialog
          title={t('reconnectNamed', { name: connection.name })}
          hint={t(`writesToo.${service.category === 'ads' ? 'ads' : 'other'}`)}
          action={t('login', { service: service.title })}
          destructive={false}
          busy={login.isPending || login.isSuccess}
          error={login.error}
          onClose={() => setOpen(null)}
          onConfirm={signIn}
        />
      )}
      {open === 'remove' && (
        <ConfirmDialog
          title={t('disconnectNamed', { name: connection.name })}
          hint={t('disconnectHint')}
          action={t('disconnect')}
          busy={disconnect.isPending}
          error={disconnect.error}
          onClose={() => setOpen(null)}
          onConfirm={() => disconnect.mutate(connection.ulid, { onSuccess: () => setOpen(null) })}
        />
      )}
    </li>
  );
}
