import { act, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { HttpResponse, http } from 'msw';
import type { ReactNode } from 'react';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { useDashboardFile } from './useDashboardFile';

const download = vi.hoisted(() => vi.fn());
vi.mock('@/lib/download', () => ({ downloadBlob: download }));
const toast = vi.hoisted(() => ({ success: vi.fn(), info: vi.fn(), error: vi.fn() }));
vi.mock('@/shared/ui/sonner', () => ({ toast }));
const server = setupTestServer();

const asked = {
  ulid: 'e1',
  name: 'Vendas 2026',
  status: 'running',
  rows: 1,
  total: 3,
  error: null,
};
const show = () =>
  renderHook(() => useDashboardFile('d1'), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>
    ),
  });

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  vi.clearAllMocks();
});

it('asks with the filters and orders of the screen, follows the file and saves it', async () => {
  const sorts = { w1: { column: 'total', dir: 'desc' as const } };
  let sent: unknown;
  server.use(
    http.post('*/api/v1/dashboards/d1/exports', async ({ request }) => {
      sent = await request.json();
      return HttpResponse.json({ data: asked }, { status: 202 });
    }),
    http.get('*/api/v1/exports/e1', () =>
      HttpResponse.json({ data: { ...asked, status: 'ready', rows: 3 } }),
    ),
    http.get('*/api/v1/exports/e1/file', () => new HttpResponse('PK')),
  );
  const { result } = show();
  act(() => void result.current.start('xlsx', { filters: { country: 'BR' }, sorts }));
  await waitFor(() =>
    expect(result.current.progress).toEqual({ kind: 'Excel', done: 1, total: 3 }),
  );
  await waitFor(() => expect(download).toHaveBeenCalled(), { timeout: 3_000 });
  expect(download.mock.lastCall![1]).toMatch(/^Vendas-2026-.*\.xlsx$/);
  expect(sent).toEqual({ format: 'xlsx', filters: { country: 'BR' }, sorts, locale: 'pt-BR' });
  await waitFor(() => expect(result.current.progress).toBeNull());
  expect(toast.success).toHaveBeenCalledWith('Excel gerado.');
});

it('throws the file away when the person cancels, and keeps it when they leave', async () => {
  const deleted = vi.fn();
  server.use(
    http.post('*/api/v1/dashboards/d1/exports', () =>
      HttpResponse.json({ data: asked }, { status: 202 }),
    ),
    http.delete('*/api/v1/exports/e1', () => {
      deleted();
      return new HttpResponse(null, { status: 204 });
    }),
  );
  const { result, unmount } = show();
  act(() => void result.current.start('pdf', { filters: {}, sorts: {} }));
  await waitFor(() => expect(result.current.progress?.total).toBe(3));
  act(() => result.current.cancel());
  await waitFor(() => expect(toast.info).toHaveBeenCalledWith('Exportação cancelada.'));
  expect(deleted).toHaveBeenCalledOnce();

  act(() => void result.current.start('pdf', { filters: {}, sorts: {} }));
  await waitFor(() => expect(result.current.progress?.total).toBe(3));
  unmount();
  await new Promise((resolve) => setTimeout(resolve, 20));
  expect(deleted).toHaveBeenCalledOnce();
  expect(toast.error).not.toHaveBeenCalled();
});

it('says why there is no file', async () => {
  server.use(
    http.post('*/api/v1/dashboards/d1/exports', () =>
      HttpResponse.json({ data: { ...asked, status: 'failed', error: 'export.too_large' } }),
    ),
  );
  const { result } = show();
  await act(() => result.current.start('pdf', { filters: {}, sorts: {} }));
  expect(toast.error).toHaveBeenCalledWith(expect.stringContaining('grande demais'));
  server.use(
    http.post('*/api/v1/dashboards/d1/exports', () =>
      HttpResponse.json({ error: { code: 'made.up', message: 'x' } }, { status: 500 }),
    ),
  );
  await act(() => result.current.start('pdf', { filters: {}, sorts: {} }));
  expect(toast.error).toHaveBeenLastCalledWith('Não foi possível gerar o PDF.');
});
