import { useMutation } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, Outlet, useLocation, useNavigate } from 'react-router';
import { useSessionStore } from '@/features/auth/session-store';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { demoApi, INSTALL_URL } from './api';
import { enterDemo } from './enter-demo';

export function DemoBanner() {
  const { t } = useTranslation('demo');
  const demo = useSessionStore((state) => state.user?.demo);
  const navigate = useNavigate();
  const [clock, setClock] = useState(Date.now);
  const [confirm, setConfirm] = useState(false);
  const reset = useMutation({
    mutationFn: demoApi.reset,
    onSuccess: (session) => enterDemo(session, navigate),
  });
  useEffect(() => {
    if (!demo) return;
    const tick = () => {
      const now = Date.now();
      setClock(now);
      if (new Date(demo.expiresAt).getTime() <= now) useSessionStore.getState().clearSession();
    };
    tick();
    const interval = window.setInterval(tick, 15_000);
    return () => window.clearInterval(interval);
  }, [demo]);
  if (!demo) return null;
  const minutes = Math.max(0, Math.ceil((new Date(demo.expiresAt).getTime() - clock) / 60_000));

  return (
    <aside
      aria-label={t('banner')}
      className="flex flex-wrap items-center gap-x-4 gap-y-1 border-b bg-secondary px-4 py-2 text-sm"
    >
      <p className="mr-auto">
        <strong>{t('banner')}</strong> · {t('remaining', { minutes })}
      </p>
      <Button
        variant="outline"
        size="sm"
        disabled={reset.isPending}
        onClick={() => setConfirm(true)}
      >
        {t(reset.isPending ? 'starting' : 'reset')}
      </Button>
      <a
        className="inline-flex min-h-10 items-center font-medium text-primary underline underline-offset-4"
        href={INSTALL_URL}
      >
        {t('install')}
      </a>
      {reset.isError && (
        <p role="alert" className="w-full text-destructive">
          {t(reset.error instanceof ApiError && reset.error.status === 429 ? 'busy' : 'resetError')}
        </p>
      )}
      <AlertDialog open={confirm} onOpenChange={setConfirm}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('resetTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('resetDescription')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => reset.mutate()}>
              {t('resetConfirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </aside>
  );
}

/** Explain unsupported demo destinations before mounting their administrative forms. */
export function DemoWorkspaceOutlet() {
  const { t } = useTranslation('demo');
  const demo = useSessionStore((state) => state.user?.demo);
  const location = useLocation();
  if (
    demo &&
    !/^\/(home|dashboards|widgets|models|browse|explore|kits|linhagem)(\/|$)/.test(
      location.pathname,
    ) &&
    location.pathname !== '/'
  ) {
    return (
      <section className="mx-auto max-w-xl rounded-xl border bg-card p-6">
        <h1 className="text-xl font-semibold">{t('ownInstallation')}</h1>
        <p className="mt-3 text-muted-foreground">{t('limits')}</p>
        <div className="mt-5 flex flex-wrap gap-3">
          <Button asChild>
            <Link to={`/dashboards/${demo.dashboardUlid}`}>{t('resume')}</Link>
          </Button>
          <Button asChild variant="outline">
            <a href={INSTALL_URL}>{t('install')}</a>
          </Button>
        </div>
      </section>
    );
  }
  return <Outlet />;
}
