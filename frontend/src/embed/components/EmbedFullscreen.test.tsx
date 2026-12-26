import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { I18nextProvider } from 'react-i18next';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { embedI18n } from '../i18n';
import { EmbedApi, EmbedApiError } from '../api';
import { bindApi, useEmbedStore, type CellState } from '../store';
import { PublicFullscreen } from '@/public-page/components/PublicFullscreen';
import { usePublicStore } from '@/public-page/store';
import { publicI18n } from '@/public-page/i18n';
import type { EmbedDashboard } from '../types';
import { EmbedFullscreen } from './EmbedFullscreen';

const files = vi.hoisted(() => ({ csv: vi.fn(), xlsx: vi.fn() }));
vi.mock('@/shared/export/csv', () => ({ downloadCsv: files.csv }));
vi.mock('@/shared/export/xlsx', () => ({ downloadXlsx: files.xlsx }));
const block = {
  type: 'table' as const,
  columns: [
    { key: 'country', label: 'Country' },
    { key: 'revenue', label: 'Revenue' },
  ],
  rows: [{ country: 'BR', revenue: 600 }],
};
const ready = { status: 'ready' as const, name: 'Sales', paramsKey: '', block };

beforeEach(() => {
  files.csv.mockReset();
  files.xlsx.mockReset();
});

for (const channel of ['embed', 'public'] as const) {
  describe(`${channel} fullscreen`, () => {
    const store = channel === 'embed' ? useEmbedStore : usePublicStore;
    const i18n = channel === 'embed' ? embedI18n : publicI18n;
    const Reader = channel === 'embed' ? EmbedFullscreen : PublicFullscreen;
    const setState = (state: {
      fullscreenId?: string | null;
      cells?: Record<string, CellState>;
    }) => {
      if (channel === 'embed') useEmbedStore.setState(state);
      else usePublicStore.setState(state);
    };
    function Harness() {
      const embedId = useEmbedStore((s) => s.fullscreenId);
      const publicId = usePublicStore((s) => s.fullscreenId);
      const id = channel === 'embed' ? embedId : publicId;
      return (
        <div className="embed-app" tabIndex={-1}>
          <button aria-label="Expand" onClick={() => store.getState().openFullscreen('w1')} />
          <button>Outside</button>
          {id && <Reader widgetUlid={id} />}
        </div>
      );
    }
    async function open() {
      await i18n.changeLanguage('en');
      setState({ fullscreenId: null, cells: { w1: ready } });
      render(
        <I18nextProvider i18n={i18n}>
          <Harness />
        </I18nextProvider>,
      );
      const user = userEvent.setup();
      const opener = screen.getByRole('button', { name: 'Expand' });
      await user.click(opener);
      return { user, opener, dialog: screen.getByRole('dialog', { name: 'Sales' }) };
    }
    it('contains keyboard focus, changes tabs with arrows and restores the opener', async () => {
      const { user, opener, dialog } = await open();
      expect(within(dialog).getByRole('button', { name: 'Close' })).toHaveFocus();
      screen.getByRole('tab', { name: 'Visualization' }).focus();
      await user.keyboard('{ArrowRight}');
      expect(screen.getByRole('tab', { name: 'Data' })).toHaveAttribute('aria-selected', 'true');
      expect(screen.getByRole('table', { name: 'Data for Sales' })).toHaveTextContent('600');
      screen.getByRole('region', { name: 'Data for Sales' }).focus();
      await user.tab();
      expect(screen.getByRole('button', { name: 'Refresh' })).toHaveFocus();
      await user.keyboard('{Escape}');
      await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
      expect(opener).toHaveFocus();
    });
    it('goes back to the button of the same card when the cards were drawn again', async () => {
      const { user, opener } = await open();
      const card = document.createElement('div');
      card.dataset.widget = 'w1';
      card.innerHTML =
        '<button aria-label="Refresh"></button><button aria-label="Expand"></button>';
      opener.after(card);
      opener.remove();
      await user.keyboard('{Escape}');
      await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
      expect(within(card).getByRole('button', { name: 'Expand' })).toHaveFocus();
    });
    it('withholds failed data, then restores the selected tab after a successful refresh', async () => {
      const { user } = await open();
      await user.click(screen.getByRole('tab', { name: 'Data' }));
      act(() => setState({ cells: { w1: { ...ready, status: 'error', error: 'query.failed' } } }));
      expect(screen.getByRole('alert')).toHaveTextContent(/^Could not draw the analysis\.$/);
      expect(screen.queryByRole('table')).not.toBeInTheDocument();
      if (channel === 'embed') {
        await user.click(screen.getByRole('button', { name: 'Downloads' }));
        expect(screen.getByRole('menuitem', { name: 'Export CSV' })).toHaveAttribute(
          'aria-disabled',
          'true',
        );
        await user.keyboard('{Escape}');
      }
      act(() =>
        setState({
          cells: { w1: { ...ready, block: { ...block, rows: [{ country: 'PT', revenue: 80 }] } } },
        }),
      );
      expect(screen.getByRole('tab', { name: 'Data' })).toHaveAttribute('aria-selected', 'true');
      expect(screen.getByRole('table')).toHaveTextContent('80');
      expect(screen.queryByText('600')).not.toBeInTheDocument();
    });
    it('says what to do about a failure that has a text of its own', async () => {
      await open();
      act(() =>
        setState({ cells: { w1: { ...ready, status: 'error', error: 'rate_limit.exceeded' } } }),
      );
      expect(screen.getByRole('alert')).toHaveTextContent('Too many requests in a row.');
    });
    it('keeps each channel’s download boundary and announces loading', async () => {
      const { user, dialog } = await open();
      if (channel === 'public') {
        expect(screen.queryByRole('button', { name: 'Downloads' })).not.toBeInTheDocument();
      } else {
        await user.click(screen.getByRole('button', { name: 'Downloads' }));
        await user.click(screen.getByRole('menuitem', { name: 'Export CSV' }));
        expect(files.csv).toHaveBeenCalledWith(
          expect.stringMatching(/^Sales-.*\.csv$/),
          ['Country', 'Revenue'],
          [['BR', 600]],
        );
      }
      act(() => setState({ cells: { w1: { ...ready, status: 'loading' } } }));
      expect(screen.getByRole('status')).toHaveTextContent('Refreshing result');
      expect(screen.getByRole('button', { name: 'Refresh' })).toBeDisabled();
      if (channel === 'embed') {
        await user.click(screen.getByRole('button', { name: 'Downloads' }));
        expect(screen.getByRole('menuitem', { name: 'Export XLSX' })).toHaveAttribute(
          'aria-disabled',
          'true',
        );
        await user.keyboard('{Escape}');
        expect(dialog).toBeVisible();
        expect(screen.getByRole('button', { name: 'Downloads' })).toHaveFocus();
      }
    });
  });
}

describe('files of an embed', () => {
  const api = new EmbedApi('https://api.test/api/embed/v1', () => 'token');
  const ask = vi.spyOn(api, 'download');
  const mount = async (downloads: boolean) => {
    await embedI18n.changeLanguage('en');
    bindApi(api);
    useEmbedStore.setState({
      cells: { w1: ready },
      dashboard: { name: 'Board', downloads } as EmbedDashboard,
    });
    render(
      <I18nextProvider i18n={embedI18n}>
        <EmbedFullscreen widgetUlid="w1" />
      </I18nextProvider>,
    );
  };
  afterEach(() => {
    bindApi(null);
    useEmbedStore.setState({ dashboard: null });
  });

  it('are not made when the server refuses', async () => {
    ask.mockRejectedValueOnce(new EmbedApiError(403, 'download.forbidden', 'No.'));
    await mount(true);
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Downloads' }));
    await user.click(screen.getByRole('menuitem', { name: 'Export CSV' }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(ask).toHaveBeenCalledWith('csv', 'w1');
    expect(files.csv).not.toHaveBeenCalled();
  });

  it('have no button when the token has them off', async () => {
    await mount(false);
    expect(screen.queryByRole('button', { name: 'Downloads' })).not.toBeInTheDocument();
  });
});
