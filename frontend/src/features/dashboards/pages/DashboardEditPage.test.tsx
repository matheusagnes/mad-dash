import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryRouter, Link, RouterProvider } from 'react-router';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { organizationKeys } from '@/features/organizations/queries';
import type { InsideAbility } from '@/features/organizations/types';
import { makeMembership } from '@/features/settings/__tests__/test-utils';
import { dashboardsApi } from '../api';
import { makeDashboard, layoutItem } from '../__tests__/fixtures';
import { useEditorStore } from '../editor-store';
import { dashboardKeys } from '../queries';
import type { Dashboard } from '../types';
import { DashboardEditPage } from './DashboardEditPage';

vi.mock('../components/Canvas', () => ({
  Canvas: ({ onAddText }: { onAddText: () => void }) => (
    <div>
      <button onClick={onAddText}>Change layout</button>
      <Link to="/away">Another page</Link>
    </div>
  ),
}));
vi.mock('../components/PublishBar', () => ({ PublishBar: () => null }));
vi.mock('../components/ViewportPreviewToggle', () => ({
  PREVIEW_WIDTHS: { desktop: null },
  ViewportPreviewToggle: () => null,
}));
vi.mock('../components/AddWidgetModal', () => ({ AddWidgetModal: () => null }));
vi.mock('@/features/lineage/components/LineagePanel', () => ({ LineagePanel: () => null }));
vi.mock('@/features/browse/components/XrayBanner', () => ({ XrayBanner: () => null }));
const update = vi.spyOn(dashboardsApi, 'update');
const dashboard = makeDashboard({ ulid: 'draft', layout: [layoutItem('first')] });

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  useEditorStore.getState().exitEdit();
  update.mockReset();
  update.mockImplementation(async (_ulid, input) => ({
    ...dashboard,
    layout: input.layout ?? dashboard.layout,
  }));
});
function mount(membership = makeMembership('admin')) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity }, mutations: { retry: false } },
  });
  client.setQueryData(dashboardKeys.draft('draft'), dashboard);
  client.setQueryData(organizationKeys.membership(), membership);
  const router = createMemoryRouter(
    [
      { path: '/dashboards/:ulid/edit', element: <DashboardEditPage /> },
      { path: '/dashboards/:ulid', element: <p>Dashboard reader</p> },
      { path: '/away', element: <p>Destination page</p> },
    ],
    { initialEntries: ['/dashboards/draft/edit'] },
  );
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

describe('the editor in the page of another system', () => {
  it('has the dashboard, and nothing of who it goes to', async () => {
    const inside = (can: InsideAbility[]) => {
      const membership = makeMembership('editor');
      membership.organizations = membership.organizations.map((one) => ({ ...one, can }));
      return membership;
    };
    mount(inside(['edit', 'ask']));
    expect(await screen.findByRole('button', { name: 'Adicionar análise' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Nova pergunta' })).toBeInTheDocument();
    for (const name of ['Assinaturas', 'Assistente', /cache/i, /tema/i]) {
      expect(screen.queryByRole('button', { name })).not.toBeInTheDocument();
      expect(screen.queryByRole('combobox', { name })).not.toBeInTheDocument();
    }
  });
});

describe('dashboard editor save recovery', () => {
  it('keeps failed changes open, hides the previous saved time, and retries before Done', async () => {
    const user = userEvent.setup();
    const router = mount();
    await screen.findByText('Rascunho salvo');
    act(() => useEditorStore.getState().markSaved(0));
    await user.click(screen.getByRole('button', { name: 'Change layout' }));
    expect(screen.getByRole('status')).toHaveTextContent('Alterações ainda não salvas');
    expect(screen.queryByText(/^Salvo \d/)).not.toBeInTheDocument();
    update.mockRejectedValueOnce(new Error('offline'));
    await user.click(screen.getByRole('button', { name: 'Concluir' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Não foi possível salvar o rascunho',
    );
    expect(router.state.location.pathname).toBe('/dashboards/draft/edit');
    expect(screen.getByRole('alert')).toHaveFocus();
    expect(useEditorStore.getState().draftLayout).toHaveLength(2);
    await user.click(screen.getByRole('button', { name: 'Tentar salvar novamente' }));
    await waitFor(() => expect(useEditorStore.getState().dirty).toBe(false));
    await user.click(screen.getByRole('button', { name: 'Concluir' }));
    await screen.findByText('Dashboard reader');
    expect(update).toHaveBeenCalledTimes(2);
  });

  it('waits for acknowledgement and freezes authoring controls while finishing', async () => {
    const user = userEvent.setup();
    const router = mount();
    await screen.findByText('Rascunho salvo');
    await user.click(screen.getByRole('button', { name: 'Change layout' }));
    let resolve!: (value: Dashboard) => void;
    update.mockImplementationOnce(
      () =>
        new Promise<Dashboard>((yes) => {
          resolve = yes;
        }),
    );
    await user.click(screen.getByRole('button', { name: 'Concluir' }));
    await waitFor(() => expect(update).toHaveBeenCalledOnce());
    expect(router.state.location.pathname).toBe('/dashboards/draft/edit');
    expect(
      screen.getByRole('button', { name: 'Change layout', hidden: true }).closest('[inert]'),
    ).not.toBeNull();
    await act(async () => resolve({ ...dashboard, layout: useEditorStore.getState().draftDoc() }));
    await screen.findByText('Dashboard reader');
  });

  it('keeps navigation blocked on save failure and proceeds only after a successful retry', async () => {
    const user = userEvent.setup();
    const router = mount();
    await screen.findByText('Rascunho salvo');
    await user.click(screen.getByRole('button', { name: 'Change layout' }));
    await user.click(screen.getByRole('link', { name: 'Another page' }));
    const dialog = await screen.findByRole('alertdialog');
    update.mockRejectedValueOnce(new Error('offline'));
    await user.click(within(dialog).getByRole('button', { name: 'Salvar e sair' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('Não foi possível salvar');
    expect(router.state.location.pathname).toBe('/dashboards/draft/edit');
    await user.click(within(dialog).getByRole('button', { name: 'Salvar e sair' }));
    await screen.findByText('Destination page');
  });

  it('warns on a document unload while changes are unsaved', async () => {
    const user = userEvent.setup();
    mount();
    await screen.findByText('Rascunho salvo');
    const clean = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(clean);
    expect(clean.defaultPrevented).toBe(false);
    await user.click(screen.getByRole('button', { name: 'Change layout' }));
    const dirty = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(dirty);
    expect(dirty.defaultPrevented).toBe(true);
    act(() => useEditorStore.getState().exitEdit());
  });

  it('does not navigate on failed discard and retries the original snapshot', async () => {
    const user = userEvent.setup();
    const router = mount();
    await screen.findByText('Rascunho salvo');
    await user.click(screen.getByRole('button', { name: 'Change layout' }));
    update.mockRejectedValueOnce(new Error('offline'));
    await user.click(screen.getByRole('button', { name: 'Descartar' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Não foi possível confirmar o descarte',
    );
    expect(router.state.location.pathname).toBe('/dashboards/draft/edit');
    expect(screen.getByRole('alert')).toHaveFocus();
    expect(useEditorStore.getState().draftLayout).toHaveLength(2);
    await user.click(screen.getByRole('button', { name: 'Tentar descartar novamente' }));
    await screen.findByText('Dashboard reader');
    expect(update).toHaveBeenLastCalledWith('draft', {
      layout: { tabs: [], items: dashboard.layout },
    });
  });
});
