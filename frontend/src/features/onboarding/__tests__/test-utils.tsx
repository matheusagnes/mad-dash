import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import type { ReactElement } from 'react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import type { OnboardingSnapshot } from '../types';

// jsdom ships neither; Radix and sonner expect both.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;
Element.prototype.scrollIntoView ??= function scrollIntoView() {};

/** Readout of the current path, so redirects are assertable. */
export function LocationProbe() {
  const location = useLocation();
  return <span data-testid="path">{location.pathname}</span>;
}

export function renderWithProviders(
  ui: ReactElement,
  { route = '/primeiros-passos' }: { route?: string } = {},
) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });

  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[route]}>
        {ui}
        <Routes>
          <Route path="*" element={<LocationProbe />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

/** A fresh workspace: nothing connected, nothing built, prompt pending. */
export function makeSnapshot(over: Partial<OnboardingSnapshot> = {}): OnboardingSnapshot {
  return {
    intent: null,
    steps: { connect: null, dashboard: null, invite: null },
    startedAt: null,
    skippedAt: null,
    completedAt: null,
    sampleDataAt: null,
    done: { connect: false, dashboard: false, invite: false },
    nextStep: 'connect',
    facts: {
      hasDataSource: false,
      hasModel: false,
      hasDashboard: false,
      hasPublishedDashboard: false,
      sampleData: false,
      sampleDashboard: null,
      sampleModel: null,
      memberCount: 1,
    },
    requiredDone: false,
    shouldPrompt: true,
    ...over,
  };
}
