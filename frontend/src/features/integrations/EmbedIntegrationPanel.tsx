import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Code2 } from 'lucide-react';
import { MadDashDashboard } from '@mad-dash/react';
import { dashboardsApi } from '@/features/dashboards/api';
import { useCurrentRole } from '@/features/organizations/queries';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { downloadBytes } from '@/lib/download';
import { createPortalStarter } from './starter';
import { integrationApi, type PreviewSession } from './api';

const selectClass = 'h-10 w-full rounded-md border border-input bg-background px-3 text-sm';

export function EmbedIntegrationPanel() {
  const { role } = useCurrentRole();
  if (role === null || role === 'viewer') return null;
  return <IntegrationWorkflow />;
}

function IntegrationWorkflow() {
  const { t } = useTranslation('integration');
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const [dashboard, setDashboard] = useState('');
  const list = useQuery({
    queryKey: ['dashboards', 'integration', search, page],
    queryFn: () => dashboardsApi.list({ search, page, perPage: 20 }),
  });
  return (
    <section
      className="space-y-4 rounded-xl border bg-card p-5"
      aria-labelledby="integration-title"
    >
      <header>
        <h3 id="integration-title" className="flex items-center gap-2 text-lg font-semibold">
          <Code2 aria-hidden className="h-5 w-5" />
          {t('title')}
        </h3>
        <p className="mt-2 max-w-3xl text-sm text-muted-foreground">{t('description')}</p>
      </header>
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="space-y-2">
          <Label htmlFor="integration-search">{t('search')}</Label>
          <Input
            id="integration-search"
            value={search}
            onChange={(event) => {
              setSearch(event.target.value);
              setPage(1);
              setDashboard('');
            }}
          />
        </div>
        <div className="space-y-2">
          <Label htmlFor="integration-dashboard">{t('dashboard')}</Label>
          <select
            id="integration-dashboard"
            className={selectClass}
            value={dashboard}
            onChange={(event) => setDashboard(event.target.value)}
          >
            <option value="">{t('choose')}</option>
            {list.data?.items.map((item) => (
              <option
                key={item.ulid}
                value={item.ulid}
                disabled={!item.publishedAt || item.permissions?.canEdit === false}
              >
                {item.name}
                {!item.publishedAt ? ` — ${t('draft')}` : ''}
              </option>
            ))}
          </select>
        </div>
      </div>
      {list.isError && <p role="alert">{t('failed')}</p>}
      <div className="flex gap-2">
        <Button
          variant="outline"
          disabled={page === 1}
          onClick={() => {
            setPage(page - 1);
            setDashboard('');
          }}
        >
          {t('previous')}
        </Button>
        <Button
          variant="outline"
          disabled={!list.data || page * 20 >= list.data.meta.total}
          onClick={() => {
            setPage(page + 1);
            setDashboard('');
          }}
        >
          {t('next')}
        </Button>
      </div>
      {dashboard && <DashboardIntegration key={dashboard} dashboard={dashboard} />}
    </section>
  );
}

function DashboardIntegration({ dashboard }: { dashboard: string }) {
  const { isAdmin } = useCurrentRole();
  const { t, i18n } = useTranslation('integration');
  const report = useQuery({
    queryKey: ['embed-integration', dashboard],
    queryFn: () => integrationApi.report(dashboard),
  });
  const [parameter, setParameter] = useState('');
  const [values, setValues] = useState<[string, string]>(['', '']);
  const [mode, setMode] = useState<'light' | 'dark'>('light');
  const [accent, setAccent] = useState('#2563eb');
  const [locale, setLocale] = useState(i18n.language);
  const [sessions, setSessions] = useState<PreviewSession[]>([]);
  const active = useRef<PreviewSession[]>([]);
  const mounted = useRef(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const selected = report.data?.parameters.find((item) => item.name === parameter);
  const clear = () => {
    const previous = active.current;
    active.current = [];
    setSessions([]);
    setError('');
    previous.forEach((session) => {
      void integrationApi.revoke(session.jti).catch(() => {});
    });
  };
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      active.current.forEach((session) => {
        void integrationApi.revoke(session.jti).catch(() => {});
      });
      active.current = [];
    };
  }, []);
  const compare = async () => {
    if (!report.data) return;
    clear();
    setBusy(true);
    try {
      const result = await integrationApi.preview(
        dashboard,
        parameter,
        values,
        report.data.version,
      );
      if (!mounted.current) {
        result.sessions.forEach((session) => {
          void integrationApi.revoke(session.jti).catch(() => {});
        });
        return;
      }
      active.current = result.sessions;
      setSessions(result.sessions);
    } catch {
      if (mounted.current) {
        setError(t('failed'));
        void report.refetch();
      }
    } finally {
      if (mounted.current) setBusy(false);
    }
  };
  if (report.isPending) return <p role="status">{t('loading')}</p>;
  if (report.isError) return <p role="alert">{t('failed')}</p>;
  return (
    <div className="space-y-5 border-t pt-5">
      <p className="text-sm">
        {t('publication', { version: report.data.version, count: report.data.widgets.length })}
      </p>
      <p className="max-w-3xl text-sm text-muted-foreground">{t('coverageHint')}</p>
      <Label htmlFor="integration-param">{t('parameter')}</Label>
      <select
        id="integration-param"
        className={selectClass}
        value={parameter}
        disabled={busy}
        onChange={(event) => {
          clear();
          setParameter(event.target.value);
        }}
      >
        <option value="">{t('chooseParameter')}</option>
        {report.data.parameters.map((item) => (
          <option key={item.name} value={item.name}>
            {item.name}
          </option>
        ))}
      </select>
      {!report.data.parameters.length && <p role="status">{t('noParameters')}</p>}
      {selected && (
        <p className="text-sm" role="status">
          {selected.complete ? t('declared') : t('missing', { names: selected.missing.join(', ') })}
        </p>
      )}
      <Link className="inline-block text-sm underline" to={`/dashboards/${dashboard}/edit`}>
        {t('edit')}
      </Link>
      <div className="grid gap-4 sm:grid-cols-2">
        {([0, 1] as const).map((index) => (
          <div key={index} className="space-y-2">
            <Label htmlFor={`integration-customer-${index}`}>
              {t(index === 0 ? 'customerA' : 'customerB')}
            </Label>
            <Input
              id={`integration-customer-${index}`}
              value={values[index]}
              maxLength={255}
              disabled={busy}
              onChange={(event) => {
                clear();
                setValues(
                  values.map((value, i) => (i === index ? event.target.value : value)) as [
                    string,
                    string,
                  ],
                );
              }}
            />
          </div>
        ))}
      </div>
      <fieldset className="grid gap-4 rounded-lg border p-4 sm:grid-cols-3">
        <legend className="px-1 text-sm font-medium">{t('appearance')}</legend>
        <div className="space-y-2">
          <Label htmlFor="integration-mode">{t('mode')}</Label>
          <select
            id="integration-mode"
            className={selectClass}
            value={mode}
            onChange={(event) => setMode(event.target.value as 'light' | 'dark')}
          >
            <option value="light">{t('light')}</option>
            <option value="dark">{t('dark')}</option>
          </select>
        </div>
        <div className="space-y-2">
          <Label htmlFor="integration-accent">{t('accent')}</Label>
          <Input
            id="integration-accent"
            type="color"
            value={accent}
            onChange={(event) => setAccent(event.target.value)}
          />
        </div>
        <div className="space-y-2">
          <Label htmlFor="integration-locale">{t('language')}</Label>
          <select
            id="integration-locale"
            className={selectClass}
            value={locale}
            onChange={(event) => setLocale(event.target.value)}
          >
            <option value="pt-BR">Português</option>
            <option value="en">English</option>
            <option value="es">Español</option>
          </select>
        </div>
      </fieldset>
      <p className="text-sm text-muted-foreground">{t('previewHint')}</p>
      <div className="flex flex-wrap gap-2">
        <Button
          disabled={
            busy ||
            !selected?.complete ||
            !values[0].trim() ||
            !values[1].trim() ||
            values[0] === values[1]
          }
          onClick={() => void compare()}
        >
          {busy ? t('loading') : t('compare')}
        </Button>
        {!!sessions.length && (
          <Button variant="outline" onClick={clear}>
            {t('close')}
          </Button>
        )}
      </div>
      <details className="rounded-lg border p-4">
        <summary className="cursor-pointer font-medium">{t('starterTitle')}</summary>
        <p className="my-3 max-w-3xl text-sm text-muted-foreground">{t('starterHint')}</p>
        <p className="my-3 max-w-3xl text-sm text-muted-foreground">
          {t('keyHint')}{' '}
          {isAdmin ? (
            <a href="#api-keys" className="font-medium text-primary underline">
              {t('keyLink')}
            </a>
          ) : (
            t('keyAsk')
          )}
        </p>
        <Button
          variant="outline"
          disabled={
            !selected?.complete || !values[0].trim() || !values[1].trim() || values[0] === values[1]
          }
          onClick={() =>
            downloadBytes(
              createPortalStarter({
                baseUrl: import.meta.env.VITE_EMBED_ORIGIN ?? window.location.origin,
                dashboard,
                parameter,
                customers: values,
                theme: { mode, accent },
                locale,
              }),
              'mad-dash-customer-portal.zip',
              'application/zip',
            )
          }
        >
          {t('download')}
        </Button>
      </details>
      {error && <p role="alert">{error}</p>}
      {!!sessions.length && (
        <div className="grid gap-4 lg:grid-cols-2">
          {sessions.map((session, index) => (
            <section
              key={session.jti}
              className="min-w-0 overflow-hidden rounded-lg border"
              aria-label={t(index === 0 ? 'customerA' : 'customerB')}
            >
              <h4 className="break-words border-b p-3 text-sm font-medium">
                {t(index === 0 ? 'customerA' : 'customerB')}: {values[index]}
              </h4>
              <MadDashDashboard
                key={`${session.jti}:${locale}`}
                baseUrl={import.meta.env.VITE_EMBED_ORIGIN ?? window.location.origin}
                apiBase={`${import.meta.env.VITE_API_URL || window.location.origin}/api/embed/v1`}
                dashboard={dashboard}
                token={session.token}
                theme={{ mode, accent }}
                locale={locale}
                autoResize={false}
                minHeight={460}
                iframeTitle={t(index === 0 ? 'customerA' : 'customerB')}
                onError={() => setError(t('previewFailed'))}
              />
            </section>
          ))}
        </div>
      )}
    </div>
  );
}
