import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { Button } from '@/shared/ui/button';
import { useConnect, useStartLogin, type Connection, type Service } from './api';
import { AppDialog } from './AppDialog';
import { ConnectForm } from './ConnectForm';
import { goTo } from './login';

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
  const [setting, setSetting] = useState(false);

  if (service.app === null || service.ready) {
    return (
      <ConnectForm
        service={service}
        failure={connect.error ?? login.error}
        busy={connect.isPending || login.isPending || login.isSuccess}
        onSubmit={(fields) => {
          const body = { connector: service.name, fields };
          if (service.app !== null) {
            login.mutate(body, { onSuccess: ({ url }) => goTo(url, { back }) });
          } else connect.mutate(body, { onSuccess: onConnected });
        }}
      />
    );
  }
  return (
    <div className="flex max-w-xl flex-col items-start gap-3 rounded-lg border p-4 text-sm">
      <p>{t(isAdmin ? 'app.needed' : 'app.neededAsk', { service: service.title })}</p>
      {isAdmin && (
        <Button type="button" onClick={() => setSetting(true)}>
          {t('app.set')}
        </Button>
      )}
      {setting && <AppDialog app={service.app} onClose={() => setSetting(false)} />}
    </div>
  );
}
