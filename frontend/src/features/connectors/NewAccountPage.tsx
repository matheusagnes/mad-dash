import { ArrowLeft } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { LoadFailed } from '@/features/account/LoadFailed';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import {
  problem,
  useAddAccounts,
  useAvailable,
  useConnections,
  useServices,
  type Adding,
  type Connection,
  type Service,
} from './api';
import { ConnectStep } from './ConnectStep';
import { DestinationForm } from './DestinationForm';
import { Fields, startingValues } from './Fields';
import { ServicePicker } from './ServicePicker';
import { TableChooser } from './TableChooser';

function Step({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-4 rounded-lg border bg-card p-4 sm:p-6">
      <h2 className="text-base font-semibold">{title}</h2>
      {children}
    </section>
  );
}

/** The accounts that a connection opens, for somebody to choose which are read. */
function AvailableAccounts({
  service,
  connection,
  onChosen,
}: {
  service: Service;
  connection: Connection;
  onChosen: (accounts: Adding['accounts'], name: string) => void;
}) {
  const { t } = useTranslation('connectors');
  const available = useAvailable(connection.ulid, true);
  const [chosen, setChosen] = useState<string[]>([]);
  const [search, setSearch] = useState('');
  const [options, setOptions] = useState(() => startingValues(service.options));
  const list = available.data ?? [];
  const wanted = search.trim().toLowerCase();

  if (available.isPending) return <Skeleton className="h-32 w-full" />;
  if (available.isError) {
    return (
      <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
        {problem(available.error, t)}
        <Button size="sm" variant="outline" onClick={() => void available.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }
  if (list.length === 0) return <p className="text-sm">{t('noAvailable')}</p>;

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        onChosen(
          chosen.map((reference) => ({ reference, options })),
          (chosen.length === 1 && list.find((one) => one.id === chosen[0])?.name) || service.title,
        );
      }}
    >
      {list.length > 10 && (
        <Input
          type="search"
          className="max-w-sm"
          aria-label={t('searchAccount')}
          placeholder={t('searchAccount')}
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
      )}
      <ul className="max-h-80 divide-y divide-border overflow-y-auto rounded-md border">
        {list
          .filter((one) => `${one.name} ${one.id}`.toLowerCase().includes(wanted))
          .map((one) => (
            <li key={one.id}>
              <label className="flex min-h-11 cursor-pointer items-center gap-3 px-3 py-2 text-sm">
                <input
                  type="checkbox"
                  className="h-4 w-4 shrink-0 accent-primary"
                  checked={chosen.includes(one.id)}
                  onChange={(event) =>
                    setChosen(
                      event.target.checked
                        ? [...chosen, one.id]
                        : chosen.filter((id) => id !== one.id),
                    )
                  }
                />
                <span className="min-w-0">
                  <span className="block truncate font-medium">{one.name || one.id}</span>
                  <span className="block truncate text-xs text-muted-foreground">
                    {[one.id, one.currency, one.timezone].filter(Boolean).join(' · ')}
                  </span>
                </span>
              </label>
            </li>
          ))}
      </ul>
      <Fields fields={service.options} values={options} wrong={[]} onChange={setOptions} />
      <div>
        <Button type="submit" disabled={chosen.length === 0}>
          {t('next')}
        </Button>
      </div>
    </form>
  );
}

export function NewAccountPage() {
  const { t } = useTranslation('connectors');
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const services = useServices();
  const connections = useConnections(true);
  const add = useAddAccounts();
  const [another, setAnother] = useState(false);
  const [chosen, setChosen] = useState<{ accounts: Adding['accounts']; name: string } | null>(null);

  const connection = connections.data?.find((one) => one.ulid === params.get('connection'));
  const service = services.data?.find(
    (one) => one.name === (connection?.connector ?? params.get('service')),
  );
  const ready = (connections.data ?? []).filter(
    (one) => one.connector === service?.name && one.status !== 'reconnect',
  );
  const go = (to: Record<string, string>) => {
    setChosen(null);
    setAnother(false);
    add.reset();
    setParams(to);
  };

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6">
      <header className="flex flex-col gap-2">
        <Link
          to="/connectors"
          className="inline-flex w-fit items-center gap-1 text-sm text-muted-foreground hover:text-foreground"
        >
          <ArrowLeft aria-hidden className="h-4 w-4" />
          {t('title')}
        </Link>
        <h1 className="text-xl font-semibold">
          {service ? t('newOf', { service: service.title }) : t('new')}
        </h1>
        {service && (
          <p className="text-sm text-muted-foreground">
            {t(`services.${service.name}`, { defaultValue: '' })}{' '}
            <button type="button" className="underline" onClick={() => go({})}>
              {t('changeService')}
            </button>
          </p>
        )}
      </header>

      {(services.isPending || connections.isPending) && <Skeleton className="h-40 w-full" />}
      {(services.isError || connections.isError) && (
        <LoadFailed
          retry={() => {
            void services.refetch();
            void connections.refetch();
          }}
        />
      )}

      {services.data && connections.data && !service && (
        <ServicePicker
          services={services.data.filter((one) => !one.takes)}
          onPick={(one) => go({ service: one.name })}
        />
      )}

      {service && connections.data && !connection && (
        <Step title={t('steps.connect')}>
          {ready.length > 0 && !another ? (
            <>
              <ul className="flex flex-col divide-y divide-border rounded-md border">
                {ready.map((one) => (
                  <li key={one.ulid} className="flex flex-wrap items-center gap-3 px-3 py-2">
                    <span className="min-w-0 flex-1 text-sm">
                      <span className="block truncate font-medium">{one.name}</span>
                      <span className="block truncate text-xs text-muted-foreground">
                        {one.identity}
                      </span>
                    </span>
                    <Button
                      size="sm"
                      aria-label={t('useNamed', { name: one.name })}
                      onClick={() => go({ connection: one.ulid })}
                    >
                      {t('use')}
                    </Button>
                  </li>
                ))}
              </ul>
              <div>
                <Button variant="outline" onClick={() => setAnother(true)}>
                  {t('connectAnother')}
                </Button>
              </div>
            </>
          ) : (
            <ConnectStep
              key={service.name}
              service={service}
              onConnected={(one) => go({ connection: one.ulid })}
            />
          )}
        </Step>
      )}

      {service && connection && (
        <Step title={t(service.explores ? 'steps.table' : 'steps.accounts')}>
          <p className="text-sm text-muted-foreground">{t('through', { name: connection.name })}</p>
          {/* It stays while the last step is open, so that nothing typed is lost by going back. */}
          <div className={chosen === null ? undefined : 'hidden'}>
            {service.explores ? (
              <TableChooser
                connector={service.name}
                connection={connection.ulid}
                options={null}
                samples={service.samples}
                saving={false}
                submit={t('next')}
                onSubmit={(options, name) => setChosen({ accounts: [{ name, options }], name })}
              />
            ) : (
              <AvailableAccounts
                service={service}
                connection={connection}
                onChosen={(accounts, name) => setChosen({ accounts, name })}
              />
            )}
          </div>
          {chosen !== null && (
            <div className="flex flex-wrap items-center justify-between gap-3 text-sm">
              <span className="font-medium">
                {service.explores
                  ? chosen.name
                  : t('chosenAccounts', { count: chosen.accounts.length })}
              </span>
              <Button size="sm" variant="outline" onClick={() => setChosen(null)}>
                {t('common:edit')}
              </Button>
            </div>
          )}
        </Step>
      )}

      {service && connection && chosen !== null && (
        <Step title={t('steps.keep')}>
          <DestinationForm
            key={chosen.name}
            rhythms={service.rhythms}
            suggestion={chosen.name}
            saving={add.isPending}
            onSubmit={(destination) =>
              add.mutate(
                { connection: connection.ulid, accounts: chosen.accounts, ...destination },
                {
                  onSuccess: () => {
                    toast.success(t('started'));
                    void navigate('/connectors');
                  },
                },
              )
            }
          />
          {add.isError && (
            <p role="alert" className="text-sm font-medium text-destructive">
              {problem(add.error, t)}
            </p>
          )}
        </Step>
      )}
    </div>
  );
}
