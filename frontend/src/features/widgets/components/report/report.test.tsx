import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { renderWithProviders } from '@/features/dashboards/__tests__/test-utils';
import { draftSpec, isDirty, useBuilderStore } from '../../builder-store';
import type { ModelWidgetSpec, ReportSettings } from '../../types';
import { ReportPages } from './ReportPages';
import { ReportPanel } from './ReportPanel';

const server = setupTestServer();
const columns = [
  { name: 'region', type: 'string' as const, label: 'Região' },
  { name: 'client', type: 'string' as const, label: 'Cliente' },
];
const store = () => useBuilderStore.getState();
const saved = () =>
  JSON.parse(
    JSON.stringify(draftSpec(store().draft, 'model').display.report ?? null),
  ) as ReportSettings;

function begin(report?: ReportSettings) {
  const spec: ModelWidgetSpec = {
    query: {
      dimensions: [{ field: 'region' }, { field: 'day', bucket: 'month' }, { field: 'client' }],
      metrics: ['revenue'],
      filters: [],
      orderBy: [],
    },
    display: { type: 'table', style: {}, ...(report ? { report } : {}) },
  };
  store().init({ kind: 'model', datasetUlid: 'ds', name: 'Vendas', spec });
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => begin());

it('makes a report of two groups, one inside of the other', async () => {
  const user = userEvent.setup();
  const onStart = vi.fn();
  renderWithProviders(<ReportPanel columns={columns} onStart={onStart} />);
  await user.click(screen.getByText('Páginas do relatório'));
  await user.click(screen.getByRole('switch', { name: 'Montar como relatório' }));
  expect(onStart).toHaveBeenCalled();

  const add = screen.getByRole('button', { name: 'Adicionar grupo' });
  await user.click(add);
  await user.click(add);
  expect(add).toBeDisabled(); // the last field is for the rows
  const first = within(screen.getByRole('group', { name: 'Grupo 1' }));
  expect(first.getByRole('combobox')).toHaveDisplayValue('Região');
  await user.click(first.getByRole('switch', { name: 'Começar cada um em outra página' }));
  const second = within(screen.getByRole('group', { name: 'Grupo 2' }));
  await user.selectOptions(second.getByRole('combobox'), 'Cliente');
  await user.click(second.getByRole('switch', { name: 'Mostrar o total do grupo' }));
  await user.click(screen.getByRole('button', { name: 'Mover Grupo 2 para fora' }));
  await user.selectOptions(screen.getByLabelText('Papel'), 'Carta');
  await user.selectOptions(screen.getByLabelText('Posição da folha'), 'Deitada');
  await user.click(screen.getByRole('switch', { name: 'Rodapé próprio' }));
  await user.clear(screen.getByLabelText('À esquerda'));
  expect(saved()).toEqual({
    groups: [
      { col: 'client', noTotal: true },
      { col: 'region', break: true },
    ],
    paper: 'letter',
    landscape: true,
    footer: { right: '{page} / {pages}' },
  });
  expect(isDirty(store())).toBe(true);

  await user.click(screen.getByRole('switch', { name: 'Montar como relatório' }));
  expect(saved()).toBeNull();
});

it('keeps what was saved, but for a group whose field left the analysis', () => {
  begin({ groups: [{ col: 'region' }, { col: 'day' }], stripes: true });
  expect(isDirty(store())).toBe(false);
  store().removeDimension(store().draft.model.dimensions[0].id);
  expect(saved()).toEqual({ groups: [{ col: 'day' }], stripes: true });
  // A chart has no pages, and the table has them again when it is back.
  store().setDisplayType('bar');
  expect(saved()).toBeNull();
  store().setDisplayType('table');
  expect(saved()).toEqual({ groups: [{ col: 'day' }], stripes: true });
});

it('shows the cover and the first page, and says when the server cannot draw them', async () => {
  begin({ groups: [{ col: 'region' }], cover: {} });
  let sent: Record<string, unknown> = {};
  let fails = false;
  server.use(
    http.post('*/api/v1/widgets/preview/report', async ({ request }) => {
      sent = (await request.json()) as typeof sent;
      return fails
        ? HttpResponse.json({ error: { code: 'export.no_pdf', message: '' } }, { status: 422 })
        : HttpResponse.json({
            data: { pages: ['data:image/png;base64,AA', 'data:image/png;base64,BB'] },
          });
    }),
  );
  renderWithProviders(<ReportPages enabled />);
  expect(await screen.findByRole('img', { name: 'Capa do relatório' })).toBeVisible();
  expect(screen.getByRole('img', { name: 'Primeira página do relatório' })).toBeVisible();
  expect(sent).toMatchObject({ kind: 'model', datasetUlid: 'ds', name: 'Vendas', locale: 'pt-BR' });

  fails = true;
  store().setReport({ groups: [] });
  await waitFor(
    () => expect(screen.getByRole('alert')).toHaveTextContent('falta o programa Typst'),
    {
      timeout: 3000,
    },
  );
});

it('shares a letterhead with other reports', async () => {
  const kept = {
    ulid: 'l1',
    name: 'Diretoria',
    logo: null,
    header: { left: 'Loja' },
    footer: null,
  };
  const sent: unknown[] = [];
  let all = [kept];
  server.use(
    http.get('*/api/v1/letterheads', () => HttpResponse.json({ data: all })),
    http.post('*/api/v1/letterheads', async ({ request }) => {
      sent.push(await request.json());
      const made = { ...kept, ulid: 'l2', name: 'Vendas' };
      all = [...all, made];
      return HttpResponse.json({ data: made }, { status: 201 });
    }),
    http.delete('*/api/v1/letterheads/l2', () => {
      all = [kept];
      return new HttpResponse(null, { status: 204 });
    }),
  );
  begin({ letterhead: 'gone' });
  const user = userEvent.setup({ applyAccept: false });
  renderWithProviders(<ReportPanel columns={columns} onStart={vi.fn()} />);
  await user.click(screen.getByText('Páginas do relatório'));
  const field = screen.getByLabelText('Papel timbrado');
  await waitFor(() => expect(field).toHaveDisplayValue('Foi excluído'));
  await user.selectOptions(field, 'Diretoria');
  expect(saved().letterhead).toBe('l1');

  await user.click(screen.getByRole('button', { name: 'Novo papel timbrado' }));
  const form = within(screen.getByRole('dialog'));
  await user.type(form.getByLabelText('Nome'), 'Vendas');
  const drawing = new File(['<svg/>'], 'logo.svg', { type: 'image/svg+xml' });
  await user.upload(form.getByLabelText('Logo'), drawing);
  expect(form.getByRole('alert')).toHaveTextContent('Use uma imagem PNG ou JPEG');
  await user.upload(
    form.getByLabelText('Logo'),
    new File(['x'], 'logo.png', { type: 'image/png' }),
  );
  await form.findByRole('img', { name: 'Logo' });
  await user.type(form.getAllByLabelText('À direita')[1], 'Interno');
  await user.click(form.getByRole('button', { name: 'Salvar' }));
  await waitFor(() => expect(saved().letterhead).toBe('l2'));
  expect(sent).toEqual([
    {
      name: 'Vendas',
      logo: 'data:image/png;base64,eA==',
      header: null,
      footer: { right: 'Interno' },
    },
  ]);

  await user.click(await screen.findByRole('button', { name: 'Editar papel timbrado' }));
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Excluir' }));
  await waitFor(() => expect(saved().letterhead).toBeUndefined());
});
