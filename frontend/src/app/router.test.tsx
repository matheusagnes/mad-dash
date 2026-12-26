import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { RouterProvider, type RouteObject } from 'react-router';
import { afterEach, describe, expect, it } from 'vitest';
import en from './i18n/en.json';
import { router } from './router';

const addresses = (routes: RouteObject[]): string[] =>
  routes.flatMap(({ path, children }) => [...(path ? [path] : []), ...addresses(children ?? [])]);

/** The words of an address that are in no English text of the screen. */
const spoken = new Set([
  ...(JSON.stringify(en)
    .toLowerCase()
    .match(/[a-z]+/g) ?? []),
  'callback', // of a sign-in provider, and not for people
]);
const foreign = (path: string) =>
  path
    .split('/')
    .filter((part) => !part.startsWith(':') && part !== '*')
    .flatMap((part) => part.split('-'))
    .filter((word) => word !== '' && !spoken.has(word));

const client = new QueryClient();
const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={client}>{children}</QueryClientProvider>
);

describe('the addresses of the studio', () => {
  afterEach(() => router.navigate('/login'));

  it('are in English, except the ones that emails of before have', () => {
    expect(addresses(router.routes).filter((path) => foreign(path).length > 0)).toEqual([
      '/esqueci-senha',
      '/redefinir-senha',
      '/convite/:token',
    ]);
    for (const path of ['/lixeira', '/clientes', '/linhas-do-tempo', '/relatorios/:ulid']) {
      expect(foreign(path), path).not.toEqual([]);
    }
  });

  it.each([
    ['/esqueci-senha', '/forgot-password', ''],
    ['/redefinir-senha#token=a%2Fb', '/reset-password', '#token=a%2Fb'],
    ['/convite/abc', '/invitations/abc', ''],
  ])('lead %s to where it is now', async (before, pathname, hash) => {
    render(<RouterProvider router={router} />, { wrapper });
    await act(() => router.navigate(before));
    await waitFor(() => expect(router.state.location).toMatchObject({ pathname, hash }));
    // It read the secret, and took it out of the address bar.
    if (hash) expect(await screen.findByLabelText(/^(Nova senha|New password)$/)).toBeVisible();
  });
});
