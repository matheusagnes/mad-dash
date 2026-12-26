import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { Button } from '@/shared/ui/button';
import {
  problem,
  useConnect,
  useStartLogin,
  wrongFields,
  type Connection,
  type Service,
} from './api';
import { AppDialog } from './AppDialog';
import { Fields, startingValues } from './Fields';
import { Steps } from './Steps';

/** Connects to a service: by its own page, or with a key that is typed here. */
export function ConnectStep({
  service,
  onConnected,
}: {
  service: Service;
  onConnected: (connection: Connection) => void;
}) {
  const { t } = useTranslation('connectors');
  const { isAdmin } = useCurrentRole();
  const connect = useConnect();
  const login = useStartLogin();
  const [values, setValues] = useState(() => startingValues(service.fields));
  const [setting, setSetting] = useState(false);
  const byPage = service.app !== null;
  const failure = connect.error ?? login.error;
  const busy = connect.isPending || login.isPending || login.isSuccess;

  return (
    <form
      className="flex max-w-xl flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        const body = { connector: service.name, fields: values };
        if (byPage) {
          login.mutate(body, { onSuccess: ({ url }) => window.location.assign(url) });
        } else connect.mutate(body, { onSuccess: onConnected });
      }}
    >
      {byPage && !service.ready ? (
        <div className="flex flex-col items-start gap-3 rounded-lg border p-4 text-sm">
          <p>{t(isAdmin ? 'app.needed' : 'app.neededAsk', { service: service.title })}</p>
          {isAdmin && (
            <Button type="button" onClick={() => setSetting(true)}>
              {t('app.set')}
            </Button>
          )}
        </div>
      ) : (
        <>
          <Steps of={t(`how.${service.name}`, { returnObjects: true, defaultValue: [] })} />
          {service.docs !== '' && !byPage && service.fields.length > 0 && !service.explores && (
            <a
              href={service.docs}
              target="_blank"
              rel="noopener noreferrer"
              className="text-sm underline"
            >
              {t('documentation')}
            </a>
          )}
          <Fields
            fields={service.fields}
            values={values}
            wrong={wrongFields(failure)}
            onChange={setValues}
          />
          {byPage && (
            <p className="text-sm text-muted-foreground">
              {t('loginHint', { service: service.title })}
            </p>
          )}
          {failure !== null && (
            <p role="alert" className="text-sm font-medium text-destructive">
              {problem(failure, t)}
            </p>
          )}
          <div>
            <Button type="submit" disabled={busy}>
              {byPage ? t('login', { service: service.title }) : t(busy ? 'connecting' : 'connect')}
            </Button>
          </div>
        </>
      )}
      {setting && service.app !== null && (
        <AppDialog app={service.app} onClose={() => setSetting(false)} />
      )}
    </form>
  );
}
