import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/dashboards/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import type { DocumentTemplate } from '../api';
import { fits, newLabels, SHEETS, sheetOf } from '../lib/labels';
import { ExportModal } from './ExportModal';

const server = setupTestServer();
const shelf = '*/api/v1/widgets/w1/documents';
const word: DocumentTemplate = { ulid: 't1', name: 'Proposta', kind: 'word' };
let templates: DocumentTemplate[];
let mayEdit: boolean;

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  templates = [word];
  mayEdit = true;
  server.use(
    http.get('*/api/v1/widgets/w1/closed-reports', () =>
      HttpResponse.json({ data: { reports: [], mayClose: false } }),
    ),
    http.get('*/api/v1/exports', () => HttpResponse.json({ data: [] })),
    http.get(shelf, () =>
      HttpResponse.json({ data: { documents: templates, mayEdit, asPdf: true } }),
    ),
    http.get(`${shelf}/fields`, () => HttpResponse.json({ data: ['Cliente', 'Total'] })),
  );
});
const show = () =>
  renderWithProviders(<ExportModal asked={{ widget: 'w1', params: {} }} onClose={() => {}} />);

it('fills a template, in Word or in PDF', async () => {
  mayEdit = false;
  const sent: unknown[] = [];
  server.use(
    http.post('*/api/v1/widgets/w1/exports', async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ error: { code: 'export.empty', message: '' } }, { status: 422 });
    }),
  );
  const user = userEvent.setup();
  show();
  await user.click(await screen.findByRole('radio', { name: /Proposta/ }));
  expect(screen.queryByRole('group', { name: 'Números' })).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Criar arquivo' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Não há linhas');
  await user.click(screen.getByRole('checkbox', { name: 'Entregar em PDF' }));
  await user.click(screen.getByRole('button', { name: 'Criar arquivo' }));
  await waitFor(() => expect(sent).toHaveLength(2));
  expect(sent).toMatchObject([
    { format: 'docx', document: 't1', raw: false },
    { format: 'pdf', document: 't1' },
  ]);
  // Who only reads has nothing to change.
  expect(screen.queryByRole('region', { name: 'Modelos de documento' })).not.toBeInTheDocument();
});

it('says what is wrong with a file of Word', async () => {
  let name: unknown;
  server.use(
    http.post(shelf, async ({ request }) => {
      name = (await request.formData()).get('name');
      return HttpResponse.json(
        {
          error: {
            code: 'validation.failed',
            message: '',
            details: { reason: 'unknown_places', places: ['Vendedor', 'soma: Frete'] },
          },
        },
        { status: 422 },
      );
    }),
  );
  const user = userEvent.setup();
  show();
  const region = within(await screen.findByRole('region', { name: 'Modelos de documento' }));
  await user.click(region.getByRole('button', { name: 'Novo modelo do Word' }));
  expect(region.getByText('{{cada}} … {{fim}}')).toBeVisible();
  expect(region.getByRole('button', { name: 'Salvar' })).toBeDisabled();
  await user.type(region.getByLabelText('Nome do modelo'), 'Contrato');
  await user.upload(region.getByLabelText('Arquivo do Word (.docx)'), new File(['x'], 'a.docx'));
  await user.click(region.getByRole('button', { name: 'Salvar' }));
  expect(await region.findByRole('alert')).toHaveTextContent('não tem: Vendedor, soma: Frete');
  expect(name).toBe('Contrato');
});

it('writes labels with the fields of the table', async () => {
  let sent: unknown;
  server.use(
    http.post(shelf, async ({ request }) => {
      sent = await request.json();
      templates = [
        word,
        { ulid: 't2', name: 'Prateleira', kind: 'labels', labels: newLabels(['Cliente']) },
      ];
      return HttpResponse.json({ data: templates[1] }, { status: 201 });
    }),
  );
  const user = userEvent.setup();
  show();
  const region = within(await screen.findByRole('region', { name: 'Modelos de documento' }));
  await user.click(region.getByRole('button', { name: 'Novo modelo de etiqueta' }));
  await user.type(await region.findByLabelText('Nome do modelo'), 'Prateleira');
  const lines = region.getByLabelText('O que está escrito');
  expect(lines).toHaveValue('{{Cliente}}\n{{Total}}');
  await user.clear(lines);
  await user.type(lines, 'Para: ');
  await user.click(region.getByRole('button', { name: 'Cliente' }));
  await user.selectOptions(region.getByLabelText('Código'), 'Código de barras');
  await user.selectOptions(region.getByLabelText('Quantas de cada'), 'Total');

  await user.selectOptions(region.getByLabelText('Folha'), 'Outras medidas');
  await user.clear(region.getByLabelText('Colunas'));
  await user.type(region.getByLabelText('Colunas'), '9');
  expect(region.getByRole('alert')).toHaveTextContent('não cabem na folha');
  expect(region.getByRole('button', { name: 'Salvar' })).toBeDisabled();
  await user.selectOptions(region.getByLabelText('Folha'), 'Rolo de 50 × 30 mm');
  await user.click(region.getByRole('button', { name: 'Salvar' }));
  expect(await screen.findByRole('radio', { name: /Prateleira/ })).toBeVisible();
  expect(sent).toMatchObject({
    name: 'Prateleira',
    labels: {
      paper: 'roll',
      lines: ['Para: {{Cliente}}'],
      code: 'barcode',
      of: 'Cliente',
      copies: 'Total',
    },
  });
});

it('deletes a template only after asking', async () => {
  server.use(
    http.delete(`${shelf}/t1`, () => {
      templates = [];
      return new HttpResponse(null, { status: 204 });
    }),
  );
  const user = userEvent.setup();
  show();
  await user.click(await screen.findByRole('button', { name: 'Excluir Proposta' }));
  expect(templates).toHaveLength(1);
  await user.click(await screen.findByRole('button', { name: 'Excluir' }));
  await waitFor(() => expect(screen.queryByText('Proposta')).not.toBeInTheDocument());
});

it('has sheets that fit in their page', () => {
  for (const [name, sheet] of Object.entries(SHEETS)) {
    const labels = { ...newLabels([]), ...sheet };
    expect(fits(labels), name).toBe(true);
    expect(sheetOf(labels)).toBe(name);
  }
});
