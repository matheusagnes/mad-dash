import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import type { ReactElement } from 'react';
import { MemoryRouter, Route, Routes } from 'react-router';
import type { Invitation, InvitationPreview } from '../types';

// jsdom has no ResizeObserver; Radix (Select, Dialog) expects one.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;

/** Radix Select measures with APIs jsdom does not implement. */
globalThis.Element.prototype.scrollIntoView ??= () => {};
globalThis.Element.prototype.hasPointerCapture ??= () => false;
globalThis.Element.prototype.releasePointerCapture ??= () => {};
globalThis.Element.prototype.setPointerCapture ??= () => {};

/**
 * Fresh QueryClient (no retries) + MemoryRouter. `path` lets a suite mount a
 * page that reads useParams — the accept page is addressed by token.
 */
export function renderWithProviders(
  ui: ReactElement,
  { route = '/', path }: { route?: string; path?: string } = {},
) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });

  return {
    queryClient,
    ...render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={[route]}>
          {path ? (
            <Routes>
              <Route path={path} element={ui} />
            </Routes>
          ) : (
            ui
          )}
        </MemoryRouter>
      </QueryClientProvider>,
    ),
  };
}

export const INVITE_TOKEN = 'a'.repeat(64);

export function makeInvitation(overrides: Partial<Invitation> = {}): Invitation {
  return {
    ulid: '01jd000000000000000000inv1',
    email: 'ana@example.com',
    role: 'editor',
    expiresAt: '2026-08-23T10:00:00+00:00',
    acceptedAt: null,
    invitedBy: 'Owner',
    createdAt: '2026-08-16T10:00:00+00:00',
    ...overrides,
  };
}

export function makePreview(overrides: Partial<InvitationPreview> = {}): InvitationPreview {
  return {
    organizationName: 'Acme BI',
    email: 'ana@example.com',
    role: 'editor',
    expired: false,
    alreadyMember: false,
    hasAccount: false,
    ...overrides,
  };
}
