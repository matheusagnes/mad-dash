import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router';
import { LLM_PROVIDERS, type LlmAccount, type LlmProvider } from '../api';

// jsdom ships neither of these; Radix ScrollArea/Dialog/cmdk expect both.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;
// cmdk keeps the active item visible; jsdom has no scrollIntoView at all.
Element.prototype.scrollIntoView ??= function scrollIntoView() {};

/** Fresh QueryClient (no retries) + MemoryRouter — the dock reads useLocation. */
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

/** Every provider, as the server lists them, with what changes in some of them. */
export function accountsOf(changes: Partial<Record<LlmProvider, Partial<LlmAccount>>> = {}) {
  return LLM_PROVIDERS.map(
    (provider): LlmAccount => ({
      provider,
      hasKey: false,
      keySuffix: '',
      defaultModel: null,
      smallModel: null,
      place: '',
      updatedAt: null,
      asks:
        provider === 'bedrock'
          ? 'region'
          : provider === 'azure' || provider === 'compatible'
            ? 'address'
            : '',
      keyless: provider === 'compatible',
      listsModels: provider !== 'azure' && provider !== 'bedrock',
      ready: false,
      inUse: false,
      ...changes[provider],
    }),
  );
}

export const openRouter: Partial<LlmAccount> = {
  hasKey: true,
  keySuffix: '9f2c',
  defaultModel: 'minimax/minimax-m2',
  ready: true,
  inUse: true,
};
