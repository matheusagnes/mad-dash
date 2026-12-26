import { act, screen } from '@testing-library/react';
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/dashboards/__tests__/test-utils';
import { useEditorStore } from '@/features/dashboards/editor-store';
import { ApiError } from '@/lib/http';
import { readPlan, tvAddress } from './tv';
import { TvPage } from './TvPage';

const A = '01J0DASHA00000000000000000';
const B = '01J0DASHB00000000000000000';

const api = vi.hoisted(() => ({ get: vi.fn(), render: vi.fn() }));
vi.mock('@/features/dashboards/api', async (load) => {
  const original = await load<typeof import('@/features/dashboards/api')>();
  return { ...original, dashboardsApi: { ...original.dashboardsApi, ...api } };
});
vi.mock('@/features/settings/queries', () => ({
  useCurrentOrganization: () => ({ data: { timezone: 'UTC' } }),
}));
vi.mock('@/features/customers/open-customer', () => ({ useOpenCustomer: () => ({}) }));

const clients: Array<{ getQueryCache: () => { getAll: () => unknown[] } }> = [];
vi.mock('./tv', async (load) => {
  const original = await load<typeof import('./tv')>();
  return {
    ...original,
    tvQueries: (seconds: number) => {
      const client = original.tvQueries(seconds);
      clients.push(client);
      return client;
    },
  };
});

/** By steps: what React draws only comes out at the end of each one. */
async function pass(seconds: number) {
  for (let left = seconds; left > 0; left -= 5) {
    await act(() => vi.advanceTimersByTimeAsync(Math.min(left, 5) * 1000));
  }
}
const drawn = () => document.querySelector('h1')?.textContent;

let isOffline = false;
let reads = 0;

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
  Element.prototype.scrollTo ??= () => undefined;
});
beforeEach(() => {
  vi.useFakeTimers();
  isOffline = false;
  reads = 0;
  clients.length = 0;
  useEditorStore.getState().bindDashboard('other');
  api.get.mockImplementation(async (ulid: string) => {
    if (isOffline) throw new ApiError(0, 'http.network', 'offline');
    return {
      ulid,
      name: ulid === A ? 'Vendas' : 'Estoque',
      filters: [{ key: 'uf', label: 'UF', type: 'text' }],
      layout: {
        tabs:
          ulid === A
            ? [
                { id: 't1', title: 'Mês' },
                { id: 't2', title: 'Ano' },
              ]
            : [],
        items: [{ widget: `w${ulid}`, x: 0, y: 0, w: 6, h: 4, tabId: 't1' }],
      },
    };
  });
  api.render.mockImplementation(async () => {
    if (isOffline) throw new ApiError(0, 'http.network', 'offline');
    reads += 1;
    return {
      widget: { ulid: 'w', name: 'Total', kind: 'model' },
      block: { type: 'kpis', items: [{ label: 'Total', value: String(reads) }] },
      meta: { rowCount: 1, truncated: false, execMs: 1, cache: 'miss', warnings: [] },
    };
  });
});
afterEach(() => vi.useRealTimers());

const open = (search: string) => renderWithProviders(<TvPage />, { route: `/tv?${search}` });

it('reads a plan of its address, within limits', () => {
  const plan = { dashboards: [A, B], turnS: 30, refreshS: 300 };
  const address = tvAddress(plan, 'dark');
  expect(address).toBe(`/tv?d=${A},${B}&turn=30&refresh=300&theme=dark`);
  expect(readPlan(new URLSearchParams(address.slice(3)))).toEqual(plan);
  const wild = new URLSearchParams(`d=../x&d=${A}&d=${A}&turn=0&refresh=1`);
  expect(readPlan(wild)).toEqual({ dashboards: [A], turnS: 5, refreshS: 30 });
});

it('shows each tab of each dashboard in its turn, with the filters of the address', async () => {
  open(`d=${A},${B}&turn=60&uf=SP`);
  await pass(1);
  expect(drawn()).toBe('Vendas');
  expect(screen.getByText('Mês')).toBeInTheDocument();
  expect(useEditorStore.getState().filterValues).toEqual({ uf: 'SP' });
  await pass(60);
  expect(screen.getByText('Ano')).toBeInTheDocument();
  await pass(61);
  expect(drawn()).toBe('Estoque');
  expect(useEditorStore.getState().filterValues).toEqual({ uf: 'SP' });
  await pass(60);
  expect(drawn()).toBe('Vendas');
});

it('runs for eight hours without growing, and comes back by itself from a network that fell', async () => {
  open(`d=${A},${B}&turn=60&refresh=300`);
  await pass(600);
  const size = () => ({
    clients: clients.length,
    queries: clients.at(-1)?.getQueryCache().getAll().length,
    nodes: document.querySelectorAll('*').length,
    timers: vi.getTimerCount(),
  });
  const before = size();
  await pass(4 * 3600);

  isOffline = true;
  await pass(1200);
  expect(['Vendas', 'Estoque']).toContain(drawn());
  expect(screen.queryByRole('alert')).toBeNull();
  isOffline = false;
  const read = reads;
  await pass(600);
  expect(reads).toBeGreaterThan(read);

  await pass(3.5 * 3600);
  const after = size();
  expect(after.clients).toBe(before.clients);
  expect(after.queries).toBe(before.queries);
  expect(after.timers).toBeLessThanOrEqual(before.timers + 2);
  expect(after.nodes).toBeLessThanOrEqual(before.nodes + 20);
}, 60_000);

it('says so when there is nothing to show', () => {
  open('');
  expect(screen.getByText('Nenhum painel para mostrar')).toBeInTheDocument();
});
