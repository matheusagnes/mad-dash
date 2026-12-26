import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router';
import type { Membership, OrganizationRole } from '@/features/organizations/types';
import type { CurrentOrganization } from '../types';

// jsdom ships neither of these; Radix and cmdk expect both.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;
// cmdk keeps the active item visible; jsdom has no scrollIntoView at all.
Element.prototype.scrollIntoView ??= function scrollIntoView() {};

/** Fresh QueryClient (no retries — errors surface immediately) + MemoryRouter. */
export function renderWithProviders(ui: ReactElement, { route = '/' }: { route?: string } = {}) {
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

export function makeOrganization(
  overrides: Partial<CurrentOrganization> = {},
): CurrentOrganization {
  return {
    ulid: '01J0000000000000000000ORG1',
    name: 'Acme BI',
    slug: 'acme-bi',
    planCode: 'pro',
    timezone: 'America/Sao_Paulo',
    locale: null,
    createdAt: '2026-07-01T09:00:00Z',
    ...overrides,
  };
}

/** GET /auth/me shape — the only endpoint that reports the caller's role. */
export function makeMembership(role: OrganizationRole = 'admin'): Membership {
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
