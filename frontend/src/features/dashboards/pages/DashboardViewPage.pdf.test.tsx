/**
 * "Exportar PDF" on the dashboard view: what the page hands the (lazily
 * imported) writer, and the three states a user can actually be in — running,
 * cancelled, failed.
 *
 * The PDF module itself is mocked: this suite is about the page's contract
 * with it (sections per tab, tables from the query cache, chart nodes from the
 * DOM, progress, abort), not about PDF bytes — those are covered by
 * src/pdf/*.test.
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import type { Dashboard, WidgetRenderResult } from '../types';
import { dashboardKeys, widgetKeys } from '../queries';
import { renderParamsKey } from '../lib/params';
import { organizationKeys } from '@/features/organizations/queries';
import { makeMembership } from '@/features/settings/__tests__/test-utils';
import { DashboardViewPage } from './DashboardViewPage';

const exportDashboardPdf = vi.fn();

vi.mock('@/pdf/export', () => ({
  exportDashboardPdf: (...args: unknown[]) => exportDashboardPdf(...args),
  formatGeneratedAt: () => '17 de ago. de 2026 14:32 GMT-3',
}));

const askDownload = vi.fn();
vi.mock('@/features/downloads/api', async (original) => ({
  ...(await original<typeof import('@/features/downloads/api')>()),
  askDownload: (...args: unknown[]) => askDownload(...args),
}));

const toasts = { success: vi.fn(), info: vi.fn(), error: vi.fn(), warning: vi.fn() };
vi.mock('@/shared/ui/sonner', () => ({
  toast: {
    success: (...a: unknown[]) => toasts.success(...a),
    info: (...a: unknown[]) => toasts.info(...a),
    error: (...a: unknown[]) => toasts.error(...a),
    warning: (...a: unknown[]) => toasts.warning(...a),
  },
  Toaster: () => null,
}));

// The real canvas drags react-grid-layout in and mounts nothing this suite
// asserts on; the stub keeps the ONE thing the export depends on — a node
// carrying data-widget per cell.
vi.mock('../components/Canvas', () => ({
  Canvas: ({
    doc,
    tabId,
  }: {
    doc: { items: Array<{ widget?: string; tabId?: string }> };
    tabId: string | null;
  }) => (
    <div data-testid="canvas">
      {doc.items
        .filter((item) => item.widget !== undefined && (item.tabId ?? null) === tabId)
        .map((item) => (
          <div key={item.widget} data-widget={item.widget} />
        ))}
    </div>
  ),
}));
vi.mock('../components/FilterBar', () => ({ FilterBar: () => null }));
vi.mock('../components/DrillBreadcrumbs', () => ({ DrillBreadcrumbs: () => null }));

const ULID = '01j0dash00000000000000dash';
const WIDGET_A = '01j0widget000000000000000a';
const WIDGET_B = '01j0widget000000000000000b';

const dashboard: Dashboard = {
  ulid: ULID,
  name: 'Visão executiva',
  slug: 'visao-executiva',
  description: null,
  layout: {
    tabs: [
      { id: 'tab-1', title: 'Receita' },
      { id: 'tab-2', title: 'Custos' },
    ],
    items: [
      { widget: WIDGET_A, x: 0, y: 0, w: 6, h: 4, tabId: 'tab-1' },
      { widget: WIDGET_B, x: 6, y: 0, w: 6, h: 4, tabId: 'tab-2' },
    ],
  },
  filters: [{ key: 'pais', label: 'País', type: 'text', default: 'BR' }],
  publishedAt: '2026-08-16T12:00:00Z',
  publishedVersion: 3,
  draftUpdatedAt: '2026-08-15T12:00:00Z',
  createdAt: '2026-08-01T12:00:00Z',
  updatedAt: '2026-08-15T12:00:00Z',
};

function renderResult(ulid: string, name: string): WidgetRenderResult {
  return {
    widget: { ulid, name, kind: 'sql' },
    block: {
      type: 'table',
      columns: [{ key: 'pais', label: 'País' }],
      rows: [{ pais: 'Brasil' }],
    },
    columns: [],
    meta: {},
  } as unknown as WidgetRenderResult;
}

function renderPage() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity, gcTime: Infinity } },
  });

  client.setQueryData(organizationKeys.membership(), makeMembership('owner'));
  client.setQueryData(dashboardKeys.one(ULID), dashboard);
  // The filter default reaches every widget (auto-bind), so the render keys
  // must be built the same way the page builds them.
  const paramsKey = renderParamsKey({ pais: 'BR' }, { pais: 'BR' });
  client.setQueryData(
    widgetKeys.render(WIDGET_A, paramsKey, ULID),
    renderResult(WIDGET_A, 'Receita por país'),
  );
  client.setQueryData(
    widgetKeys.render(WIDGET_B, paramsKey, ULID),
    renderResult(WIDGET_B, 'Custos'),
  );

  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[`/dashboards/${ULID}`]}>
        <Routes>
          <Route path="/dashboards/:ulid" element={<DashboardViewPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  exportDashboardPdf.mockReset();
  askDownload.mockReset().mockResolvedValue(undefined);
  for (const spy of Object.values(toasts)) spy.mockReset();
});

describe('DashboardViewPage — PDF export', () => {
  it('exports one section per tab, with the loaded tables and the filter values', async () => {
    exportDashboardPdf.mockResolvedValue({ widgets: 2, charts: 1, failed: 0 });
    const user = userEvent.setup();

    renderPage();
    await user.click(await screen.findByRole('button', { name: 'Mais ações' }));
    await user.click(await screen.findByRole('menuitem', { name: /Exportar PDF/i }));

    await waitFor(() => expect(exportDashboardPdf).toHaveBeenCalledTimes(1));

    const options = exportDashboardPdf.mock.calls[0][0] as {
      name: string;
      filename: string;
      filters: Array<{ label: string; value: string }>;
      sections: Array<{
        title: string | null;
        widgets: Array<{ name: string; element: unknown; table: unknown }>;
      }>;
      labels: { page: (a: number, b: number) => string };
    };

    expect(options.name).toBe('Visão executiva');
    expect(options.filename.endsWith('.pdf')).toBe(true);
    expect(options.filters).toEqual([{ label: 'País', value: 'BR' }]);

    expect(options.sections.map((section) => section.title)).toEqual(['Receita', 'Custos']);
    expect(options.sections[0].widgets[0].name).toBe('Receita por país');
    expect(options.sections[0].widgets[0].table).toEqual({
      headers: ['País'],
      rows: [['Brasil']],
    });
    // Only the visible tab has a mounted node to snapshot; the other tab still
    // exports, as a table.
    expect(options.sections[0].widgets[0].element).not.toBeNull();
    expect(options.sections[1].widgets[0].element).toBeNull();

    expect(options.labels.page(2, 5)).toBe('Página 2 de 5');
    expect(toasts.success).toHaveBeenCalled();
  });

  it('shows progress while it runs and can be cancelled', async () => {
    let reportProgress: ((done: number, total: number) => void) | undefined;
    let abortSignal: AbortSignal | undefined;
    let finish: (() => void) | undefined;

    exportDashboardPdf.mockImplementation(
      (options: { onProgress?: (d: number, t: number) => void; signal?: AbortSignal }) => {
        reportProgress = options.onProgress;
        abortSignal = options.signal;
        return new Promise((_resolve, reject) => {
          finish = () => {
            const error = new Error('cancelled');
            error.name = 'PdfExportCancelled';
            reject(error);
          };
        });
      },
    );

    const user = userEvent.setup();
    renderPage();
    await user.click(await screen.findByRole('button', { name: 'Mais ações' }));
    await user.click(await screen.findByRole('menuitem', { name: /Exportar PDF/i }));

    await waitFor(() => expect(exportDashboardPdf).toHaveBeenCalled());
    reportProgress?.(1, 2);

    expect(await screen.findByText('Gerando PDF… 1 de 2')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Cancelar' }));
    expect(abortSignal?.aborted).toBe(true);

    finish?.();

    await waitFor(() => expect(toasts.info).toHaveBeenCalled());
    // Back to the idle affordance — no stuck spinner.
    await user.click(screen.getByRole('button', { name: 'Mais ações' }));
    expect(await screen.findByRole('menuitem', { name: /Exportar PDF/i })).not.toHaveAttribute(
      'aria-disabled',
    );
  });

  it('reports a failure without leaving the page in a running state', async () => {
    exportDashboardPdf.mockRejectedValue(new Error('boom'));
    const user = userEvent.setup();

    renderPage();
    await user.click(await screen.findByRole('button', { name: 'Mais ações' }));
    await user.click(await screen.findByRole('menuitem', { name: /Exportar PDF/i }));

    await waitFor(() => expect(toasts.error).toHaveBeenCalled());
    expect(screen.queryByText(/Gerando PDF/)).not.toBeInTheDocument();
  });

  it('warns when some charts could not be drawn', async () => {
    exportDashboardPdf.mockResolvedValue({ widgets: 2, charts: 1, failed: 1 });
    const user = userEvent.setup();

    renderPage();
    await user.click(await screen.findByRole('button', { name: 'Mais ações' }));
    await user.click(await screen.findByRole('menuitem', { name: /Exportar PDF/i }));

    await waitFor(() => expect(toasts.warning).toHaveBeenCalled());
  });
});
