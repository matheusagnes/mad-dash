import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/dashboards/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import type { ExportedFile } from '../api';
import { ExportModal } from './ExportModal';

const download = vi.hoisted(() => vi.fn());
vi.mock('@/lib/download', () => ({ downloadBlob: download }));
const server = setupTestServer();

const file: ExportedFile = {
  ulid: 'e1',
  widgetUlid: 'w1',
  dashboardUlid: null,
  name: 'Vendas',
  format: 'csv',
  raw: false,
  status: 'ready',
  rows: 2500,
  total: 2500,
  bytes: 9000,
  truncated: false,
  error: null,
  expiresAt: '2027-01-14T10:00:00Z',
  createdAt: '2027-01-13T10:00:00Z',
};
const asked = {
  widget: 'w1',
  dashUlid: 'd1',
  params: { country: 'BR' },
  reading: { sort: { column: 'total', dir: 'desc' as const } },
};

const shelf = '*/api/v1/widgets/w1/closed-reports';
beforeEach(() => {
  server.use(
    http.get(shelf, () => HttpResponse.json({ data: { reports: [], mayClose: false } })),
    http.get('*/api/v1/widgets/w1/documents', () =>
      HttpResponse.json({ data: { documents: [], mayEdit: false, asPdf: false } }),
    ),
  );
});
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('asks for the table as it is read, follows the file and downloads it', async () => {
  let files: ExportedFile[] = [];
  let sent: unknown;
  server.use(
    http.get('*/api/v1/exports', () => {
      const answer = HttpResponse.json({ data: files });
      files = files.map((one) => ({ ...one, status: 'ready', rows: 2500 }));
      return answer;
    }),
    http.post('*/api/v1/widgets/w1/exports', async ({ request }) => {
      sent = await request.json();
      files = [{ ...file, status: 'running', rows: 500 }];
      return HttpResponse.json({ data: files[0] }, { status: 202 });
    }),
    http.get('*/api/v1/exports/e1/file', () => new HttpResponse('a,b')),
  );
  const user = userEvent.setup();
  renderWithProviders(<ExportModal asked={asked} onClose={() => {}} />);
  expect(await screen.findByText(/Nenhum arquivo ainda/)).toBeVisible();

  await user.click(screen.getByRole('radio', { name: 'CSV' }));
  await user.click(screen.getByRole('radio', { name: /Sem formato/ }));
  await user.click(screen.getByRole('button', { name: 'Criar arquivo' }));
  expect(await screen.findByText('500 de 2.500 linhas')).toBeVisible();
  expect(screen.getByRole('progressbar')).toHaveAttribute('value', '500');
  expect(sent).toEqual({
    format: 'csv',
    raw: true,
    locale: 'pt-BR',
    dash: 'd1',
    params: '{"country":"BR"}',
    reading: '{"sort":{"column":"total","dir":"desc"}}',
  });

  await user.click(
    await screen.findByRole('button', { name: 'Baixar Vendas (CSV)' }, { timeout: 4000 }),
  );
  await waitFor(() =>
    expect(download).toHaveBeenCalledWith(
      expect.anything(),
      expect.stringMatching(/^Vendas-.*\.csv$/),
    ),
  );
});

it('says why a file was not made, and lets one go', async () => {
  let files: ExportedFile[] = [
    { ...file, status: 'failed', error: 'query.timeout' },
    { ...file, ulid: 'e2', name: 'Pedidos', truncated: true },
  ];
  server.use(
    http.get('*/api/v1/exports', () => HttpResponse.json({ data: files })),
    http.delete('*/api/v1/exports/e1', () => {
      files = files.slice(1);
      return new HttpResponse(null, { status: 204 });
    }),
    http.post('*/api/v1/widgets/w1/exports', () =>
      HttpResponse.json({ error: { code: 'export.too_many', message: '' } }, { status: 429 }),
    ),
  );
  const user = userEvent.setup();
  renderWithProviders(<ExportModal asked={asked} onClose={() => {}} />);
  const list = await screen.findByRole('list');
  expect(within(list).getByText(i18n.t('errors:query.timeout'))).toBeVisible();
  expect(within(list).getByText(/mais linhas do que cabe/)).toBeVisible();

  await user.click(screen.getByRole('button', { name: 'Criar arquivo' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('três arquivos');
  await user.click(screen.getByRole('button', { name: 'Excluir Vendas (CSV)' }));
  await waitFor(() => expect(within(list).queryByText(/Vendas/)).not.toBeInTheDocument());
});

it('asks for a PDF without asking how the numbers are, and says when the server cannot make one', async () => {
  let sent: { format?: string; raw?: boolean } = {};
  server.use(
    http.get('*/api/v1/exports', () => HttpResponse.json({ data: [] })),
    http.post('*/api/v1/widgets/w1/exports', async ({ request }) => {
      sent = (await request.json()) as typeof sent;
      return HttpResponse.json({ error: { code: 'export.no_pdf', message: '' } }, { status: 422 });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<ExportModal asked={asked} onClose={() => {}} />);

  await user.click(screen.getByRole('radio', { name: /Sem formato/ }));
  await user.click(screen.getByRole('radio', { name: 'PDF' }));
  expect(screen.queryByRole('group', { name: 'Números' })).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Criar arquivo' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('falta o programa Typst');
  expect(sent).toMatchObject({ format: 'pdf', raw: false });
});

it('closes a file with a name, and deletes a closed one only after asking', async () => {
  let files = [file, { ...file, ulid: 'e2', widgetUlid: 'w2', name: 'De outro widget' }];
  let reports: unknown[] = [];
  let sent: unknown;
  server.use(
    http.get('*/api/v1/exports', () => HttpResponse.json({ data: files })),
    http.get(shelf, () => HttpResponse.json({ data: { reports, mayClose: true } })),
    http.post('*/api/v1/exports/e1/close', async ({ request }) => {
      sent = await request.json();
      files = [];
      reports = [
        {
          ...file,
          name: 'Março',
          filters: ['UF: SP', 'Cliente: contém <b>'],
          closedBy: { ulid: 'u1', name: 'Ana' },
          closedAt: '2027-01-13T12:00:00Z',
        },
      ];
      return HttpResponse.json({ data: reports[0] }, { status: 201 });
    }),
    http.get(`${shelf}/e1/file`, () => new HttpResponse('a,b')),
    http.delete(`${shelf}/e1`, () => {
      reports = [];
      return new HttpResponse(null, { status: 204 });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<ExportModal asked={asked} onClose={() => {}} />);

  await user.click(await screen.findByRole('button', { name: 'Guardar Vendas (CSV) como está' }));
  expect(screen.queryByRole('button', { name: /^Guardar De outro widget/ })).toBeNull();
  const name = screen.getByRole('textbox', { name: 'Nome do relatório fechado' });
  await user.clear(name);
  expect(screen.getByRole('button', { name: 'Guardar' })).toBeDisabled();
  await user.type(name, 'Março');
  await user.click(screen.getByRole('button', { name: 'Guardar' }));

  const closed = within(await screen.findByRole('region', { name: 'Relatórios fechados' }));
  expect(sent).toEqual({ name: 'Março' });
  expect(closed.getByText('2.500 linhas · fechado por Ana em 13/01/2027')).toBeVisible();
  expect(closed.getByText('Só com os filtros: UF: SP · Cliente: contém <b>')).toBeVisible();
  await user.click(closed.getByRole('button', { name: 'Baixar Março (CSV)' }));
  await waitFor(() =>
    expect(download).toHaveBeenLastCalledWith(
      expect.anything(),
      expect.stringMatching(/^Março-.*\.csv$/),
    ),
  );

  await user.click(closed.getByRole('button', { name: 'Excluir Março (CSV)' }));
  expect(reports).toHaveLength(1);
  await user.click(await screen.findByRole('button', { name: 'Excluir' }));
  await waitFor(() =>
    expect(screen.queryByRole('region', { name: 'Relatórios fechados' })).toBeNull(),
  );
});
