// Studio navigation.
//
// Two shapes, ONE nav list: a persistent rail from the desktop breakpoint up,
// and an overlay drawer below it (a 240px rail on a 390px screen leaves 150px
// for the dashboard). The drawer is a Radix-backed Sheet, so it traps focus
// and closes on Escape like every other overlay here; picking a destination
// closes it, because on a phone the drawer covers what you just navigated to.
import {
  Activity,
  BarChart3,
  BookA,
  Boxes,
  Cable,
  BriefcaseBusiness,
  Calculator,
  CalendarClock,
  CalendarDays,
  ChevronDown,
  Folder,
  CircleUser,
  House,
  Layers,
  Database,
  FileSearch,
  LayoutDashboard,
  Megaphone,
  LibraryBig,
  Network,
  PanelLeft,
  PanelLeftClose,
  Plug,
  Settings,
  Sigma,
  Target,
  Trash2,
  Table2,
  Waves,
} from 'lucide-react';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { NavLink, useLocation } from 'react-router';
import { useOpenCustomer } from '@/features/customers/open-customer';
import { useHasCustomers } from '@/features/customers/queries';
import { BrandMark } from '@/features/brand/BrandMark';
import { useCurrentRole } from '@/features/organizations/queries';
import type { Ability } from '@/features/organizations/types';
import { useCurrentOrganization } from '@/features/settings/queries';
import { useSessionStore } from '@/features/auth/session-store';
import { useUiStore } from '@/app/ui-store';
import { cn } from '@/lib/cn';
import { Sheet, SheetContent, SheetTitle } from '@/shared/ui/sheet';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/shared/ui/tooltip';

type NavigationItem = { to: string; labelKey: string; icon: typeof BarChart3 };
const MAIN_ITEMS: NavigationItem[] = [
  { to: '/home', labelKey: 'common:nav.home', icon: House },
  { to: '/dashboards', labelKey: 'common:nav.dashboards', icon: LayoutDashboard },
  { to: '/widgets', labelKey: 'common:nav.widgets', icon: BarChart3 },
  { to: '/studies', labelKey: 'studies:nav', icon: FileSearch },
  { to: '/posts', labelKey: 'posts:nav', icon: CalendarDays },
  { to: '/campaigns', labelKey: 'ads:nav', icon: Megaphone },
  { to: '/collections', labelKey: 'common:collections.label', icon: Folder },
];
const CUSTOMERS: NavigationItem = {
  to: '/customers',
  labelKey: 'customers:nav',
  icon: BriefcaseBusiness,
};
/** All that there is for the people of a customer, with their account. */
const CUSTOMER_ITEMS = MAIN_ITEMS.slice(0, 2);
const DATA_ITEMS: NavigationItem[] = [
  { to: '/data', labelKey: 'data:nav', icon: Layers },
  { to: '/library', labelKey: 'metrics:library.nav', icon: LibraryBig },
  { to: '/metrics', labelKey: 'metrics:nav', icon: Sigma },
  { to: '/browse', labelKey: 'browse:nav', icon: Database },
  { to: '/models', labelKey: 'common:nav.models', icon: Boxes },
  { to: '/connections', labelKey: 'common:nav.connections', icon: Cable },
  { to: '/lake', labelKey: 'lake:nav', icon: Waves },
  { to: '/transforms', labelKey: 'transforms:nav', icon: Table2 },
  { to: '/connectors', labelKey: 'connectors:nav', icon: Plug },
  { to: '/glossary', labelKey: 'glossary:nav', icon: BookA },
  { to: '/goals', labelKey: 'goals:nav', icon: Target },
  { to: '/lineage', labelKey: 'lineage:nav', icon: Network },
];
/** A visitor of the demonstration cannot write in them, and there is nothing to read. */
const CLOSED_IN_DEMO = new Set([
  '/connections',
  '/connectors',
  '/glossary',
  '/lake',
  '/transforms',
  '/goals',
  '/posts',
  '/campaigns',
]);
/** What only an editor may open. */
const FOR_EDITORS = new Set(['/studies', '/lake', '/posts', '/campaigns']);
/** What takes a permission that the role of an editor does not have. */
const FOR_ABILITY: Partial<Record<string, Ability>> = { '/transforms': 'transforms' };
const MORE_ITEMS: NavigationItem[] = [
  { to: '/timelines', labelKey: 'timelines:nav', icon: CalendarClock },
  { to: '/tools', labelKey: 'tools:nav', icon: Calculator },
  { to: '/trash', labelKey: 'trash:nav', icon: Trash2 },
];

function Brand({ collapsed = false }: { collapsed?: boolean }) {
  const organization = useCurrentOrganization().data;
  const { external, customer } = useOpenCustomer();
  const brand = external ? customer?.brand : organization?.brand;
  return (
    <div
      className={cn(
        'flex h-14 items-center gap-2.5 border-b border-border px-4',
        collapsed && 'justify-center px-0',
      )}
    >
      <BrandMark brand={brand} isShort={collapsed} />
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

  const location = useLocation();
  const demo = useSessionStore((state) => state.user?.demo);
  const { role, can } = useCurrentRole();
  const canAuthor = role !== null && role !== 'viewer';
  const mayOpen = ({ to }: NavigationItem) => {
    const ability = FOR_ABILITY[to];
    return (
      !(demo && CLOSED_IN_DEMO.has(to)) &&
      (canAuthor || !FOR_EDITORS.has(to)) &&
      (ability === undefined || can(ability))
    );
  };
  const { external } = useOpenCustomer();
  const hasCustomers = useHasCustomers();
  const renderLink = ({ to, labelKey, icon: Icon }: NavigationItem) => {
    const link = (
      <NavLink
        key={to}
        to={to}
        onClick={onNavigate}
        aria-label={collapsed ? t(labelKey) : undefined}
        className={({ isActive }) =>
          cn(
            'flex items-center gap-3 rounded-md px-3 py-2 text-sm font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
            isActive && 'bg-accent text-accent-foreground',
            collapsed && 'justify-center px-0',
            touch && 'min-h-11 text-base',
          )
        }
      >
        <Icon aria-hidden className={cn('shrink-0', touch ? 'h-5 w-5' : 'h-4 w-4')} />
        {!collapsed && <span className="truncate">{t(labelKey)}</span>}
      </NavLink>
    );
    return collapsed ? (
      <Tooltip key={to}>
        <TooltipTrigger asChild>{link}</TooltipTrigger>
        <TooltipContent side="right">{t(labelKey)}</TooltipContent>
      </Tooltip>
    ) : (
      link
    );
  };
  const group = (labelKey: string, items: NavigationItem[], Icon: typeof BarChart3) =>
    collapsed ? (
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            aria-label={t(labelKey)}
            title={t(labelKey)}
            className={cn(
              'flex min-h-11 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
              items.some((item) => location.pathname.startsWith(item.to)) &&
                'bg-accent text-accent-foreground',
            )}
          >
            <Icon aria-hidden className="h-4 w-4" />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent side="right" align="start" aria-label={t(labelKey)}>
          {items.map(({ to, labelKey: itemLabel, icon: ItemIcon }) => (
            <DropdownMenuItem key={to} asChild>
              <NavLink to={to} onClick={onNavigate} className="min-h-11">
                <ItemIcon aria-hidden />
                {t(itemLabel)}
              </NavLink>
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    ) : (
      <details className="group" open={items.some((item) => location.pathname.startsWith(item.to))}>
        <summary
          className={cn(
            'flex cursor-pointer list-none items-center gap-3 rounded-md px-3 py-2 text-sm font-medium text-muted-foreground hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden',
            touch && 'min-h-11 text-base',
          )}
        >
          <Icon aria-hidden className="h-4 w-4" />
          <span className="flex-1">{t(labelKey)}</span>
          <ChevronDown
            aria-hidden
            className="h-3.5 w-3.5 transition-transform group-open:rotate-180"
          />
        </summary>
        <div className="ml-4 mt-1 flex flex-col gap-1 border-l border-border pl-2">
          {items.map(renderLink)}
        </div>
      </details>
    );
  if (external) {
    return (
      <nav
        aria-label={t('common:nav.main')}
        className="flex flex-1 flex-col gap-1 overflow-y-auto p-2"
      >
        {CUSTOMER_ITEMS.map(renderLink)}
        <div className="flex-1" />
        {renderLink({
          to: '/settings/account',
          labelKey: 'common:user.account',
          icon: CircleUser,
        })}
      </nav>
    );
  }
  return (
    <nav
      aria-label={t('common:nav.main')}
      className="flex flex-1 flex-col gap-1 overflow-y-auto p-2"
    >
      {MAIN_ITEMS.filter(
        (item) => mayOpen(item) && !(item.to === '/studies' && (demo || external)),
      ).map(renderLink)}
      {hasCustomers && renderLink(CUSTOMERS)}
      {group('common:nav.data', DATA_ITEMS.filter(mayOpen), Database)}
      <div className="flex-1" />
      {!demo && renderLink({ to: '/operations', labelKey: 'operations:nav', icon: Activity })}
      {!demo && group('common:nav.more', MORE_ITEMS, CalendarClock)}
      {!demo && renderLink({ to: '/settings', labelKey: 'common:nav.settings', icon: Settings })}
    </nav>
  );
}

/** The overlay shape, below the desktop breakpoint. */
export function SidebarDrawer() {
  const { t } = useTranslation();
  const open = useUiStore((state) => state.mobileNavOpen);
  const setOpen = useUiStore((state) => state.setMobileNavOpen);
  const location = useLocation();
  const opener = useRef<HTMLElement | null>(null);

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
      <SheetContent
        side="left"
        className="p-0"
        aria-label={t('mobile:nav.label')}
        hideClose
        onOpenAutoFocus={() => {
          opener.current =
            document.activeElement instanceof HTMLElement ? document.activeElement : null;
        }}
        onCloseAutoFocus={(event) => {
          if (opener.current?.isConnected) {
            event.preventDefault();
            opener.current.focus({ preventScroll: true });
          }
        }}
      >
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
