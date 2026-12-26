import { lazy, Suspense } from 'react';
import { Navigate, NavLink, useLocation } from 'react-router';
import { useTranslation } from 'react-i18next';
import { Settings } from 'lucide-react';
import { BrandPanel } from '@/features/brand/BrandPanel';
import { ThemesPanel } from '@/features/brand/ThemesPanel';
import { useOpenCustomer } from '@/features/customers/open-customer';
import { useCurrentRole } from '@/features/organizations/queries';
import { AccountPanels } from '@/features/account/AccountPanels';
import { ApiKeysPanel } from '@/features/api-keys/ApiKeysPanel';
import { AssistantPanel } from '@/features/assistant/components/AssistantPanel';
import { AuditPanel } from '@/features/audit/AuditPanel';
import { SignInsPanel } from '@/features/account/SignInsPanel';
import { SignInRulesPanel } from '@/features/second-factor/SignInRulesPanel';
import { McpPanel } from '@/features/mcp/components/McpPanel';
import { WebhooksPanel } from '@/features/webhooks/WebhooksPanel';
import { ChannelsPanel } from '@/features/notifications/components/ChannelsPanel';
import { GroupsPanel } from '@/features/access/components/GroupsPanel';
import { ContentAsCodePanel } from '@/features/content-code/ContentAsCodePanel';
import { DataAccessInventoryPanel } from '@/features/access/components/DataAccessInventoryPanel';
import { MembersPanel } from '@/features/organization/components/MembersPanel';
import { InvitationsPanel } from '@/features/organization/components/InvitationsPanel';
import { CachePolicyPanel } from '@/features/settings/components/CachePolicyPanel';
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

const SECTIONS = [
  { id: 'account', admin: false },
  { id: 'team', admin: true },
  { id: 'security', admin: true },
  { id: 'audit', admin: true },
  { id: 'data-access', admin: true },
  { id: 'workspace', admin: false },
  { id: 'appearance', admin: true },
  { id: 'assistant', admin: true },
  { id: 'delivery', admin: false },
  { id: 'integrations', admin: false },
  { id: 'operations', admin: true },
  { id: 'metadata', admin: true },
] as const;

/** Addressable settings with permission gates before any panel is mounted. */
export function SettingsPage() {
  const { t } = useTranslation('settings');
  const { isAdmin, isPending, role } = useCurrentRole();
  const { external } = useOpenCustomer();
  const location = useLocation();
  const sectionId = location.pathname.slice('/settings'.length).replace(/^\/+|\/+$/g, '');
  const sections = SECTIONS.filter(
    (section) =>
      (!section.admin || isAdmin) &&
      (!external || section.id === 'account') &&
      (section.id !== 'integrations' || isAdmin || role === 'editor'),
  );
  const current = sections.find((section) => section.id === sectionId);

  if (isPending) return <Skeleton className="h-48 w-full" />;
  if (sectionId === '' && role !== null)
    return <Navigate to={isAdmin ? '/settings/team' : '/settings/workspace'} replace />;

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-6">
      <header>
        <h1 className="text-xl font-bold">{t('common:settings.title')}</h1>
        {!external && <p className="mt-1 text-sm text-muted-foreground">{t('navigationHint')}</p>}
      </header>
      {!external && (
        <nav
          aria-label={t('navigation')}
          className="flex flex-wrap gap-2 border-b border-border pb-4"
        >
          {sections.map((section) => (
            <NavLink
              key={section.id}
              to={`/settings/${section.id}`}
              className={({ isActive }) =>
                cn(
                  'rounded-md px-3 py-2 text-sm font-medium transition-colors hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                  isActive ? 'bg-accent text-accent-foreground' : 'text-muted-foreground',
                )
              }
            >
              {t(`sections.${section.id}`)}
            </NavLink>
          ))}
        </nav>
      )}
      {!current || role === null ? (
        <EmptyState
          icon={Settings}
          title={t('sectionUnavailable')}
          description={t('sectionUnavailableHint')}
        />
      ) : (
        <section aria-label={t(`sections.${current.id}`)} className="flex flex-col gap-8">
          <h2 className="text-lg font-semibold">{t(`sections.${current.id}`)}</h2>
          <Suspense fallback={<Skeleton className="h-48 w-full" />}>
            {current.id === 'account' && <AccountPanels />}
            {current.id === 'security' && (
              <>
                <SecurityCenterPanel />
                <SignInRulesPanel />
                <SignInsPanel team />
              </>
            )}
            {current.id === 'audit' && <AuditPanel />}
            {current.id === 'team' && (
              <>
                <MembersPanel />
                <GroupsPanel />
                <InvitationsPanel />
              </>
            )}
            {current.id === 'workspace' && <OrganizationPanel />}
            {current.id === 'appearance' && (
              <>
                <BrandPanel />
                <ThemesPanel />
              </>
            )}
            {current.id === 'assistant' && <AssistantPanel />}
            {current.id === 'data-access' && <DataAccessInventoryPanel />}
            {current.id === 'delivery' && <ChannelsPanel />}
            {current.id === 'integrations' && (
              <>
                <EmbedIntegrationPanel />
                {isAdmin && <ApiKeysPanel />}
                {isAdmin && <WebhooksPanel />}
                <SolutionPackagesPanel />
                {isAdmin && <ContentAsCodePanel />}
                {isAdmin && (
                  <>
                    <McpPanel />
                    <SsoPanel />
                  </>
                )}
              </>
            )}
            {current.id === 'operations' && (
              <>
                <CachePolicyPanel />
                <UsagePanel />
                <QueryPerformancePanel />
              </>
            )}
            {current.id === 'metadata' && <MetadataPanel />}
          </Suspense>
        </section>
      )}
    </div>
  );
}
