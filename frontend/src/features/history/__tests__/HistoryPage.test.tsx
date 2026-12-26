import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { makeDataset } from '@/features/datasets/__tests__/fixtures';
import { setupTestServer } from '@/test/msw';
import { ModelHistoryPage } from '../HistoryPage';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const dataset = makeDataset();
const base = `*/api/v1/datasets/${dataset.ulid}`;
const version = (number: number, more: object = {}) => ({
  version: number,
  name: dataset.name,
  description: null,
  changes: [],
  restoredFrom: null,
  createdBy: { ulid: 'u', name: 'Ana' },
  createdAt: '2026-12-01T10:00:00Z',
  current: false,
  ...more,
});

function open(asked: string[], restores: unknown[], breaks = false) {
  server.use(
    http.get(base, () => HttpResponse.json({ data: dataset })),
    http.get(`${base}/versions`, ({ request }) => {
      asked.push(new URL(request.url).searchParams.get('name') ?? '');
      return HttpResponse.json({
        data: [
          version(2, { current: true, changes: [{ section: 'metrics', removed: ['revenue'] }] }),
          version(1),
        ],
        meta: { page: 1, perPage: 25, total: 2 },
      });
    }),
    http.post(`${base}/versions/1/restore`, async ({ request }) => {
      const body = (await request.json()) as { anyway?: boolean };
      restores.push(body);
      if (breaks && !body.anyway) {
        const usedBy = [{ id: 'widget:w', type: 'widget', name: 'Vendas', href: null, meta: {} }];
        const consequences = [
          { kind: 'segment', name: 'active', change: 'changed', usedBy, hidden: 2 },
        ];
        const error = { code: 'version.breaks', message: 'x', details: { consequences } };
        return HttpResponse.json({ error }, { status: 409 });
      }
      return HttpResponse.json({ data: version(3, { restoredFrom: 1, current: true }) });
    }),
  );
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter initialEntries={[`/models/${dataset.ulid}/versions`]}>
        <Routes>
          <Route path="/models/:ulid/versions" element={<ModelHistoryPage />} />
          <Route path="/models/:ulid" element={<p>editor</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

it('says who changed what, follows one metric, and brings only it back', async () => {
  const asked: string[] = [];
  const restores: unknown[] = [];
  open(asked, restores);
  const user = userEvent.setup();
  const [last, first] = await screen
    .findAllByRole('listitem')
    .then(() => ['Versão 2', 'Versão 1'].map((name) => screen.getByText(name).closest('li')!));
  expect(last).toHaveTextContent('Atual');
  expect(last).toHaveTextContent('Ana');
  expect(last).toHaveTextContent('Saiu de métricas:');
  expect(within(last).queryByRole('button', { name: /Voltar/ })).not.toBeInTheDocument();
  expect(first).toHaveTextContent('Criação.');

  await user.click(within(last).getByRole('button', { name: 'revenue' }));
  await user.click(await screen.findByRole('button', { name: 'Voltar à versão 1' }));
  expect(asked).toEqual(['', 'revenue']);
  await user.click(screen.getByRole('button', { name: 'Voltar' }));
  expect(await screen.findByText('editor')).toBeInTheDocument();
  expect(restores).toEqual([{ name: 'revenue' }]);
});

it('shows what going back would break, and only does it when asked again', async () => {
  const restores: unknown[] = [];
  open([], restores, true);
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Voltar à versão 1' }));
  await user.click(screen.getByRole('button', { name: 'Voltar' }));
  expect(await screen.findByText(/Segmento “active”/)).toHaveTextContent('outros números');
  expect(screen.getByText('Vendas')).toBeInTheDocument();
  expect(screen.getByText(/mais 2 que você não pode ver/)).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Voltar mesmo assim' }));
  expect(await screen.findByText('editor')).toBeInTheDocument();
  expect(restores).toEqual([{}, { anyway: true }]);
});
