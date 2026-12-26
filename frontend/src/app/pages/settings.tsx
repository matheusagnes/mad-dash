import { lazy, Suspense, type ReactNode } from 'react';
import { Navigate, NavLink, useLocation, useNavigate } from 'react-router';
import { useTranslation } from 'react-i18next';
import { Settings } from 'lucide-react';
import { BrandPanel } from '@/features/brand/BrandPanel';
import { ThemesPanel } from '@/features/brand/ThemesPanel';
import { useOpenCustomer } from '@/features/customers/open-customer';
import { useCurrentRole } from '@/features/organizations/queries';
import type { Ability } from '@/features/organizations/types';
import { AccountPanels } from '@/features/account/AccountPanels';
import { ApiKeysPanel } from '@/features/api-keys/ApiKeysPanel';
import { AssistantPanel } from '@/features/assistant/components/AssistantPanel';
import { AuditPanel } from '@/features/audit/AuditPanel';
import { SignInsPanel } from '@/features/account/SignInsPanel';
import { OwnCodePanel } from '@/features/owncode/OwnCodePanel';
import { SignInRulesPanel } from '@/features/second-factor/SignInRulesPanel';
import { McpPanel } from '@/features/mcp/components/McpPanel';
import { ReferralsPanel } from '@/features/referrals/ReferralsPanel';
import { useAuthOptions } from '@/features/auth/password';
import { SlackPanel } from '@/features/slack/SlackPanel';
import { WebhooksPanel } from '@/features/webhooks/WebhooksPanel';
import { ChannelsPanel } from '@/features/notifications/components/ChannelsPanel';
import { useAccessGroups } from '@/features/access/groups';
import { MailPanel } from '@/features/notifications/components/MailPanel';
import { GroupsPanel } from '@/features/access/components/GroupsPanel';
import { ContentAsCodePanel } from '@/features/content-code/ContentAsCodePanel';
import { DataAccessInventoryPanel } from '@/features/access/components/DataAccessInventoryPanel';
import { useDescribedSources } from '@/features/metadata/access';
import { PythonPanel } from '@/features/transforms/components/PythonPanel';
import { MembersPanel } from '@/features/organization/components/MembersPanel';
import { InvitationsPanel } from '@/features/organization/components/InvitationsPanel';
import { CachePolicyPanel } from '@/features/settings/components/CachePolicyPanel';
import { HostLoginsPanel } from '@/features/host-logins/HostLoginsPanel';
import { TranslationsPanel } from '@/features/translations/TranslationsPanel';
import { EmbedIntegrationPanel } from '@/features/integrations/EmbedIntegrationPanel';
import { SolutionPackagesPanel } from '@/features/solutions/SolutionPackagesPanel';
import { OrganizationPanel } from '@/features/settings/components/OrganizationPanel';
import { QueryPerformancePanel } from '@/features/query-history/components/QueryPerformancePanel';
import { SecurityCenterPanel } from '@/features/operations/center/SecurityCenterPanel';
import { UsagePanel } from '@/features/usage/components/UsagePanel';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { cn } from '@/lib/cn';

const MetadataPanel = lazy(() =>
  import('@/features/metadata/components/MetadataPanel').then((module) => ({
    default: module.MetadataPanel,
  })),
);
const SsoPanel = lazy(() =>
  import('@/features/settings/components/sso/SsoPanel').then((module) => ({
    default: module.SsoPanel,
  })),
);

interface Page {
  id: string;
  /** Who has it, administrators apart. Everybody else does not know that it is there. */
  who: 'all' | 'editor' | 'admin' | 'takesCareOfGroups' | 'describesTables' | Ability;
  /** The first panel already has the title of the page. */
  isTitled?: boolean;
  panels: ReactNode;
}

/** The pages of the settings, each at /settings/{id}, in the order of the menu. */
const GROUPS: { id: string; pages: Page[] }[] = [
  { id: 'me', pages: [{ id: 'account', who: 'all', panels: <AccountPanels /> }] },
  {
    id: 'organization',
    pages: [
      { id: 'workspace', who: 'all', isTitled: true, panels: <OrganizationPanel /> },
      {
        id: 'appearance',
        who: 'settings',
        panels: (
          <>
            <BrandPanel />
            <ThemesPanel />
          </>
        ),
      },
      {
        id: 'assistant',
        who: 'admin',
        panels: (
          <>
            <AssistantPanel />
            <SlackPanel />
          </>
        ),
      },
      { id: 'delivery', who: 'all', isTitled: true, panels: <ChannelsPanel /> },
      { id: 'email', who: 'admin', isTitled: true, panels: <MailPanel /> },
      { id: 'referrals', who: 'admin', isTitled: true, panels: <ReferralsPanel /> },
    ],
  },
  {
    id: 'people',
    pages: [
      {
        id: 'team',
        who: 'admin',
        isTitled: true,
        panels: (
          <>
            <MembersPanel />
            <InvitationsPanel />
          </>
        ),
      },
      { id: 'groups', who: 'takesCareOfGroups', isTitled: true, panels: <GroupsPanel /> },
      {
        id: 'security',
        who: 'admin',
        panels: (
          <>
            <SecurityCenterPanel />
            <SignInRulesPanel />
            <OwnCodePanel />
            <PythonPanel />
            <SignInsPanel team />
          </>
        ),
      },
      { id: 'sso', who: 'admin', isTitled: true, panels: <SsoPanel /> },
      { id: 'audit', who: 'admin', panels: <AuditPanel /> },
    ],
  },
  {
    id: 'data',
    pages: [
      { id: 'data-access', who: 'admin', panels: <DataAccessInventoryPanel /> },
      { id: 'metadata', who: 'describesTables', isTitled: true, panels: <MetadataPanel /> },
      { id: 'content-as-code', who: 'admin', isTitled: true, panels: <ContentAsCodePanel /> },
    ],
  },
  {
    id: 'integrations',
    pages: [
      { id: 'embed', who: 'editor', panels: <EmbedIntegrationPanel /> },
      { id: 'own-systems', who: 'admin', isTitled: true, panels: <HostLoginsPanel /> },
      { id: 'translations', who: 'admin', isTitled: true, panels: <TranslationsPanel /> },
      { id: 'api-keys', who: 'admin', panels: <ApiKeysPanel /> },
      { id: 'webhooks', who: 'admin', panels: <WebhooksPanel /> },
      { id: 'mcp', who: 'admin', isTitled: true, panels: <McpPanel /> },
      { id: 'packages', who: 'editor', panels: <SolutionPackagesPanel /> },
    ],
  },
  {
    id: 'operation',
    pages: [
      { id: 'cache', who: 'settings', isTitled: true, panels: <CachePolicyPanel /> },
      { id: 'usage', who: 'monitoring', isTitled: true, panels: <UsagePanel /> },
      { id: 'performance', who: 'monitoring', isTitled: true, panels: <QueryPerformancePanel /> },
    ],
  },
];

/** Where the addresses of before lead to. */
const MOVED: Record<string, string> = {
  integrations: 'embed',
  'integrations#api-keys': 'api-keys',
  operations: 'cache',
  'team#access-groups': 'groups',
};

/** Addressable settings with permission gates before any panel is mounted. */
export function SettingsPage() {
  const { t } = useTranslation('settings');
  const { isAdmin, can, isPending, role } = useCurrentRole();
  const { external } = useOpenCustomer();
  const led = useAccessGroups(isAdmin || role === 'editor');
  const described = useDescribedSources(!external);
  const hasReferrals = useAuthOptions().data?.referrals === true;
  const { pathname, hash } = useLocation();
  const navigate = useNavigate();
  const id = pathname.slice('/settings'.length).replace(/^\/+|\/+$/g, '');

  if (isPending) return <Skeleton className="h-48 w-full" />;
  const moved = MOVED[id + hash] ?? MOVED[id];
  if (moved) return <Navigate to={`/settings/${moved}`} replace />;
  if (id === '' && role !== null)
    return <Navigate to={isAdmin ? '/settings/team' : '/settings/workspace'} replace />;

  const has: Record<Page['who'], boolean> = {
    all: true,
    editor: role === 'editor',
    admin: false,
    takesCareOfGroups: (led.data?.length ?? 0) > 0,
    describesTables: described.data.length > 0,
    settings: can('settings'),
    monitoring: can('monitoring'),
    deliveries: can('deliveries'),
    data: can('data'),
    transforms: can('transforms'),
  };
  const groups = GROUPS.map((group) => ({
    ...group,
    pages: group.pages.filter(({ id, who }) => {
      if (external) return id === 'account';
      return (isAdmin || has[who]) && (id !== 'referrals' || hasReferrals);
    }),
  })).filter((group) => group.pages.length > 0);
  const current = groups.flatMap((group) => group.pages).find((page) => page.id === id);

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-6">
      <header>
        <h1 className="text-xl font-bold">{t('common:settings.title')}</h1>
        {!external && <p className="mt-1 text-sm text-muted-foreground">{t('navigationHint')}</p>}
      </header>
      <div
        className={cn(
          'grid items-start gap-6',
          !external && 'lg:grid-cols-[208px_minmax(0,1fr)] lg:gap-10',
        )}
      >
        {!external && (
          <>
            <select
              aria-label={t('navigation')}
              value={current?.id ?? ''}
              onChange={(event) => void navigate(`/settings/${event.target.value}`)}
              className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring lg:hidden"
            >
              {!current && <option value="">{t('choose')}</option>}
              {groups.map((group) => (
                <optgroup key={group.id} label={t(`groups.${group.id}`)}>
                  {group.pages.map((page) => (
                    <option key={page.id} value={page.id}>
                      {t(`sections.${page.id}`)}
                    </option>
                  ))}
                </optgroup>
              ))}
            </select>
            <nav aria-label={t('navigation')} className="hidden flex-col gap-5 lg:flex">
              {groups.map((group) => (
                <div key={group.id}>
                  <p
                    id={`settings-${group.id}`}
                    className="mb-1 px-3 text-xs font-semibold text-muted-foreground"
                  >
                    {t(`groups.${group.id}`)}
                  </p>
                  <ul aria-labelledby={`settings-${group.id}`} className="flex flex-col gap-0.5">
                    {group.pages.map((page) => (
                      <li key={page.id}>
                        <NavLink
                          to={`/settings/${page.id}`}
                          className={({ isActive }) =>
                            cn(
                              'block rounded-md px-3 py-1.5 text-sm transition-colors hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                              isActive
                                ? 'bg-accent font-medium text-accent-foreground'
                                : 'text-foreground',
                            )
                          }
                        >
                          {t(`sections.${page.id}`)}
                        </NavLink>
                      </li>
                    ))}
                  </ul>
                </div>
              ))}
            </nav>
          </>
        )}
        {!current || role === null ? (
          <EmptyState
            icon={Settings}
            title={t('sectionUnavailable')}
            description={t('sectionUnavailableHint')}
          />
        ) : (
          <div key={current.id} className="flex min-w-0 flex-col gap-8">
            {!current.isTitled && (
              <h2 className="text-lg font-semibold">{t(`sections.${current.id}`)}</h2>
            )}
            <Suspense fallback={<Skeleton className="h-48 w-full" />}>{current.panels}</Suspense>
          </div>
        )}
      </div>
    </div>
  );
}
