import { useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { ArrowRight, Loader2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { SUPPORTED_LOCALES } from '@/app/i18n';
import { useUiStore } from '@/app/ui-store';
import { useSessionStore } from '@/features/auth/session-store';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { demoApi, INSTALL_URL } from './api';
import { enterDemo } from './enter-demo';

export function DemoPage() {
  const { t, i18n } = useTranslation('demo');
  const setLocale = useUiStore((state) => state.setLocale);
  const navigate = useNavigate();
  const user = useSessionStore((state) => state.user);
  const config = useQuery({ queryKey: ['demo', 'config'], queryFn: demoApi.config, retry: false });
  const start = useMutation({
    mutationFn: demoApi.start,
    onSuccess: (session) => enterDemo(session, navigate),
  });
  const [openedAt] = useState(Date.now);
  const canResume = user?.demo && new Date(user.demo.expiresAt).getTime() > openedAt;

  return (
    <section className="w-full max-w-xl rounded-2xl border bg-card p-6 shadow-sm sm:p-8">
      <div
        role="group"
        aria-label={t('common:language.label')}
        className="mb-5 flex flex-wrap gap-2"
      >
        {SUPPORTED_LOCALES.map((locale) => (
          <Button
            key={locale}
            lang={locale}
            type="button"
            size="sm"
            className="min-h-11"
            variant={i18n.resolvedLanguage === locale ? 'secondary' : 'ghost'}
            aria-pressed={i18n.resolvedLanguage === locale}
            disabled={start.isPending}
            onClick={() => setLocale(locale)}
          >
            {{ 'pt-BR': 'Português', en: 'English', es: 'Español' }[locale]}
          </Button>
        ))}
      </div>
      <p className="text-sm font-semibold text-primary">{t('eyebrow')}</p>
      <h1 className="mt-3 text-3xl font-semibold tracking-tight">{t('title')}</h1>
      <p className="mt-3 text-base text-muted-foreground">{t('description')}</p>
      <ol className="my-6 list-decimal space-y-3 pl-5 text-sm">
        <li>{t('taskSales')}</li>
        <li>{t('taskExplore')}</li>
        <li>{t('taskGoal')}</li>
      </ol>
      <p className="mb-5 rounded-lg bg-secondary p-3 text-sm">
        {t('lifetime', { minutes: config.data?.minutes ?? 30 })}
      </p>
      {config.isPending ? (
        <p role="status">{t('loading')}</p>
      ) : config.isError ? (
        <div role="alert">
          <p>{t('configError')}</p>
          <Button variant="outline" className="mt-3" onClick={() => void config.refetch()}>
            {t('retry')}
          </Button>
        </div>
      ) : !config.data?.enabled || !config.data.runtimeSupported ? (
        <p role="status">{t('unavailable')}</p>
      ) : canResume ? (
        <Button asChild className="w-full">
          <Link to={`/dashboards/${user!.demo!.dashboardUlid}`}>
            {t('resume')}
            <ArrowRight aria-hidden className="h-4 w-4" />
          </Link>
        </Button>
      ) : (
        <Button className="w-full" disabled={start.isPending} onClick={() => start.mutate()}>
          {start.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
          {t(start.isPending ? 'starting' : 'start')}
        </Button>
      )}
      {start.isError && (
        <p role="alert" className="mt-3 text-sm text-destructive">
          {t(start.error instanceof ApiError && start.error.status === 429 ? 'busy' : 'startError')}
        </p>
      )}
      <p className="mt-5 text-sm text-muted-foreground">{t('limits')}</p>
      <a
        className="mt-5 inline-flex min-h-11 items-center text-sm font-medium text-primary underline underline-offset-4"
        href={INSTALL_URL}
      >
        {t('install')}
      </a>
    </section>
  );
}
