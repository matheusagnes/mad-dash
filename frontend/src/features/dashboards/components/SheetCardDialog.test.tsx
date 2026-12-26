import { fireEvent, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import type { Sheet } from '../types';
import { SheetCardDialog } from './SheetCardDialog';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

/** A server that says 30 wherever there is a formula. */
function serve() {
  server.use(
    http.post('*/api/v1/sheets/calculate', async ({ request }) => {
      const { sheet } = (await request.json()) as { sheet: Sheet };
      return HttpResponse.json({
        data: {
          type: 'table',
          columns: sheet.columns.map((column, at) => ({ key: 'ABC'[at], ...column })),
          rows: sheet.rows.map((cells) =>
            Object.fromEntries(
              cells.map((cell, at) => [
                'ABC'[at],
                typeof cell === 'string' && cell.startsWith('=') ? 30 : cell,
              ]),
            ),
          ),
        },
      });
    }),
  );
}

it('writes cells, shows the results, and saves both', async () => {
  serve();
  const onSave = vi.fn();
  const user = userEvent.setup();
  renderWithProviders(<SheetCardDialog onSave={onSave} onClose={vi.fn()} />);
  await user.type(screen.getByLabelText('Título'), 'Metas');
  await user.type(screen.getByLabelText('A1'), 'Sul');
  await user.type(screen.getByLabelText('B1'), '1.234,5{Enter}');
  // Enter goes to the cell below, and does not save.
  expect(screen.getByLabelText('B2')).toHaveFocus();
  expect(onSave).not.toHaveBeenCalled();
  expect(screen.getByLabelText('B1')).toHaveValue('1.234,50');
  await user.type(screen.getByLabelText('B2'), '=B1*2');
  await user.selectOptions(screen.getByLabelText('Formato da coluna B'), 'BRL');
  await waitFor(() =>
    expect(screen.getByLabelText('B2, fórmula =B1*2')).toHaveValue('R$\u00a030,00'),
  );
  // Whoever goes in sees the formula again.
  await user.click(screen.getByLabelText('B2, fórmula =B1*2'));
  expect(screen.getByLabelText('B2, fórmula =B1*2')).toHaveValue('=B1*2');

  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  await waitFor(() => expect(onSave).toHaveBeenCalledOnce());
  const { title, sheet, block } = onSave.mock.calls[0][0];
  expect(title).toBe('Metas');
  expect(sheet.rows.slice(0, 2)).toEqual([
    ['Sul', 1234.5, null],
    [null, '=B1*2', null],
  ]);
  expect(sheet.columns[1].format).toEqual({ kind: 'currency', currency: 'BRL' });
  expect(block.rows[1].B).toBe(30);
});

it('takes what was copied from another spreadsheet', async () => {
  serve();
  renderWithProviders(<SheetCardDialog onSave={vi.fn()} onClose={vi.fn()} />);
  fireEvent.paste(screen.getByLabelText('A1'), {
    clipboardData: { getData: () => 'Sul\t10\nNorte\t20' },
  });
  expect(screen.getByLabelText('A2')).toHaveValue('Norte');
  expect(screen.getByLabelText('B2')).toHaveValue('20');
});

it('does not close when the server refuses the sheet', async () => {
  server.use(
    http.post('*/api/v1/sheets/calculate', () =>
      HttpResponse.json({ error: { code: 'validation.failed', message: 'x' } }, { status: 422 }),
    ),
  );
  const onClose = vi.fn();
  renderWithProviders(<SheetCardDialog onSave={vi.fn()} onClose={onClose} />);
  await userEvent.click(screen.getByRole('button', { name: 'Salvar' }));
  expect(await screen.findByRole('alert')).toBeInTheDocument();
  expect(onClose).not.toHaveBeenCalled();
});
