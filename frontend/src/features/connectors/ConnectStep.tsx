import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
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
import { goTo } from './login';
import { Steps } from './Steps';

/** Connects to a service: by its own page, or with a key that is typed here. */
export function ConnectStep({
  service,
  back,
  onConnected,
}: {
  service: Service;
  /** Where the page of the service brings the person back to, when it is not the list of accounts. */
  back?: string;
  onConnected: (connection: Connection) => void;
}) {
  const { t } = useTranslation('connectors');
  const { isAdmin } = useCurrentRole();
  const connect = useConnect();
  const login = useStartLogin();
  const [values, setValues] = useState(() => startingValues(service.fields));
  const [setting, setSetting] = useState(false);
  const [understood, setUnderstood] = useState(false);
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
          login.mutate(body, { onSuccess: ({ url }) => goTo(url, back) });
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
          <Steps
            of={t(`how.${service.name}`, { returnObjects: true, defaultValue: [] })}
            docs={service.docs}
          />
          <Fields
            fields={service.fields}
            values={values}
            wrong={wrongFields(failure)}
            onChange={setValues}
          />
          {byPage && (
            <p className="text-sm text-muted-foreground">
              {t(
                service.takes
                  ? 'loginHintTakes'
                  : service.writesToo
                    ? 'loginHintWrites'
                    : 'loginHint',
                { service: service.title },
              )}
            </p>
          )}
          {service.writesToo && (
            <div className="flex flex-col gap-3 rounded-lg border p-4 text-sm">
              <p>{t(`writesToo.${service.category === 'ads' ? 'ads' : 'other'}`)}</p>
              <label className="flex items-center gap-2 font-medium">
                <Checkbox
                  checked={understood}
                  onCheckedChange={(checked) => setUnderstood(checked === true)}
                />
                {t('writesToo.understood')}
              </label>
            </div>
          )}
          {failure !== null && (
            <p role="alert" className="text-sm font-medium text-destructive">
              {problem(failure, t)}
            </p>
          )}
          <div>
            <Button type="submit" disabled={busy || (service.writesToo && !understood)}>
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
