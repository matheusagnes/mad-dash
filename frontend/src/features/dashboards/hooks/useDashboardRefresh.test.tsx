import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query';
import { act, renderHook, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { expect, it, vi } from 'vitest';
import { widgetKeys } from '../queries';
import { useDashboardRefresh } from './useDashboardRefresh';

it('refetches only current reading results and marks inactive filter variants stale', async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
  const visible = vi.fn().mockResolvedValue('visible');
  const draft = vi.fn().mockResolvedValue('draft');
  const other = vi.fn().mockResolvedValue('other');
  const inactive = widgetKeys.render('a', 'old-filters', 'dashboard');
  client.setQueryData(inactive, 'old result');
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const { result } = renderHook(
    () => {
      useQuery({ queryKey: widgetKeys.render('a', 'current', 'dashboard'), queryFn: visible });
      useQuery({
        queryKey: widgetKeys.render('a', 'current', 'dashboard', 'draft'),
        queryFn: draft,
      });
      useQuery({ queryKey: widgetKeys.render('a', 'current', 'other'), queryFn: other });
      return useDashboardRefresh('dashboard');
    },
    { wrapper },
  );
  await waitFor(() => expect(result.current.refreshing).toBe(false));
  let finish: (value: string) => void = () => {};
  visible.mockImplementationOnce(
    () =>
      new Promise<string>((resolve) => {
        finish = resolve;
      }),
  );
  let refreshing: Promise<void>;
  act(() => {
    refreshing = result.current.refresh();
  });
  await waitFor(() => expect(result.current.refreshing).toBe(true));
  expect(client.getQueryState(inactive)?.isInvalidated).toBe(true);
  expect(visible).toHaveBeenCalledTimes(2);
  expect(draft).toHaveBeenCalledOnce();
  expect(other).toHaveBeenCalledOnce();
  await act(async () => {
    finish('new result');
    await refreshing;
  });
  await waitFor(() => expect(result.current.refreshing).toBe(false));
});
