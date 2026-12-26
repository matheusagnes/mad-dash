import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it, vi } from 'vitest';
import { I18nextProvider } from 'react-i18next';
import { EmbedApi } from '@/embed/api';
import { embedI18n } from '@/embed/i18n';
import { bindApi as bindEmbed, useEmbedStore } from '@/embed/store';
import { PublicApi } from '@/public-page/api';
import { publicI18n } from '@/public-page/i18n';
import { bindApi, usePublicStore } from '@/public-page/store';
import { PdfButton } from './PdfButton';

const download = vi.hoisted(() => vi.fn());
vi.mock('@/lib/download', () => ({ downloadBlob: download }));

const fetched = vi.fn();
const asked = { ulid: 'f1', status: 'waiting', rows: 0, total: null, error: null };
const says = (data: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(data), { status }));

beforeEach(() => {
  vi.resetAllMocks();
  vi.stubGlobal('fetch', fetched);
  bindApi(new PublicApi('/api/public/v1', 'abc'));
  bindEmbed(new EmbedApi('/api/embed/v1', () => 'secret'));
  usePublicStore.setState({ filterValues: { region: 'sul' } });
  useEmbedStore.setState({ filterValues: { region: 'sul' } });
});

it.each([
  ['a public link', publicI18n, usePublicStore, '/api/public/v1/dashboards/abc'],
  ['an embed', embedI18n, useEmbedStore, '/api/embed/v1'],
] as const)(
  'gives the dashboard with the filters of the visitor of %s',
  async (_, i18n, store, base) => {
    await i18n.changeLanguage('pt-BR');
    const user = userEvent.setup();
    render(
      <I18nextProvider i18n={i18n}>
        <PdfButton name="Vendas" icon={null} make={store.getState().pdf} />
      </I18nextProvider>,
    );
    fetched
      .mockReturnValueOnce(says({ data: asked }, 202))
      .mockReturnValueOnce(says({ data: { ...asked, status: 'ready' } }))
      .mockReturnValueOnce(Promise.resolve(new Response('%PDF')));
    await user.click(screen.getByRole('button', { name: 'Exportar PDF' }));
    expect(await screen.findByText('PDF na fila…')).toBeVisible();
    await waitFor(() => expect(download).toHaveBeenCalled(), { timeout: 3_000 });
    expect(download.mock.lastCall![1]).toMatch(/^Vendas-.*\.pdf$/);
    expect(fetched.mock.calls.map(([url]) => url)).toEqual([
      `${base}/exports`,
      `${base}/exports/f1`,
      `${base}/exports/f1/file`,
    ]);
    expect(JSON.parse(fetched.mock.calls[0][1].body)).toEqual({
      filters: { region: 'sul' },
      sorts: {},
      locale: 'pt-BR',
    });
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();

    fetched.mockReturnValueOnce(says({ data: { ...asked, status: 'running', rows: 1, total: 4 } }));
    await user.click(screen.getByRole('button', { name: 'Exportar PDF' }));
    expect(await screen.findByText('Gerando PDF… 1 de 4 cartões')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Cancelar' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Exportação cancelada.');

    fetched.mockReturnValueOnce(says({ error: { code: 'export.too_many', message: 'Wait' } }, 429));
    await user.click(screen.getByRole('button', { name: 'Exportar PDF' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('muitos pedidos');
    expect(download).toHaveBeenCalledTimes(1);
  },
);
