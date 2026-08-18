import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router';

// jsdom ships neither of these; Radix expects both.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;
Element.prototype.scrollIntoView ??= function scrollIntoView() {};
// Radix Select measures its trigger before opening; jsdom has no layout.
Element.prototype.hasPointerCapture ??= function hasPointerCapture() {
  return false;
};
Element.prototype.setPointerCapture ??= function setPointerCapture() {};
Element.prototype.releasePointerCapture ??= function releasePointerCapture() {};

/** Fresh QueryClient (no retries — errors surface immediately) + MemoryRouter. */
export function renderWithProviders(ui: ReactElement, { route = '/settings' } = {}) {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });

  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[route]}>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
}

/** GET /auth/me — the only endpoint that reports the caller's role. */
export function makeMembership(role: 'admin' | 'viewer' = 'admin') {
  return {
    user: { ulid: '01J0000000000000000000USR1', name: 'Ana', email: 'ana@example.com' },
    organizations: [
      {
        ulid: '01J0000000000000000000ORG1',
        name: 'Acme BI',
        slug: 'acme-bi',
        planCode: 'pro',
        createdAt: '2026-07-01T09:00:00Z',
        role,
        current: true,
      },
    ],
  };
}
