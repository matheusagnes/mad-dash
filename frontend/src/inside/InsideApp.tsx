import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { createMemoryRouter, RouterProvider } from 'react-router';
import i18n, { SUPPORTED_LOCALES } from '@/app/i18n';
import { RouteFallback } from '@/app/layouts/RouteFallback';
import { useUiStore } from '@/app/ui-store';
import { useSessionStore } from '@/features/auth/session-store';
import { DashboardViewPage } from '@/features/dashboards/pages/DashboardViewPage';
import { ApiError } from '@/lib/http';
import type { HostEnter } from '@/shared/bridge/protocol';
import { useHostBridge } from '@/shared/bridge/useHostBridge';
import type { ThemeConfig } from '@/shared/blocks/types';
import { FoldersPage } from './FoldersPage';
import { InsideLayout } from './InsideLayout';
import { enter } from './session';

/** The part of a session after which the next one is asked for. */
const RENEW_AT = 0.8;
/** One that was just given and is refused again would go round without a pause. */
const PAUSE_MS = 5_000;

const language = (asked: string | undefined) =>
  SUPPORTED_LOCALES.find((one) => one.slice(0, 2) === asked?.slice(0, 2).toLowerCase());

const addressOf = (dashboard: string | undefined) =>
  dashboard ? `/dashboards/${encodeURIComponent(dashboard)}` : '/';

const newRouter = (first: string) =>
  createMemoryRouter(
    [
      {
        element: <InsideLayout />,
        children: [
          { path: '/dashboards/:ulid', element: <DashboardViewPage /> },
          {
            path: '/dashboards/:ulid/edit',
            lazy: async () => ({
              Component: (await import('@/features/dashboards/pages/DashboardEditPage'))
                .DashboardEditPage,
            }),
          },
          {
            path: '/explore',
            lazy: async () => ({
              Component: (await import('@/features/explore/pages/ExplorePage')).ExplorePage,
            }),
          },
          { path: '*', element: <FoldersPage /> },
        ],
      },
    ],
    { initialEntries: [first] },
  );

export function InsideApp() {
  const { t } = useTranslation('common');
  const phase = useSessionStore((state) => state.phase);
  const [router, setRouter] = useState<ReturnType<typeof newRouter> | null>(null);
  const [isRefused, setIsRefused] = useState(false);
  const [endsAt, setEndsAt] = useState<number | null>(null);
  const asked = useRef<string | undefined>(undefined);
  const enteredAt = useRef(-Infinity);
  const turn = useRef(0);

  const dress = (theme: ThemeConfig | undefined) => {
    if (theme?.mode === 'light' || theme?.mode === 'dark') {
      useUiStore.getState().setTheme(theme.mode);
    }
  };

  const come = async ({ jwt, dashboard, theme, locale }: HostEnter) => {
    const own = ++turn.current;
    dress(theme);
    try {
      const { from, until } = await enter(jwt);
      if (own !== turn.current) return;
      await i18n.changeLanguage(
        language(locale) ?? language(useSessionStore.getState().user?.locale) ?? i18n.language,
      );
      enteredAt.current = from;
      setEndsAt(until);
      setIsRefused(false);
      if (!router) setRouter(newRouter(addressOf(dashboard)));
      else if (asked.current !== dashboard) void router.navigate(addressOf(dashboard));
      asked.current = dashboard;
      bridge.send({ type: 'embed:loaded', name: '' });
    } catch (error) {
      if (own !== turn.current) return;
      // One that was going on goes on until it ends.
      if (useSessionStore.getState().phase !== 'authed') setIsRefused(true);
      bridge.send({
        type: 'embed:error',
        code: error instanceof ApiError ? error.code : 'embed.unavailable',
        message: error instanceof ApiError ? error.message : 'The session could not be opened.',
      });
    }
  };

  const bridge = useHostBridge({
    capabilities: ['pages'],
    handlers: {
      onEnter: (message) => void come(message),
      onTheme: ({ theme }) => dress(theme),
    },
  });
  const { send } = bridge;
  const renew = useCallback(() => send({ type: 'embed:renew' }), [send]);

  useEffect(() => {
    if (endsAt === null) return;
    const timer = setTimeout(renew, Math.max((endsAt - Date.now()) * RENEW_AT, PAUSE_MS));
    return () => clearTimeout(timer);
  }, [endsAt, renew]);

  // The server ended it before the time.
  useEffect(() => {
    if (phase !== 'unauthed') return;
    if (Date.now() - enteredAt.current > PAUSE_MS) renew();
    else setIsRefused(true);
  }, [phase, renew]);

  if (router && phase === 'authed') return <RouterProvider router={router} />;
  if (!isRefused) return <RouteFallback />;
  return (
    <main role="alert" className="mx-auto max-w-md px-4 py-16 text-center">
      <h1 className="text-base font-semibold">{t('inside.refused')}</h1>
      <p className="mt-1 text-sm text-muted-foreground">{t('inside.refusedHint')}</p>
    </main>
  );
}
