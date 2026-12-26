import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { useState } from 'react';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import ptBR from '@/app/i18n/pt-BR.json';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { DASH_ULID, layoutItem } from '../__tests__/fixtures';
import { renderWithProviders } from '../__tests__/test-utils';
import { useEditorStore } from '../editor-store';
import { FullscreenWidget } from './FullscreenWidget';
import { WidgetCell } from './WidgetCell';

const exports = vi.hoisted(() => ({ csv: vi.fn(), xlsx: vi.fn() }));
vi.mock('@/shared/export/csv', () => ({ downloadCsv: exports.csv }));
vi.mock('@/shared/export/xlsx', () => ({ downloadXlsx: exports.xlsx }));
const server = setupTestServer();
const reply = {
  data: {
    widget: { ulid: 'w1', name: 'Vendas por país', kind: 'sql' },
    block: {
      type: 'table',
      columns: [
        { key: 'country', label: 'País' },
        { key: 'sales', label: 'Receita' },
      ],
      rows: [{ country: 'BR', sales: 600 }],
    },
    columns: [{ name: 'sales', type: 'number' }],
  },
  meta: { generatedAt: '2026-09-09T10:00:00Z' },
};
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
let asked: unknown[] = [];
const membership = (downloads: boolean) =>
  http.get('*/api/v1/auth/me', () =>
    HttpResponse.json({
      data: { user: {}, organizations: [{ ulid: 'o1', role: 'viewer', current: true, downloads }] },
    }),
  );
beforeEach(() => {
  asked = [];
  useEditorStore.setState({ filterValues: {} });
  exports.csv.mockReset();
  exports.xlsx.mockReset();
  server.use(
    http.get('*/api/v1/widgets/w1/render', () => HttpResponse.json(reply)),
    membership(true),
    http.post('*/api/v1/downloads', async ({ request }) => {
      asked.push(await request.json());
      return new HttpResponse(null, { status: 204 });
    }),
    http.get('*/api/v1/widgets/w1/alerts', () => HttpResponse.json({ data: [] })),
  );
});
function Harness({ canEdit = false }: { canEdit?: boolean }) {
  const [open, setOpen] = useState(false);
  return (
    <main tabIndex={-1}>
      <button onClick={() => setOpen(true)}>Abrir análise</button>
      <button>Outro controle</button>
      {open && (
        <FullscreenWidget
          dashUlid={DASH_ULID}
          dashboardName="Vendas"
          item={layoutItem('w1')}
          filterDefs={[]}
          canEdit={canEdit}
          onClose={() => setOpen(false)}
        />
      )}
    </main>
  );
}
async function open(canEdit = false) {
  const user = userEvent.setup();
  renderWithProviders(<Harness canEdit={canEdit} />);
  const opener = screen.getByRole('button', { name: 'Abrir análise' });
  await user.click(opener);
  const dialog = await screen.findByRole('dialog', { name: 'Vendas por país' });
  await waitFor(() => expect(screen.getByRole('button', { name: 'Atualizar' })).toBeEnabled());
  return { user, opener, dialog };
}

it('contains keyboard focus, navigates named tabs and returns to the invoking control', async () => {
  const { user, opener, dialog } = await open();
  expect(within(dialog).getByRole('button', { name: 'Fechar' })).toHaveFocus();
  const viz = screen.getByRole('tab', { name: 'Visualização' });
  viz.focus();
  await user.keyboard('{ArrowRight}');
  expect(screen.getByRole('tab', { name: 'Dados' })).toHaveAttribute('aria-selected', 'true');
  const table = screen.getByRole('table', { name: 'Dados de Vendas por país' });
  expect(within(table).getByRole('cell', { name: '600' })).toBeVisible();
  const region = screen.getByRole('region', { name: 'Dados de Vendas por país' });
  region.focus();
  await user.tab();
  expect(within(dialog).getByRole('button', { name: 'Atualizar' })).toHaveFocus();
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  expect(opener).toHaveFocus();
});

it('downloads the displayed values and keeps Escape in the actions menu', async () => {
  const { user, dialog } = await open();
  const actions = within(dialog).getByRole('button', { name: 'Mais ações' });
  await user.click(actions);
  expect(screen.queryByRole('menuitem', { name: 'Alertas' })).not.toBeInTheDocument();
  await user.keyboard('{Escape}');
  expect(dialog).toBeVisible();
  expect(actions).toHaveFocus();
  await user.click(actions);
  await user.click(screen.getByRole('menuitem', { name: 'Exportar CSV' }));
  await waitFor(() =>
    expect(exports.csv).toHaveBeenCalledWith(
      expect.stringMatching(/\.csv$/),
      ['País', 'Receita'],
      [['BR', 600]],
    ),
  );
  expect(asked).toEqual([{ format: 'csv', widget: 'w1', dashboard: DASH_ULID }]);
});

it('makes no file that the server refuses, and has no button for who may not', async () => {
  server.use(
    http.post('*/api/v1/downloads', () => {
      asked.push('refused');
      return HttpResponse.json(
        { error: { code: 'download.forbidden', message: 'No.' } },
        { status: 403 },
      );
    }),
  );
  const { user, dialog } = await open();
  const actions = within(dialog).getByRole('button', { name: 'Mais ações' });
  await user.click(actions);
  await user.click(screen.getByRole('menuitem', { name: 'Exportar CSV' }));
  await waitFor(() => expect(asked).toEqual(['refused']));
  expect(exports.csv).not.toHaveBeenCalled();
});

it('has no downloads for who may not', async () => {
  server.use(membership(false));
  const { user, dialog } = await open();
  await user.click(within(dialog).getByRole('button', { name: 'Mais ações' }));
  await waitFor(() =>
    expect(screen.queryByRole('menuitem', { name: 'Exportar CSV' })).not.toBeInTheDocument(),
  );
  expect(screen.queryByRole('menuitem', { name: /Exportar/ })).not.toBeInTheDocument();
});

it('leaves the rows of the other pages to a file of the server', async () => {
  server.use(
    http.get('*/api/v1/widgets/w1/render', () =>
      HttpResponse.json({
        ...reply,
        meta: { ...reply.meta, table: { page: 1, size: 100, more: true, rows: 2500, columns: [] } },
      }),
    ),
    http.get('*/api/v1/exports', () => HttpResponse.json({ data: [] })),
  );
  const { user, dialog } = await open();
  const actions = within(dialog).getByRole('button', { name: 'Mais ações' });
  await user.click(actions);
  expect(screen.queryByRole('menuitem', { name: 'Exportar CSV' })).not.toBeInTheDocument();
  await user.click(screen.getByRole('menuitem', { name: 'Exportar todas as linhas…' }));
  expect(await screen.findByRole('dialog', { name: 'Exportar todas as linhas' })).toBeVisible();
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.getByRole('dialog')).toBe(dialog));
  expect(actions).toHaveFocus();
});

it('closes a nested alert window without closing fullscreen and restores its menu control', async () => {
  const { user, dialog } = await open(true);
  const actions = within(dialog).getByRole('button', { name: 'Mais ações' });
  await user.click(actions);
  await user.click(screen.getByRole('menuitem', { name: 'Alertas' }));
  await waitFor(() => expect(screen.getByRole('dialog')).not.toBe(dialog));
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.getByRole('dialog')).toBe(dialog));
  expect(actions).toHaveFocus();
});

it('withholds a cached Data tab after a failed refresh and recovers in the same tab', async () => {
  const { user } = await open();
  await user.click(screen.getByRole('tab', { name: 'Dados' }));
  expect(screen.getByRole('table')).toHaveTextContent('600');
  server.use(
    http.get('*/api/v1/widgets/w1/render', () =>
      HttpResponse.json(
        { error: { code: 'auth.forbidden', message: 'Acesso removido' } },
        { status: 403 },
      ),
    ),
  );
  await user.click(screen.getByRole('button', { name: 'Atualizar' }));
  expect(await screen.findByRole('alert')).toHaveTextContent(ptBR.errors.auth.forbidden);
  expect(screen.queryByRole('table')).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Mais ações' }));
  expect(screen.getByRole('menuitem', { name: 'Exportar CSV' })).toHaveAttribute(
    'aria-disabled',
    'true',
  );
  await user.click(screen.getByRole('menuitem', { name: 'Exportar CSV' }));
  expect(exports.csv).not.toHaveBeenCalled();
  await user.keyboard('{Escape}');
  server.use(
    http.get('*/api/v1/widgets/w1/render', () =>
      HttpResponse.json({
        ...reply,
        data: {
          ...reply.data,
          block: { ...reply.data.block, rows: [{ country: 'PT', sales: 80 }] },
        },
      }),
    ),
  );
  await user.click(screen.getByRole('button', { name: 'Atualizar' }));
  await waitFor(() => expect(screen.getByRole('table')).toHaveTextContent('80'));
  expect(screen.getByRole('tab', { name: 'Dados' })).toHaveAttribute('aria-selected', 'true');
  expect(screen.queryByText('600')).not.toBeInTheDocument();
});

it('also removes the old chart from the dashboard cell when refreshing fails', async () => {
  const user = userEvent.setup();
  renderWithProviders(
    <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode={false} />,
  );
  expect(await screen.findByRole('table')).toHaveTextContent('600');
  server.use(
    http.get('*/api/v1/widgets/w1/render', () =>
      HttpResponse.json({ error: { code: 'query.failed', message: 'Falhou' } }, { status: 422 }),
    ),
  );
  await user.click(screen.getByRole('button', { name: 'Atualizar' }));
  expect(await screen.findByText(ptBR.errors.query.failed)).toBeVisible();
  expect(screen.queryByRole('table')).not.toBeInTheDocument();
});
