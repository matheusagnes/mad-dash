import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { useCurrentRole } from '@/features/organizations/queries';
import { MetricPage } from '../MetricPage';

vi.mock('@/features/organizations/queries', async (original) => ({
  ...(await original<object>()),
  useCurrentRole: vi.fn(),
}));
vi.mock('../MetricExplorer', () => ({ MetricExplorer: () => null }));

vi.stubGlobal(
  'ResizeObserver',
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

const metric = {
  dataset: { ulid: '01A', name: 'Vendas' },
  name: 'revenue',
  label: '<img src=x onerror=alert(1)>',
  description: 'Só pedidos pagos',
  library: false,
  owner: { ulid: '01P', name: 'Ana' },
  verification: null,
  dataSource: null,
  permissions: { canEdit: true },
  dateField: 'sold_at',
  dimensions: [{ name: 'country', label: 'País', type: 'string' }],
  metric: {
    name: 'revenue',
    label: 'Receita',
    agg: 'sum',
    field: 'total',
    filter: [{ field: 'country', op: '=', value: 'BR' }],
  },
  fields: [
    { name: 'country', label: 'País', type: 'string' },
    { name: 'total', label: 'Total', type: 'number' },
    { name: 'sold_at', label: 'Data da venda', type: 'date' },
  ],
  chosen: { owner: true, dateField: false, dimensions: false },
};

const asked = vi.fn();
function open(over: object = {}) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      asked(init?.method ?? 'GET', String(url), init?.body && JSON.parse(init.body as string));
      return Promise.resolve(
        new Response(JSON.stringify({ data: { ...metric, ...over } }), {
          headers: { 'Content-Type': 'application/json' },
        }),
      );
    }),
  );
  return render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter initialEntries={['/metrics/01A/revenue']}>
        <Routes>
          <Route path="/metrics/:dataset/:metric" element={<MetricPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  asked.mockClear();
  vi.mocked(useCurrentRole).mockReturnValue({
    role: 'admin',
    isAdmin: true,
    can: () => true,
    isPending: false,
  });
});

it('says what the number is, and a name is never HTML', async () => {
  const { container } = open();
  expect(await screen.findByRole('heading', { level: 1 })).toHaveTextContent(metric.label);
  expect(container.querySelector('img')).toBeNull();
  expect(screen.getByText('Só pedidos pagos')).toBeVisible();
  expect(screen.getByText(/Total/)).toBeVisible();
  expect(screen.getByText(/País.*BR/)).toBeVisible();
});

it('saves the date, the fields and the library', async () => {
  const user = userEvent.setup();
  open();
  await user.click(await screen.findByRole('button', { name: 'Configurar' }));
  await user.selectOptions(screen.getByLabelText('Data'), 'sold_at');
  await user.click(screen.getByRole('checkbox', { name: 'País' }));
  await user.click(screen.getByRole('switch'));
  await user.click(screen.getByRole('button', { name: /Salvar/ }));
  await waitFor(() =>
    expect(asked).toHaveBeenCalledWith('PATCH', expect.stringContaining('/metrics/revenue'), {
      dateField: 'sold_at',
      dimensions: ['country'],
      library: true,
    }),
  );
});

it('has nothing to change for a reader', async () => {
  vi.mocked(useCurrentRole).mockReturnValue({
    role: 'viewer',
    isAdmin: false,
    can: () => false,
    isPending: false,
  });
  open({ permissions: { canEdit: false } });
  expect(await screen.findByText(/Responsável: Ana/)).toBeVisible();
  expect(screen.queryByRole('button', { name: 'Configurar' })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /verificad/i })).not.toBeInTheDocument();
});
