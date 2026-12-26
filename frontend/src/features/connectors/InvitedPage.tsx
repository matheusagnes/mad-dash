/**
 * Where somebody without an account here connects their own accounts of other services, with a link
 * that another system gave them. It says who will read what before anything else.
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Check } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useLocation, useNavigate, useParams } from 'react-router';
import { api, ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { problem, type Adding, type Available, type Service } from './api';
import { AvailableAccounts } from './AvailableAccounts';
import { ConnectForm } from './ConnectForm';
import { goTo } from './login';
import { ServicePicker } from './ServicePicker';

interface Invited {
  organization: string;
  name: string;
  services: Service[];
  connected: { connector: string; name: string }[];
  returnUrl: string | null;
}

interface Way {
  ulid: string;
  connector: string;
  identity: string | null;
}

export function InvitedPage() {
  const { t } = useTranslation('connectors');
  const { token = '' } = useParams();
  const base = `/api/public/v1/connect/${encodeURIComponent(token)}`;
  const location = useLocation();
  const navigate = useNavigate();
  const client = useQueryClient();
  const [sent] = useState(() => location.state as { state: string; code: string } | null);
  const [picked, setPicked] = useState<string>();
  const [way, setWay] = useState<Way>();
  const began = useRef(false);

  const invited = useQuery({
    queryKey: ['connect-account', token],
    queryFn: () => api.get<Invited>(base),
    retry: false,
  });
  const finish = useMutation({
    mutationFn: (body: { state: string; code: string }) =>
      api.post<Way>(`${base}/logins/finish`, body),
    onSuccess: setWay,
  });
  const connect = useMutation({
    mutationFn: (body: object) => api.post<Way>(`${base}/connections`, body),
    onSuccess: setWay,
  });
  const login = useMutation({
    mutationFn: (body: object) => api.post<{ url: string }>(`${base}/logins`, body),
    onSuccess: ({ url }) => goTo(url, { link: token }),
  });
  const available = useQuery({
    queryKey: ['connect-account', token, way?.ulid],
    queryFn: () => api.get<Available[]>(`${base}/connections/${way?.ulid}/accounts`),
    enabled: way !== undefined,
    retry: false,
    refetchOnWindowFocus: false,
  });
  const add = useMutation({
    mutationFn: (accounts: Adding['accounts']) =>
      api.post<Invited>(`${base}/accounts`, { connection: way?.ulid, accounts }),
    onSuccess: (now) => {
      client.setQueryData(['connect-account', token], now);
      setWay(undefined);
      setPicked(undefined);
    },
  });

  const { mutate } = finish;
  useEffect(() => {
    if (sent === null || began.current) return;
    began.current = true;
    // The code is good once, so it does not stay in the history.
    void navigate(location.pathname, { replace: true });
    mutate(sent);
  }, [location.pathname, mutate, navigate, sent]);

  if (invited.isPending || finish.isPending) {
    return (
      <div role="status" aria-label={t('common:loading')} className="w-full max-w-2xl">
        <Skeleton className="h-48 w-full" />
      </div>
    );
  }
  if (invited.isError) {
    const isOver = invited.error instanceof ApiError && invited.error.status === 404;
    return (
      <section className="flex max-w-md flex-col gap-2 text-center">
        <h1 className="text-lg font-semibold">{t(isOver ? 'invited.over' : 'invited.failed')}</h1>
        <p className="text-sm text-muted-foreground">
          {t(isOver ? 'invited.overHint' : 'invited.failedHint')}
        </p>
      </section>
    );
  }

  const { organization, services, connected, returnUrl } = invited.data;
  const name = way?.connector ?? picked ?? (services.length === 1 ? services[0].name : undefined);
  const service = services.find((one) => one.name === name);
  const again = () => {
    setWay(undefined);
    setPicked(undefined);
    finish.reset();
    connect.reset();
    login.reset();
    add.reset();
  };

  return (
    <div className="flex w-full max-w-2xl flex-col gap-5">
      <header className="flex flex-col gap-1">
        <h1 className="text-xl font-semibold">{t('invited.title')}</h1>
        <p className="text-sm text-muted-foreground">{t('invited.who', { organization })}</p>
      </header>

      {connected.length > 0 && (
        <section className="flex flex-col gap-3 rounded-lg border bg-card p-4" role="status">
          <h2 className="text-sm font-semibold">{t('invited.connected')}</h2>
          <ul className="flex flex-col gap-1 text-sm">
            {connected.map((account, at) => (
              <li key={at} className="flex items-center gap-2">
                <Check aria-hidden className="h-4 w-4 shrink-0 text-primary" />
                {account.name}
                <span className="text-muted-foreground">
                  {services.find((one) => one.name === account.connector)?.title}
                </span>
              </li>
            ))}
          </ul>
          {returnUrl !== null ? (
            <Button asChild className="self-start">
              <a href={returnUrl}>{t('invited.back')}</a>
            </Button>
          ) : (
            <p className="text-sm text-muted-foreground">{t('invited.close')}</p>
          )}
        </section>
      )}

      {finish.isError && (
        <p role="alert" className="text-sm font-medium text-destructive">
          {problem(finish.error, t)}
        </p>
      )}

      <section className="flex flex-col gap-4 rounded-lg border bg-card p-4 sm:p-6">
        <h2 className="text-base font-semibold">
          {service ? service.title : t(connected.length > 0 ? 'invited.another' : 'invited.choose')}
        </h2>
        {!service && <ServicePicker services={services} onPick={(one) => setPicked(one.name)} />}
        {service && !way && service.app !== null && !service.ready && (
          <p className="text-sm">{t('invited.notReady', { organization })}</p>
        )}
        {service && !way && (service.app === null || service.ready) && (
          <ConnectForm
            key={service.name}
            service={service}
            failure={connect.error ?? login.error}
            busy={connect.isPending || login.isPending || login.isSuccess}
            onSubmit={(fields) => {
              const body = { connector: service.name, fields };
              if (service.app !== null) login.mutate(body);
              else connect.mutate(body);
            }}
          />
        )}
        {service && way && (
          <>
            <p className="text-sm text-muted-foreground">
              {t('invited.accounts', { identity: way.identity ?? service.title })}
            </p>
            <AvailableAccounts
              service={service}
              available={available}
              onChosen={(accounts) => add.mutate(accounts)}
            />
            {add.isError && (
              <p role="alert" className="text-sm font-medium text-destructive">
                {problem(add.error, t)}
              </p>
            )}
          </>
        )}
        {service && (services.length > 1 || way) && (
          <button type="button" className="self-start text-sm underline" onClick={again}>
            {t('invited.again')}
          </button>
        )}
      </section>
    </div>
  );
}
