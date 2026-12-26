import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import { I18nextProvider } from 'react-i18next';
import { PublicApi, PublicApiError } from '../api';
import { publicI18n } from '../i18n';
import { bindApi, usePublicStore } from '../store';
import { PublicPdfButton } from './PublicPdfButton';

const download = vi.hoisted(() => vi.fn());
vi.mock('@/lib/download', () => ({ downloadBlob: download }));

const asked = { ulid: 'f1', status: 'waiting', rows: 0, total: null, error: null };
const api = { askPdf: vi.fn(), findPdf: vi.fn(), pdf: vi.fn() };

beforeAll(async () => {
  await publicI18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  vi.resetAllMocks();
  bindApi(api as unknown as PublicApi);
  usePublicStore.setState({
    dashboard: { name: 'Vendas', version: 1, layout: [], filters: [], widgets: [] },
    filterValues: { region: 'sul' },
  });
});
const show = () =>
  render(
    <I18nextProvider i18n={publicI18n}>
      <PublicPdfButton />
    </I18nextProvider>,
  );

it('gives the visitor the dashboard with their filters', async () => {
  api.askPdf.mockResolvedValue(asked);
  api.findPdf.mockResolvedValue({ ...asked, status: 'ready' });
  api.pdf.mockResolvedValue(new Blob(['%PDF']));
  show();
  await userEvent.click(screen.getByRole('button', { name: 'Exportar PDF' }));
  expect(await screen.findByText('PDF na fila…')).toBeVisible();
  await waitFor(() => expect(download).toHaveBeenCalled(), { timeout: 3_000 });
  expect(api.askPdf).toHaveBeenCalledWith({ region: 'sul' }, 'pt-BR');
  expect(download.mock.lastCall![1]).toMatch(/^Vendas-.*\.pdf$/);
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

it('can be stopped, and says what went wrong', async () => {
  api.askPdf.mockResolvedValue({ ...asked, status: 'running', rows: 1, total: 4 });
  show();
  await userEvent.click(screen.getByRole('button', { name: 'Exportar PDF' }));
  expect(await screen.findByText('Gerando PDF… 1 de 4 cartões')).toBeVisible();
  await userEvent.click(screen.getByRole('button', { name: 'Cancelar' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Exportação cancelada.');

  api.askPdf.mockRejectedValue(new PublicApiError(429, 'export.too_many', 'Wait'));
  await userEvent.click(screen.getByRole('button', { name: 'Exportar PDF' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('muitos pedidos');
  expect(download).not.toHaveBeenCalled();
});
