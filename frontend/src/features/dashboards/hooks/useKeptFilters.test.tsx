import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, renderHook } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { dashboardsApi } from '../api';
import { useEditorStore } from '../editor-store';
import type { Dashboard } from '../types';
import { useKeptFilters } from './useKeptFilters';

const keep = vi.spyOn(dashboardsApi, 'keepFilters').mockResolvedValue(null);
const dashboard = {
  ulid: 'd1',
  filters: [
    { key: 'uf', label: 'UF', type: 'text', default: 'SP' },
    { key: 'city', label: 'Cidade', type: 'text' },
  ],
  chosenFilters: { uf: 'RJ' },
} as unknown as Dashboard;
const store = () => useEditorStore.getState();

function open(isLanding = false, asked: Record<string, string> = {}) {
  store().bindDashboard('d1');
  const client = new QueryClient();
  return renderHook(
    () => useKeptFilters(dashboard, { asked, isLanding, owner: 'me.org', failed: 'failed' }),
    {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    },
  );
}

beforeEach(() => {
  vi.useFakeTimers();
  sessionStorage.clear();
  keep.mockClear();
  store().bindDashboard('other');
});
afterEach(() => vi.useRealTimers());

it('opens with the filters of the last visit, and keeps the next ones once', () => {
  open();
  expect(store().filterValues).toEqual({ uf: 'RJ' });
  act(() => void vi.advanceTimersByTime(2000));
  expect(keep).not.toHaveBeenCalled();

  act(() => store().setFilters({ uf: 'MG' }));
  act(() => store().setFilters({ city: 'Uberaba' }));
  act(() => void vi.advanceTimersByTime(2000));
  expect(keep).toHaveBeenCalledOnce();
  expect(keep).toHaveBeenCalledWith('d1', { uf: 'MG', city: 'Uberaba' });
});

it('forgets them when the person goes back to the default', () => {
  open();
  act(() => store().clearFilters());
  act(() => void vi.advanceTimersByTime(2000));
  expect(keep).toHaveBeenCalledWith('d1', {});
});

it('does not take a click on a chart for a choice', () => {
  open();
  act(() => store().pushDrill([{ key: 'city', label: 'Cidade', value: 'Santos' }]));
  act(() => void vi.advanceTimersByTime(2000));
  expect(keep).not.toHaveBeenCalled();
});

it('leaves the filters of a link alone', () => {
  open(true);
  expect(store().filterValues).toEqual({});
});

it('opens as the address asks, and does not take that for a choice', () => {
  open(false, { city: 'Santos' });
  expect(store().filterValues).toEqual({ city: 'Santos' });
  act(() => void vi.advanceTimersByTime(2000));
  expect(keep).not.toHaveBeenCalled();

  act(() => store().setFilters({ uf: 'SP' }));
  act(() => void vi.advanceTimersByTime(2000));
  expect(keep).toHaveBeenCalledWith('d1', { city: 'Santos', uf: 'SP' });
});

it('takes the filters of the session to the next dashboard, before the ones of the last visit', () => {
  const [uf, city] = dashboard.filters;
  dashboard.filters = [{ ...uf, session: true }, city];
  open();
  act(() => store().setFilters({ uf: 'MG', city: 'Uberaba' }));

  store().bindDashboard('other');
  open();
  expect(store().filterValues.uf).toBe('MG');
  dashboard.filters = [uf, city];
});
