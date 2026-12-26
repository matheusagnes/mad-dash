import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { makeMembership, renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { SettingsPage } from './settings';

vi.mock('@/features/access/components/GroupsPanel', () => ({ GroupsPanel: () => 'Groups panel' }));
vi.mock('@/features/access/components/DataAccessInventoryPanel', () => ({
  DataAccessInventoryPanel: () => 'Data access inventory',
}));
vi.mock('@/features/organization/components/MembersPanel', () => ({
  MembersPanel: () => 'Members panel',
}));
vi.mock('@/features/organization/components/InvitationsPanel', () => ({
  InvitationsPanel: () => 'Invitations panel',
}));
vi.mock('@/features/settings/components/OrganizationPanel', () => ({
  OrganizationPanel: () => 'Organization panel',
}));
vi.mock('@/features/notifications/components/ChannelsPanel', () => ({
  ChannelsPanel: () => 'Delivery panel',
}));
vi.mock('@/features/notifications/components/MailPanel', () => ({ MailPanel: () => 'Mail panel' }));
vi.mock('@/features/content-code/ContentAsCodePanel', () => ({
  ContentAsCodePanel: () => 'Content code panel',
}));
vi.mock('@/features/integrations/EmbedIntegrationPanel', () => ({
  EmbedIntegrationPanel: () => <div>Embed integration panel</div>,
}));
vi.mock('@/features/solutions/SolutionPackagesPanel', () => ({
  SolutionPackagesPanel: () => <div>Solution packages panel</div>,
}));
vi.mock('@/features/api-keys/ApiKeysPanel', () => ({ ApiKeysPanel: () => 'API keys panel' }));
vi.mock('@/features/slack/SlackPanel', () => ({ SlackPanel: () => <p>Slack panel</p> }));
vi.mock('@/features/webhooks/WebhooksPanel', () => ({ WebhooksPanel: () => 'Webhooks panel' }));
vi.mock('@/features/assistant/components/AssistantPanel', () => ({
  AssistantPanel: () => 'Assistant panel',
}));
vi.mock('@/features/mcp/components/McpPanel', () => ({ McpPanel: () => 'MCP panel' }));
vi.mock('@/features/settings/components/sso/SsoPanel', () => ({ SsoPanel: () => 'SSO panel' }));
vi.mock('@/features/settings/components/CachePolicyPanel', () => ({
  CachePolicyPanel: () => 'Cache panel',
}));
vi.mock('@/features/usage/components/UsagePanel', () => ({ UsagePanel: () => 'Usage panel' }));
vi.mock('@/features/query-history/components/QueryPerformancePanel', () => ({
  QueryPerformancePanel: () => 'Performance panel',
}));
vi.mock('@/features/metadata/components/MetadataPanel', () => ({
  MetadataPanel: () => 'Metadata panel',
}));

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('addressable settings', () => {
  it('opens the data access inventory for administrators and guards editor deep links', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('admin') })),
    );
    const view = renderWithProviders(<SettingsPage />, { route: '/settings/data-access' });
    expect(await screen.findByText('Data access inventory')).toBeInTheDocument();
    expect(screen.queryByText(/Members panel/)).not.toBeInTheDocument();
    view.unmount();
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('editor') })),
    );
    renderWithProviders(<SettingsPage />, { route: '/settings/data-access' });
    expect(await screen.findByText('Seção indisponível')).toBeInTheDocument();
    expect(screen.queryByText('Data access inventory')).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Acesso aos dados' })).not.toBeInTheDocument();
  });
  it('opens the requested admin section and navigates without mounting unrelated panels', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('admin') })),
    );
    renderWithProviders(<SettingsPage />, { route: '/settings/cache' });
    expect(await screen.findByText(/Cache panel/)).toBeInTheDocument();
    expect(screen.queryByText(/Members panel/)).not.toBeInTheDocument();
    await userEvent.setup().click(screen.getByRole('link', { name: 'Equipe' }));
    expect(await screen.findByText(/Members panel/)).toBeInTheDocument();
    expect(screen.queryByText(/Cache panel/)).not.toBeInTheDocument();
  });

  it('does not mount an admin section reached through a viewer deep link', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('viewer') })),
    );
    renderWithProviders(<SettingsPage />, { route: '/settings/team' });
    expect(await screen.findByText('Seção indisponível')).toBeInTheDocument();
    expect(screen.queryByText(/Members panel/)).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Equipe' })).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Preferências' })).toBeInTheDocument();
  });

  it('keeps the integrations of administrators, and the files of everything, from an editor', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('editor') })),
    );
    renderWithProviders(<SettingsPage />, { route: '/settings/packages' });
    expect(await screen.findByText('Solution packages panel')).toBeInTheDocument();
    const menu = screen.getByRole('navigation', { name: 'Seções de configurações' });
    expect(
      within(menu)
        .getAllByRole('link')
        .map((link) => link.textContent),
    ).toEqual([
      'Conta e acesso',
      'Preferências',
      'Canais de entrega',
      'Incorporar no seu produto',
      'Pacotes de solução',
    ]);
  });

  it.each([
    ['/settings/integrations', 'Embed integration panel'],
    ['/settings/integrations#api-keys', 'API keys panel'],
    ['/settings/operations', 'Cache panel'],
    ['/settings/team#access-groups', 'Groups panel'],
    ['/settings/', 'Members panel'],
  ])('leads the old address %s to the page that has it now', async (route, panel) => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('owner') })),
    );
    renderWithProviders(<SettingsPage />, { route });
    expect(await screen.findByText(new RegExp(panel))).toBeInTheDocument();
  });

  it.each([
    ['/settings/assistant', 'Assistant panel'],
    ['/settings/webhooks', 'Webhooks panel'],
    ['/settings/mcp', 'MCP panel'],
  ])('has a page for %s', async (route, panel) => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('admin') })),
    );
    renderWithProviders(<SettingsPage />, { route });
    expect(await screen.findByText(panel)).toBeInTheDocument();
  });

  it('has the pages in a list to choose from, for a narrow screen', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('admin') })),
    );
    renderWithProviders(<SettingsPage />, { route: '/settings/team' });
    const pages = await screen.findByRole('combobox', { name: 'Seções de configurações' });
    expect(pages).toHaveValue('team');
    await userEvent.setup().selectOptions(pages, 'Login único (SSO)');
    expect(await screen.findByText('SSO panel')).toBeInTheDocument();
  });

  it('opens to an editor only what their groups lend them', async () => {
    const me = makeMembership('editor');
    me.organizations[0]!.abilities = ['monitoring'];
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: me })),
      http.get('*/api/v1/datasources', () =>
        HttpResponse.json({
          data: [
            { ulid: 'ds', name: 'Loja', permissions: { canEdit: true, canManageAccess: true } },
          ],
        }),
      ),
      http.get('*/api/v1/organizations/current/groups', () => HttpResponse.json({ data: [] })),
    );
    renderWithProviders(<SettingsPage />, { route: '/settings/usage' });
    expect(await screen.findByText(/Usage panel/)).toBeInTheDocument();
    expect(await screen.findByRole('link', { name: 'Metadados' })).toBeInTheDocument();
    for (const name of [
      'Equipe',
      'Grupos de acesso',
      'Aparência',
      'Segurança',
      'Auditoria',
      'Cache',
    ])
      expect(screen.queryByRole('link', { name })).not.toBeInTheDocument();
  });

  it('shows the groups, and no more of the team, to whoever takes care of one', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('editor') })),
      http.get('*/api/v1/datasources', () => HttpResponse.json({ data: [] })),
      http.get('*/api/v1/organizations/current/groups', () =>
        HttpResponse.json({
          data: [{ ulid: 'g', name: 'Vendas', description: null, members: [] }],
        }),
      ),
    );
    renderWithProviders(<SettingsPage />, { route: '/settings/groups' });
    expect(await screen.findByText(/Groups panel/)).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Equipe' })).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Metadados' })).not.toBeInTheDocument();
  });

  it('has the referrals only where the installation has them', async () => {
    const options = (referrals: boolean) =>
      http.get('*/api/v1/auth/sso-config', () =>
        HttpResponse.json({ data: { enabled: false, label: '', saml: [], referrals } }),
      );
    const admin = http.get('*/api/v1/auth/me', () =>
      HttpResponse.json({ data: makeMembership('admin') }),
    );
    server.use(admin, options(false));
    const { unmount } = renderWithProviders(<SettingsPage />, { route: '/settings/team' });
    expect(await screen.findByRole('link', { name: 'Equipe' })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Indicações' })).toBeNull();
    unmount();
    server.use(options(true));
    renderWithProviders(<SettingsPage />, { route: '/settings/team' });
    expect(await screen.findByRole('link', { name: 'Indicações' })).toBeInTheDocument();
  });
});
