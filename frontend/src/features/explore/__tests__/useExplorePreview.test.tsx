import { StrictMode, type ReactNode } from 'react';
import { act, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { exploreApi } from '../api';
import { PREVIEW_DEBOUNCE_MS, useExplorePreview } from '../queries';
import type { ExploreQuestion } from '../types';
import type { PreviewResult } from '@/features/widgets/types';

const question: ExploreQuestion = {
  source: { kind: 'dataset', datasetUlid: 'sales', dataSourceUlid: null, table: null },
  viz: 'table',
  steps: [{ id: 'country', kind: 'group', field: 'country' }],
};
const result: PreviewResult = {
  block: {
    type: 'table',
    columns: [{ key: 'country', label: 'Country' }],
    rows: [{ country: 'BR' }],
  },
  columns: [],
  meta: {
    rowCount: 1,
    truncated: false,
    cache: 'miss',
    execMs: 1,
    generatedAt: '2026-09-09T12:00:00Z',
    warnings: [],
  },
};
const wrapper = ({ children }: { children: ReactNode }) => <StrictMode>{children}</StrictMode>;
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

it('runs a real request after StrictMode effect replay and aborts pending work on unmount', async () => {
  vi.useFakeTimers();
  const requests: Array<{ signal: AbortSignal; resolve: (data: PreviewResult) => void }> = [];
  vi.spyOn(exploreApi, 'preview').mockImplementation(
    (_input, signal) => new Promise((resolve) => requests.push({ signal: signal!, resolve })),
  );
  const hook = renderHook(() => useExplorePreview(question), { wrapper });
  await act(() => vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS));
  expect(requests).toHaveLength(1);
  expect(requests[0].signal.aborted).toBe(false);
  await act(async () => requests[0].resolve(result));
  expect(hook.result.current.status).toBe('success');
  expect(hook.result.current.data).toEqual(result);
  act(() => hook.result.current.refresh());
  await act(() => vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS));
  expect(requests).toHaveLength(2);
  hook.unmount();
  expect(requests[1].signal.aborted).toBe(true);
  await act(async () => requests[1].resolve(result));
});

it('ignores a late old response after the question changes', async () => {
  vi.useFakeTimers();
  const requests: Array<{ signal: AbortSignal; resolve: (data: PreviewResult) => void }> = [];
  vi.spyOn(exploreApi, 'preview').mockImplementation(
    (_input, signal) => new Promise((resolve) => requests.push({ signal: signal!, resolve })),
  );
  const hook = renderHook(({ input }) => useExplorePreview(input), {
    initialProps: { input: question },
    wrapper,
  });
  await act(() => vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS));
  hook.rerender({
    input: { ...question, steps: [{ id: 'status', kind: 'group', field: 'status' }] },
  });
  expect(requests[0].signal.aborted).toBe(true);
  await act(() => vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS));
  await act(async () => requests[0].resolve(result));
  expect(hook.result.current.status).toBe('loading');
  expect(hook.result.current.data).toBeNull();
  const fresh = { ...result, meta: { ...result.meta, rowCount: 3 } };
  await act(async () => requests[1].resolve(fresh));
  expect(hook.result.current.data).toEqual(fresh);
});
