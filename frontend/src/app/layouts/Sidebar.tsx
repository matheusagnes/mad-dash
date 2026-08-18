// Studio navigation.
//
// Two shapes, ONE nav list: a persistent rail from the desktop breakpoint up,
// and an overlay drawer below it (a 240px rail on a 390px screen leaves 150px
// for the dashboard). The drawer is a Radix-backed Sheet, so it traps focus
// and closes on Escape like every other overlay here; picking a destination
// closes it, because on a phone the drawer covers what you just navigated to.
import {
  BarChart3,
  Boxes,
  Cable,
  CalendarClock,
  Compass,
  Database,
  LayoutDashboard,
  Network,
  PanelLeft,
  PanelLeftClose,
  Settings,
  Trash2,
} from 'lucide-react';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { NavLink, useLocation } from 'react-router';
import { useUiStore } from '@/app/ui-store';
import { cn } from '@/lib/cn';
import { Sheet, SheetContent, SheetTitle } from '@/shared/ui/sheet';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/shared/ui/tooltip';

const APP_NAME = import.meta.env.VITE_APP_NAME ?? 'mad-dash';

const NAV_ITEMS = [
  { to: '/dashboards', labelKey: 'common:nav.dashboards', icon: LayoutDashboard },
  // Ad-hoc exploration sits next to the saved content it produces.
  { to: '/explore', labelKey: 'explore:nav', icon: Compass },
  // The raw data underneath: tables, previews, and the one-click X-ray. It is
  // the shortest path from a fresh connection to a first dashboard.
  { to: '/browse', labelKey: 'browse:nav', icon: Database },
  { to: '/widgets', labelKey: 'common:nav.widgets', icon: BarChart3 },
  { to: '/models', labelKey: 'common:nav.models', icon: Boxes },
  { to: '/connections', labelKey: 'common:nav.connections', icon: Cable },
  // Governance, right after the content it maps: what feeds what, and what
  // breaks if you touch it.
  { to: '/linhagem', labelKey: 'lineage:nav', icon: Network },
  // Commentary on the content: the events every time chart is annotated with.
  { to: '/linhas-do-tempo', labelKey: 'timelines:nav', icon: CalendarClock },
  // Between the content sections and Settings: the trash is where deleted
  // content lives, not a preference.
  { to: '/lixeira', labelKey: 'trash:nav', icon: Trash2 },
  { to: '/settings', labelKey: 'common:nav.settings', icon: Settings },
] as const;

function Brand({ collapsed = false }: { collapsed?: boolean }) {
  return (
    <div
      className={cn(
        'flex h-14 items-center gap-2.5 border-b border-border px-4',
        collapsed && 'justify-center px-0',
      )}
    >
      <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-primary text-primary-foreground">
        <BarChart3 className="h-[18px] w-[18px]" />
      </span>
      {!collapsed && (
        <span className="truncate text-base font-bold tracking-tight text-foreground">
          {APP_NAME}
        </span>
      )}
    </div>
  );
}

/**
 * The nav list itself. `touch` widens the rows to a 44px target — the drawer
 * is only ever driven by a finger.
 */
function SidebarNav({
  collapsed = false,
  touch = false,
  onNavigate,
}: {
  collapsed?: boolean;
  touch?: boolean;
  onNavigate?: () => void;
}) {
  const { t } = useTranslation();

  return (
    <nav className="flex flex-1 flex-col gap-1 overflow-y-auto p-2">
      {NAV_ITEMS.map(({ to, labelKey, icon: Icon }) => {
        const link = (
          <NavLink
            key={to}
            to={to}
            onClick={onNavigate}
            className={({ isActive }) =>
              cn(
                'flex items-center gap-3 rounded-md px-3 py-2 text-sm font-medium text-muted-foreground transition-colors',
                'hover:bg-accent hover:text-accent-foreground',
                isActive && 'bg-accent text-accent-foreground',
                collapsed && 'justify-center px-0',
                touch && 'min-h-11 text-base',
              )
            }
          >
            <Icon className={cn('shrink-0', touch ? 'h-5 w-5' : 'h-4 w-4')} />
            {!collapsed && <span className="truncate">{t(labelKey)}</span>}
          </NavLink>
        );
        if (!collapsed) return link;
        return (
          <Tooltip key={to}>
            <TooltipTrigger asChild>{link}</TooltipTrigger>
            <TooltipContent side="right">{t(labelKey)}</TooltipContent>
          </Tooltip>
        );
      })}
    </nav>
  );
}

/** The overlay shape, below the desktop breakpoint. */
export function SidebarDrawer() {
  const { t } = useTranslation();
  const open = useUiStore((state) => state.mobileNavOpen);
  const setOpen = useUiStore((state) => state.setMobileNavOpen);
  const location = useLocation();

  // A route change from anywhere (a command-palette jump, a card link inside
  // the drawer) must not leave the overlay covering the destination. The
  // ref skips the mount run: closing on mount would slam the drawer shut the
  // instant it was asked to open.
  const seenPath = useRef(location.pathname);
  useEffect(() => {
    if (seenPath.current === location.pathname) return;
    seenPath.current = location.pathname;
    setOpen(false);
  }, [location.pathname, setOpen]);

  return (
    <Sheet open={open} onOpenChange={setOpen}>
      <SheetContent side="left" className="p-0" aria-label={t('mobile:nav.label')} hideClose>
        <SheetTitle className="sr-only">{t('mobile:nav.label')}</SheetTitle>
        <Brand />
        <SidebarNav touch onNavigate={() => setOpen(false)} />
      </SheetContent>
    </Sheet>
  );
}

/** The persistent rail, from the desktop breakpoint up. */
export function Sidebar() {
  const { t } = useTranslation();
  const collapsed = useUiStore((state) => state.sidebarCollapsed);
  const toggleSidebar = useUiStore((state) => state.toggleSidebar);

  return (
    <aside
      className={cn(
        'hidden h-full shrink-0 flex-col border-r border-border bg-card transition-[width] duration-200 lg:flex',
        collapsed ? 'w-16' : 'w-60',
      )}
    >
      <Brand collapsed={collapsed} />

      <SidebarNav collapsed={collapsed} />

      <div className="border-t border-border p-2">
        <button
          type="button"
          onClick={toggleSidebar}
          aria-label={t(collapsed ? 'common:sidebar.expand' : 'common:sidebar.collapse')}
          className={cn(
            'flex w-full items-center gap-3 rounded-md px-3 py-2 text-sm font-medium text-muted-foreground transition-colors',
            'hover:bg-accent hover:text-accent-foreground',
            collapsed && 'justify-center px-0',
          )}
        >
          {collapsed ? (
            <PanelLeft className="h-4 w-4 shrink-0" />
          ) : (
            <>
              <PanelLeftClose className="h-4 w-4 shrink-0" />
              <span className="truncate">{t('common:sidebar.collapse')}</span>
            </>
          )}
        </button>
      </div>
    </aside>
  );
}
