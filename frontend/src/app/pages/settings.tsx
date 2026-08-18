import { McpPanel } from '@/features/mcp/components/McpPanel';
import { ChannelsPanel } from '@/features/notifications/components/ChannelsPanel';
import { MembersSettingsPage } from '@/features/organization/pages/MembersSettingsPage';
import { CachePolicyPanel } from '@/features/settings/components/CachePolicyPanel';
import { ModelsAsCodePanel } from '@/features/settings/components/ModelsAsCodePanel';
import { OrganizationPanel } from '@/features/settings/components/OrganizationPanel';
import { QueryPerformancePanel } from '@/features/query-history/components/QueryPerformancePanel';
import { UsagePanel } from '@/features/usage/components/UsagePanel';
import { lazy, Suspense } from 'react';
import { Skeleton } from '@/shared/ui/skeleton';

/**
 * Table metadata is an admin-only editor with its own table + column grids;
 * lazy so the studio's main chunk never carries it for the members who can
 * never open it.
 */
const MetadataPanel = lazy(() =>
  import('@/features/metadata/components/MetadataPanel').then((module) => ({
    default: module.MetadataPanel,
  })),
);

/**
 * SAML + SCIM. Admin-only, opened by a handful of people once per install and
 * never again, and it carries a form, a diagnostics dialog and a member table
 * — so it is lazy for the same reason the metadata editor is: the studio's
 * main chunk should not ship a screen most members can never open.
 */
const SsoPanel = lazy(() =>
  import('@/features/settings/components/sso/SsoPanel').then((module) => ({
    default: module.SsoPanel,
  })),
);

/**
 * Settings shell — every section stacks on the one `/settings/*` screen (no
 * sub-routes yet). MembersSettingsPage carries the page header, so it stays
 * first and the organization-wide preferences follow it in the same column.
 *
 * McpPanel and UsagePanel both render themselves away for anyone who is not an
 * admin, so the column simply ends earlier for an editor or a viewer.
 * ChannelsPanel is the exception: every member sees the list (the subscription
 * and alert pickers offer those channels), only admins get the controls.
 *
 * The metadata editor sits in a WIDER column of its own: it is a two-pane grid
 * (tables ▸ columns) that would be unusable squeezed into the 3xl preferences
 * column. It renders itself away for anyone below admin.
 */
export function SettingsPage() {
  return (
    <>
      <MembersSettingsPage />
      <div className="mx-auto flex w-full max-w-3xl flex-col gap-10 px-6 pb-6">
        <OrganizationPanel />
        <CachePolicyPanel />
        <ChannelsPanel />
        <ModelsAsCodePanel />
        <McpPanel />
        <Suspense fallback={<Skeleton className="h-40 w-full" />}>
          <SsoPanel />
        </Suspense>
        <UsagePanel />
        <QueryPerformancePanel />
      </div>
      <div className="mx-auto flex w-full max-w-6xl flex-col gap-10 px-6 pb-6">
        <Suspense fallback={<Skeleton className="h-64 w-full" />}>
          <MetadataPanel />
        </Suspense>
      </div>
    </>
  );
}
