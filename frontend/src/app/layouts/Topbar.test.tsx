/**
 * Topbar language switcher (jsdom).
 *
 * The dropdown is generated from SUPPORTED_LOCALES, so the assertion that
 * matters is that EVERY shipped locale reaches it with a real label — a fourth
 * language added to the bundle without a `common:language.*` entry would show
 * a raw key here, and check-i18n.mjs (key parity only) would not catch it.
 * Picking Spanish must move both halves of the preference: the persisted
 * ui-store value and the live i18next instance the whole studio reads.
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import i18n, { SUPPORTED_LOCALES } from '@/app/i18n';
import { useUiStore } from '@/app/ui-store';
import { organizationKeys } from '@/features/organizations/queries';
import type { OrganizationRole } from '@/features/organizations/types';
import { useSessionStore } from '@/features/auth/session-store';
import { membership } from '@/test/membership';
import { setupTestServer } from '@/test/msw';
import { Topbar } from './Topbar';

const server = setupTestServer();

// jsdom gaps the Topbar's Radix menus and the mounted cmdk palette rely on.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;
Element.prototype.scrollIntoView ??= function scrollIntoView() {};
Element.prototype.hasPointerCapture ??= function hasPointerCapture() {
  return false;
};

function renderTopbar(role: OrganizationRole = 'editor') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  queryClient.setQueryData(organizationKeys.membership(), membership(role));

  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/dashboards']}>
        <Topbar />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

async function resetLocale() {
  useUiStore.setState({ locale: 'pt-BR' });
  await i18n.changeLanguage('pt-BR');
}

beforeEach(async () => {
  window.localStorage.clear();
  await resetLocale();
});

afterEach(resetLocale);

describe('Topbar — language switcher', () => {
  it('keeps help available to readers without assistant or setup authoring actions', async () => {
    renderTopbar('viewer');
    expect(screen.queryByRole('button', { name: 'Assistente de IA' })).not.toBeInTheDocument();
    await userEvent.setup().click(screen.getByRole('button', { name: 'Ajuda' }));
    expect(screen.queryByRole('menuitem', { name: /Primeiros passos/ })).not.toBeInTheDocument();
    expect(screen.getByRole('menuitem', { name: /Atalhos/ })).toBeVisible();
  });
  it('offers every shipped locale, each under its own endonym', async () => {
    const user = userEvent.setup();
    renderTopbar();

    await user.click(screen.getByRole('button', { name: 'Idioma' }));

    const items = await screen.findAllByRole('menuitem');
    expect(items).toHaveLength(SUPPORTED_LOCALES.length);
    expect(items.map((item) => item.textContent)).toEqual([
      'Português (Brasil)',
      'English',
      'Español',
      'Français',
    ]);
  });

  it('switches the studio to Spanish and keeps it in the ui-store', async () => {
    const user = userEvent.setup();
    renderTopbar();

    await user.click(screen.getByRole('button', { name: 'Idioma' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Español' }));

    expect(useUiStore.getState().locale).toBe('es');
    expect(i18n.language).toBe('es');
    // The es bundle really resolved — a missing one would fall back to pt-BR
    // ("Escuro") instead of answering in Spanish.
    expect(i18n.t('common:theme.dark')).toBe('Oscuro');
    // …and the chrome re-rendered in it (pt-BR would read "Assistente de IA").
    expect(await screen.findByRole('button', { name: 'Asistente de IA' })).toBeInTheDocument();
  });

  it('tells the server once, which writes emails and names to the person', async () => {
    const sent: unknown[] = [];
    server.use(
      http.put('*/api/v1/me/language', async ({ request }) => {
        sent.push(await request.json());
        return new HttpResponse(null, { status: 204 });
      }),
    );
    useSessionStore.setState({
      user: { ulid: 'U1', name: 'Ana', email: 'ana@example.com', locale: 'pt-BR' },
    });
    const user = userEvent.setup();
    renderTopbar();
    await user.click(screen.getByRole('button', { name: 'Idioma' }));
    await user.click(await screen.findByRole('menuitem', { name: 'English' }));

    await waitFor(() => expect(useSessionStore.getState().user?.locale).toBe('en'));
    expect(sent).toEqual([{ locale: 'en' }]);
    useSessionStore.setState({ user: null });
  });
});
