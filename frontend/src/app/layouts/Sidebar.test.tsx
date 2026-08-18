// Below the desktop breakpoint the sidebar is an overlay, and an overlay that
// stays open after you pick a destination hides the very page you asked for.
// These pin the drawer's contract: opens from the store, lists the same
// navigation as the rail, and closes on navigation.
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { useUiStore } from '@/app/ui-store';
import { SidebarDrawer } from './Sidebar';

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

beforeEach(() => {
  useUiStore.setState({ mobileNavOpen: false });
});

describe('SidebarDrawer', () => {
  it('renders nothing while closed', () => {
    renderDrawer();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('opens as a modal dialog carrying the full navigation', () => {
    useUiStore.setState({ mobileNavOpen: true });
    renderDrawer();

    const drawer = screen.getByRole('dialog');
    expect(drawer).toBeInTheDocument();
    for (const label of [
      'Dashboards',
      'Widgets',
      'Modelos',
      'Conexões',
      'Lixeira',
      'Configurações',
    ]) {
      expect(screen.getByRole('link', { name: label })).toBeInTheDocument();
    }
  });

  it('closes when a destination is picked', async () => {
    const user = userEvent.setup();
    useUiStore.setState({ mobileNavOpen: true });
    renderDrawer();

    await user.click(screen.getByRole('link', { name: 'Widgets' }));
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
