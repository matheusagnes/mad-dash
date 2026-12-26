/** Dashboards on a screen that nobody touches, one after the other, for as long as it is on. */
import { QueryClientProvider } from '@tanstack/react-query';
import { ChevronLeft, ChevronRight, Minimize2, MonitorPlay, Pause, Play } from 'lucide-react';
import { type ReactNode, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate, useSearchParams } from 'react-router';
import { useAskedTheme } from '@/app/ui-store';
import { useDashboardLook, useStudioBrand } from '@/features/brand/studio-look';
import { useOpenCustomer } from '@/features/customers/open-customer';
import { Canvas } from '@/features/dashboards/components/Canvas';
import { useEditorStore } from '@/features/dashboards/editor-store';
import { useLiveCards } from '@/features/dashboards/hooks/useLiveCards';
import { usePictures } from '@/features/dashboards/hooks/usePictures';
import { normalizeDoc } from '@/features/dashboards/lib/layout';
import { useDashboard } from '@/features/dashboards/queries';
import { useCurrentOrganization } from '@/features/settings/queries';
import { errorText } from '@/lib/error-text';
import { applyPalette } from '@/shared/blocks/palette';
import { readAddress } from '@/shared/filters/address';
import { gapOf } from '@/shared/look';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { readPlan, tvQueries } from './tv';
import { useAwake } from './use-awake';

export function TvPage() {
  const { t } = useTranslation('tv');
  const [search] = useSearchParams();
  const { dashboards, refreshS } = useMemo(() => readPlan(search), [search]);
  const queries = useMemo(() => tvQueries(refreshS), [refreshS]);
  useEffect(() => () => queries.clear(), [queries]);
  const [at, setAt] = useState(0);
  const [isPaused, setPaused] = useState(false);
  useAwake();
  useAskedTheme(readAddress(search, [], []).theme);

  if (dashboards.length === 0) {
    return (
      <main className="grid min-h-screen place-items-center">
        <h1 className="sr-only">{t('title')}</h1>
        <EmptyState icon={MonitorPlay} title={t('nothing')} description={t('nothingHint')} />
      </main>
    );
  }
  const index = at % dashboards.length;
  const turn = (by: 1 | -1) => setAt((index + by + dashboards.length) % dashboards.length);

  return (
    <QueryClientProvider client={queries}>
      <Screen
        key={dashboards[index]}
        ulid={dashboards[index]}
        isPaused={isPaused}
        onPause={() => setPaused(!isPaused)}
        onTurn={turn}
        place={dashboards.length > 1 ? { at: index + 1, of: dashboards.length } : undefined}
      />
    </QueryClientProvider>
  );
}

interface ScreenProps {
  ulid: string;
  isPaused: boolean;
  onPause: () => void;
  onTurn: (by: 1 | -1) => void;
  place?: { at: number; of: number };
}

function Screen({ ulid, isPaused, onPause, onTurn, place }: ScreenProps) {
  const { t } = useTranslation('tv');
  const navigate = useNavigate();
  const [search] = useSearchParams();
  const { turnS } = readPlan(search);
  const query = useDashboard(ulid);
  const dashboard = query.data;
  const doc = useMemo(() => normalizeDoc(dashboard?.layout), [dashboard?.layout]);
  const [tabAt, setTabAt] = useState(0);
  const tab = doc.tabs[tabAt];
  const content = useRef<HTMLElement>(null);
  const loadPicture = usePictures(ulid);
  const loadLive = useLiveCards(ulid);

  const organization = useCurrentOrganization().data;
  const { external, customer } = useOpenCustomer();
  useStudioBrand(external ? customer?.brand : organization?.brand);
  useDashboardLook(dashboard?.look);
  const palette = organization?.palette;
  useEffect(() => {
    applyPalette(palette);
    return () => applyPalette(null);
  }, [palette]);

  const bindDashboard = useEditorStore((s) => s.bindDashboard);
  const openFilters = useEditorStore((s) => s.openFilters);
  const isReady = useEditorStore((s) => s.dashboardUlid === ulid && s.filtersStarted);
  const defs = dashboard?.filters;
  useEffect(() => {
    if (!defs) return;
    bindDashboard(ulid);
    openFilters(readAddress(search, defs, []).values);
  }, [ulid, defs, search, bindDashboard, openFilters]);

  const next = () => {
    if (tabAt + 1 < doc.tabs.length) return setTabAt(tabAt + 1);
    // For one that is alone, which stays on the screen.
    setTabAt(0);
    onTurn(1);
  };
  const back = () => {
    if (tabAt > 0) return setTabAt(tabAt - 1);
    setTabAt(Math.max(0, doc.tabs.length - 1));
    onTurn(-1);
  };
  const advance = useRef(next);
  useEffect(() => {
    advance.current = next;
  });

  // One that is taller than the screen is seen in parts, during its turn.
  useEffect(() => {
    if (isPaused) return;
    let seconds = 0;
    let part = 0;
    content.current?.scrollTo({ top: 0 });
    const timer = setInterval(() => {
      seconds += 1;
      const box = content.current;
      if (box) {
        const parts = Math.max(
          1,
          Math.ceil(box.scrollHeight / Math.max(1, box.clientHeight) - 0.1),
        );
        const now = Math.min(parts - 1, Math.floor((seconds / turnS) * parts));
        if (now !== part) box.scrollTo({ top: now * box.clientHeight, behavior: 'smooth' });
        part = now;
      }
      if (seconds < turnS) return;
      seconds = 0;
      advance.current();
    }, 1000);
    return () => clearInterval(timer);
  }, [isPaused, turnS, tabAt]);

  const leave = () => {
    if (document.fullscreenElement) void document.exitFullscreen().catch(() => undefined);
    void navigate(`/dashboards/${ulid}`);
  };
  const button = (label: string, icon: ReactNode, run: () => void) => (
    <Button variant="ghost" size="icon" aria-label={label} title={label} onClick={run}>
      {icon}
    </Button>
  );

  return (
    <div className="flex h-screen flex-col bg-background text-foreground">
      <header className="flex items-center gap-2 px-4 py-2">
        <h1 className="min-w-0 truncate text-lg font-bold">{dashboard?.name}</h1>
        {tab && <span className="min-w-0 truncate text-muted-foreground">{tab.title}</span>}
        <span className="flex-1" />
        {place && (
          <span className="whitespace-nowrap text-xs text-muted-foreground">
            {t('place', { ...place })}
          </span>
        )}
        {(place || doc.tabs.length > 1) && (
          <>
            {button(t('back'), <ChevronLeft aria-hidden className="h-4 w-4" />, back)}
            {isPaused
              ? button(t('play'), <Play aria-hidden className="h-4 w-4" />, onPause)
              : button(t('pause'), <Pause aria-hidden className="h-4 w-4" />, onPause)}
            {button(t('next'), <ChevronRight aria-hidden className="h-4 w-4" />, next)}
          </>
        )}
        {button(t('leave'), <Minimize2 aria-hidden className="h-4 w-4" />, leave)}
      </header>
      <main
        ref={content}
        className="min-h-0 flex-1 overflow-y-auto px-4 pb-4 [&_.wcell-actions]:hidden"
      >
        {dashboard && isReady ? (
          <div className={doc.width === 'fixed' ? 'mx-auto max-w-6xl' : undefined}>
            <Canvas
              loadPicture={loadPicture}
              loadLive={loadLive}
              gap={gapOf(dashboard.look)}
              dashUlid={ulid}
              doc={doc}
              tabId={tab?.id ?? null}
              filterDefs={dashboard.filters}
              editMode={false}
            />
          </div>
        ) : query.isError ? (
          <p role="alert" className="py-16 text-center text-muted-foreground">
            {errorText(query.error, t('dash:view.notFound'))}
          </p>
        ) : (
          <div className="grid gap-3 sm:grid-cols-2" aria-busy="true">
            {Array.from({ length: 4 }, (_, i) => (
              <Skeleton key={i} className="h-56" />
            ))}
          </div>
        )}
      </main>
    </div>
  );
}
