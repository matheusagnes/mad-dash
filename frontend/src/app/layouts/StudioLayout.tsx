import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { Navigate, useLocation } from 'react-router';
import { useUiStore } from '@/app/ui-store';
import { DemoBanner, DemoWorkspaceOutlet } from '@/features/demo/DemoBanner';
import { useSessionStore } from '@/features/auth/session-store';
import { Sidebar, SidebarDrawer } from '@/app/layouts/Sidebar';
import { Topbar } from '@/app/layouts/Topbar';
import { RouteFocus } from '@/app/layouts/RouteFocus';
import { useNotices } from '@/features/devices/useNotices';
import { isOpenToCustomers, useOpenCustomer } from '@/features/customers/open-customer';
import { AssistantDock } from '@/features/assistant/components/AssistantDock';
import { MoveDialog } from '@/features/collections/components/MoveDialog';
import { FirstRunGate } from '@/features/onboarding/components/FirstRunGate';
import { ShortcutLayer } from '@/features/shortcuts/components/ShortcutLayer';
import { useCurrentRole } from '@/features/organizations/queries';
import { useCurrentOrganization } from '@/features/settings/queries';
import { useStudioBrand } from '@/features/brand/studio-look';
import { applyPalette } from '@/shared/blocks/palette';
import { setFormats } from '@/shared/formats';
import { Skeleton } from '@/shared/ui/skeleton';

export function StudioLayout() {
  const { t } = useTranslation('common');
  const { role } = useCurrentRole();
  const demo = useSessionStore((state) => state.user?.demo);
  const organization = useCurrentOrganization().data;
  const palette = organization?.palette;
  const { isPending, external, customer } = useOpenCustomer();
  const { pathname } = useLocation();
  // Before the pages, which write with them. They are drawn again when the choice changes, but
  // for the one where it is made.
  setFormats(organization?.formats);
  const drawn = pathname.startsWith('/settings') ? '' : JSON.stringify(organization?.formats);
  useStudioBrand(external ? customer?.brand : organization?.brand);
  useEffect(() => {
    applyPalette(palette);
    return () => applyPalette(null);
  }, [palette]);
  useNotices();
  const canEdit = role !== null && role !== 'viewer';
  const presenting = useUiStore((state) => state.presenting);
  return (
    <div className="flex h-screen overflow-hidden bg-background">
      <RouteFocus />
      <a
        href="#main-content"
        className="sr-only rounded-md bg-card text-foreground shadow-md focus:not-sr-only focus:fixed focus:left-3 focus:top-3 focus:z-50 focus:p-3 focus:outline focus:outline-2 focus:outline-ring"
        onClick={(event) => {
          event.preventDefault();
          const main = document.getElementById('main-content');
          main?.focus();
          main?.scrollTo(0, 0);
        }}
      >
        {t('skipToContent')}
      </a>
      {/* Keyboard layer + `?` cheat sheet: mounted once, for every studio
          screen. Renders no chrome of its own. */}
      <ShortcutLayer />
      {/* Sends a brand-new member to /getting-started exactly once. */}
      {canEdit && <FirstRunGate />}
      {canEdit && <MoveDialog />}
      {/* Two shapes of the same navigation: a rail from `lg` up, an overlay
          drawer below it (only one is ever visible). */}
      {!presenting && (
        <>
          <Sidebar />
          <SidebarDrawer />
        </>
      )}
      <div className="flex min-w-0 flex-1 flex-col">
        {!presenting && (
          <>
            <Topbar />
            <DemoBanner />
          </>
        )}
        <main
          id="main-content"
          tabIndex={-1}
          className="relative flex-1 overflow-y-auto p-4 focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring sm:p-6"
        >
          {isPending ? (
            <Skeleton className="mx-auto h-40 max-w-6xl" />
          ) : external && !isOpenToCustomers(pathname) ? (
            <Navigate to="/home" replace />
          ) : (
            <DemoWorkspaceOutlet key={drawn} />
          )}
        </main>
      </div>
      {/* Right rail, mounted OUTSIDE the main column so it keeps its own
          full-height scroll and survives route changes with the chat intact.
          Below `lg` it takes over the whole viewport instead — see the dock. */}
      {canEdit && !demo && !presenting && <AssistantDock />}
    </div>
  );
}
