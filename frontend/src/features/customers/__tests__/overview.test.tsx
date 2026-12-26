import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { ApiError, api } from '@/lib/http';
import { keyFor } from '../IndicatorsDialog';
import type { Overview, OverviewTotal } from '../overview';
import { OverviewPage } from '../OverviewPage';

const role = vi.hoisted(() => ({ isAdmin: true }));
vi.mock('@/features/organizations/queries', () => ({ useCurrentRole: () => role }));
vi.mock('@/features/datasets/queries', () => ({
  useReadableDatasets: () => ({
    isSuccess: true,
    data: [
      {
        ulid: 'ads',
        name: 'Anúncios',
        definition: {
          fields: [
            { name: 'day', type: 'date', label: 'Dia' },
            { name: 'account', type: 'string', label: 'Conta' },
          ],
          metrics: [{ name: 'spend', label: 'Gasto' }],
        },
      },
    ],
  }),
}));

const money = { kind: 'currency', currency: 'BRL' } as const;
const nothing = { value: null, previous: null, from: [] };
const overview: Overview = {
  days: 30,
  period: { from: '2027-01-01', to: '2027-01-30' },
  before: { from: '2026-12-02', to: '2026-12-31' },
  indicators: [{ key: 'spend', name: 'Investimento' }],
  rows: [
    {
      ulid: 'k',
      name: 'Kilo',
      cells: {
        spend: { status: 'ok', value: 23, previous: 20, format: money, from: ['Meta', 'Google'] },
      },
    },
    { ulid: 'z', name: 'Zulu', cells: { spend: { status: 'failed', ...nothing } } },
  ],
  team: [{ ulid: 'eva', name: 'Eva' }],
  page: 1,
  pages: 1,
  total: 2,
};
const total: OverviewTotal = {
  status: 'ok',
  amounts: [{ value: 23, previous: 20, format: money }],
  customers: 1,
  failed: 1,
};

let page: Overview;
let get: ReturnType<typeof vi.spyOn>;

function open() {
  get = vi.spyOn(api, 'get').mockImplementation(async (address: string) => {
    if (address.includes('/totals')) return { totals: { spend: total } };
    if (address.endsWith('/indicators')) return [];
    return page;
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <OverviewPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeAll(() => i18n.changeLanguage('pt-BR'));
beforeEach(() => {
  vi.restoreAllMocks();
  page = overview;
  role.isAdmin = true;
});

it('never shows a failure as a zero, and says what is missing in the total', async () => {
  open();
  const kilo = await screen.findByRole('row', { name: /Kilo/ });
  expect(kilo).toHaveTextContent(/R\$\s23/);
  expect(kilo).toHaveTextContent('Entraram: Meta, Google');
  expect(kilo).toHaveTextContent('+15%');
  const zulu = screen.getByRole('row', { name: /Zulu/ });
  expect(zulu).toHaveTextContent('Falhou');
  expect(zulu).not.toHaveTextContent('0');
  const sum = screen.getByRole('row', { name: /^Total/ });
  await waitFor(() => expect(sum).toHaveTextContent('falta 1 que não pôde ser lido'));
  expect(sum).toHaveTextContent('de 1 cliente');
});

it('asks for the period and the person that were chosen', async () => {
  const user = userEvent.setup();
  open();
  await user.selectOptions(await screen.findByLabelText('Período'), '7');
  await user.selectOptions(screen.getByLabelText('Equipe'), 'eva');
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith('/api/v1/customers/overview?days=7&member=eva&page=1'),
  );
  expect(get).toHaveBeenCalledWith('/api/v1/customers/overview/totals?days=7&member=eva');
});

it('lets only administrators choose the indicators, and explains a refusal', async () => {
  page = { ...overview, indicators: [], rows: [] };
  const user = userEvent.setup();
  const put = vi
    .spyOn(api, 'put')
    .mockRejectedValue(
      new ApiError(422, 'validation.failed', 'no', {
        'indicators.0.readings.0.by': ['customers_mixed'],
      }),
    );
  open();
  await user.click(await screen.findByRole('button', { name: 'Escolher indicadores' }));
  const dialog = await screen.findByRole('dialog');
  await user.type(await within(dialog).findByLabelText('Nome'), 'Investimento total');
  await user.selectOptions(within(dialog).getByLabelText('Modelo'), 'ads');
  await user.selectOptions(within(dialog).getByLabelText('Métrica'), 'spend');
  await user.click(within(dialog).getByRole('button', { name: 'Salvar' }));
  expect(put).toHaveBeenCalledWith('/api/v1/customers/overview/indicators', {
    indicators: [
      {
        key: 'investimento_total',
        name: 'Investimento total',
        readings: [{ dataset: 'ads', metric: 'spend', field: 'day', by: undefined }],
      },
    ],
  });
  expect(await within(dialog).findByRole('alert')).toHaveTextContent(
    'Este modelo tem linhas de vários clientes',
  );
});

it('tells the team that there is nothing chosen yet', async () => {
  page = { ...overview, indicators: [], rows: [] };
  role.isAdmin = false;
  open();
  expect(await screen.findByText(/ainda não escolheu os indicadores/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Escolher indicadores' })).toBeNull();
});

it('gives each indicator a name of its own', () => {
  expect(keyFor('Retorno (ROAS) 2', [])).toBe('retorno_roas_2');
  expect(keyFor('Ação', ['acao'])).toBe('acao_2');
  expect(keyFor('123', [])).toBe('indicator');
});
