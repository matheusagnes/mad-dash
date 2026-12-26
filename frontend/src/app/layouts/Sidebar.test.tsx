// Below the desktop breakpoint the sidebar is an overlay, and an overlay that
// stays open after you pick a destination hides the very page you asked for.
// These pin the drawer's contract: opens from the store, lists the same
// navigation as the rail, and closes on navigation.
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { useUiStore } from '@/app/ui-store';
import { useCurrentRole } from '@/features/organizations/queries';
import { Sidebar, SidebarDrawer } from './Sidebar';
import { TooltipProvider } from '@/shared/ui/tooltip';

vi.mock('@/features/organizations/queries', () => ({ useCurrentRole: vi.fn() }));

Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
Element.prototype.scrollIntoView ??= () => {};

function renderDrawer() {
  return render(
    <MemoryRouter initialEntries={['/dashboards']}>
      <SidebarDrawer />
    </MemoryRouter>,
  );
}

// jsdom's navigator says en-US; the assertions below read the pt-BR copy the
// product ships by default.
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const as = (role: 'viewer' | 'editor') =>
  vi.mocked(useCurrentRole).mockReturnValue({ role, isAdmin: false, isPending: false });

beforeEach(() => {
  as('editor');
  useUiStore.setState({ mobileNavOpen: false, sidebarCollapsed: false });
});

it('has the lake only for whoever makes content', () => {
  useUiStore.setState({ mobileNavOpen: true });
  const drawer = renderDrawer();
  expect(screen.getByRole('link', { name: 'Lake', hidden: true })).toBeInTheDocument();
  drawer.unmount();

  as('viewer');
  renderDrawer();
  expect(screen.queryByRole('link', { name: 'Lake', hidden: true })).not.toBeInTheDocument();
});

describe('Collapsed sidebar', () => {
  it('makes every grouped destination reachable with the keyboard and restores focus on Escape', async () => {
    const user = userEvent.setup();
    useUiStore.setState({ sidebarCollapsed: true });
    render(
      <MemoryRouter initialEntries={['/models']}>
        <TooltipProvider>
          <Sidebar />
        </TooltipProvider>
      </MemoryRouter>,
    );
    const data = screen.getByRole('button', { name: 'Dados' });
    data.focus();
    await user.keyboard('{Enter}');
    for (const name of ['Modelos', 'Conexões', 'Linhagem']) {
      expect(screen.getByRole('menuitem', { name })).toBeVisible();
    }
    expect(screen.getByRole('menuitem', { name: 'Modelos' })).toHaveAttribute(
      'aria-current',
      'page',
    );
    await user.keyboard('{Escape}');
    expect(data).toHaveFocus();

    await user.click(screen.getByRole('button', { name: 'Mais' }));
    await user.click(screen.getByRole('menuitem', { name: 'Lixeira' }));
    expect(screen.queryByRole('menu')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Mais' }));
    expect(screen.getByRole('menuitem', { name: 'Lixeira' })).toHaveAttribute(
      'aria-current',
      'page',
    );
  });
});

describe('SidebarDrawer', () => {
  it('renders nothing while closed', () => {
    renderDrawer();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('groups data and maintenance tools below the primary destinations', async () => {
    useUiStore.setState({ mobileNavOpen: true });
    renderDrawer();

    const drawer = screen.getByRole('dialog');
    expect(drawer).toBeInTheDocument();
    for (const label of ['Início', 'Dashboards', 'Análises', 'Configurações']) {
      expect(screen.getByRole('link', { name: label })).toBeInTheDocument();
    }
    expect(screen.getByRole('link', { name: 'Conexões' })).not.toBeVisible();
    const user = userEvent.setup();
    await user.click(screen.getByText('Dados', { exact: true }));
    expect(screen.getByRole('link', { name: 'Conexões' })).toBeVisible();
    expect(screen.getByRole('link', { name: 'Modelos' })).toBeInTheDocument();
    await user.click(screen.getByText('Mais', { exact: true }));
    expect(screen.getByRole('link', { name: 'Lixeira' })).toBeVisible();
  });

  it('closes when a destination is picked', async () => {
    const user = userEvent.setup();
    useUiStore.setState({ mobileNavOpen: true });
    renderDrawer();

    await user.click(screen.getByRole('link', { name: 'Análises' }));
    expect(useUiStore.getState().mobileNavOpen).toBe(false);
  });

  it('closes on Escape, like every other overlay in the studio', async () => {
    const user = userEvent.setup();
    useUiStore.setState({ mobileNavOpen: true });
    renderDrawer();

    await user.keyboard('{Escape}');
    expect(useUiStore.getState().mobileNavOpen).toBe(false);
  });
});
