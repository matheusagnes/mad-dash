import { act, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { I18nextProvider } from 'react-i18next';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { HostHooks } from '@/shared/bridge/protocol';
import { EmbedTextCell } from './components/EmbedTextCell';
import { EmbedWidgetCell } from './components/EmbedWidgetCell';
import { embedI18n } from './i18n';
import { useHostLinks } from './lib/host-links';
import { bindApi, bindBridge, useEmbedStore } from './store';

const item = { widget: 'w1', x: 0, y: 0, w: 12, h: 4 };
const link = {
  kind: 'text',
  variant: 'link',
  id: 't1',
  text: '',
  title: 'Help',
  x: 0,
  y: 0,
  w: 4,
  h: 1,
};
const PICTURE = 'data:image/png;base64,iVBORw0KGgo=';
const sent = vi.fn();

function Links() {
  useHostLinks();
  return null;
}

const shown = (can: string[], hooks: HostHooks, rowCount = 1) => {
  useEmbedStore.setState({
    dashboard: { name: 'Sales', layout: [item], widgets: [], filters: [], can },
    filterValues: {},
    hooks,
    cells: {
      w1: {
        status: 'ready',
        name: 'By state',
        paramsKey: '',
        block: {
          type: 'table',
          columns: [
            { key: 'state', label: 'State' },
            { key: 'revenue', label: 'Revenue' },
          ],
          rows: [{ state: 'São Paulo', revenue: 10 }],
          k: [{ '@0': 'SP' }],
        },
        meta: { rowCount, points: { groups: [{}], parts: true, metrics: ['revenue'] } },
      },
    },
  });
  return render(
    <I18nextProvider i18n={embedI18n}>
      <Links />
      <EmbedWidgetCell item={item} />
      <EmbedTextCell item={{ ...link, url: 'https://example.test/help' } as never} />
    </I18nextProvider>,
  );
};

beforeEach(async () => {
  await embedI18n.changeLanguage('en');
  bindApi(null);
  bindBridge(sent);
  sent.mockReset();
});
afterEach(() => useEmbedStore.setState({ hooks: {}, dashboard: null, cells: {} }));

it('tells the page of a click with what the reader sees and what the database has', async () => {
  shown(['hooks'], { clicks: 'only' });
  await userEvent.click(screen.getByText('São Paulo'));
  expect(sent).toHaveBeenCalledWith({
    type: 'embed:click',
    card: { ulid: 'w1', name: 'By state' },
    label: expect.any(String),
    values: ['SP'],
  });
  await userEvent.click(screen.getByText('10'));
  expect(sent).toHaveBeenLastCalledWith(
    expect.objectContaining({ values: ['SP'], metric: 'revenue' }),
  );
});

it('gives the links to the page', async () => {
  shown(['hooks'], { links: true });
  const link = screen.getByRole('link', { name: /Help/ });
  expect(fireEvent.click(link)).toBe(false); // the browser does not open it
  expect(fireEvent.click(link, { metaKey: true })).toBe(true);
  expect(sent).toHaveBeenCalledTimes(1);
  expect(sent).toHaveBeenCalledWith({
    type: 'embed:navigate',
    target: { url: 'https://example.test/help' },
  });
});

it('shows what the page chose for a card without rows, and never HTML', () => {
  const { container } = shown(
    ['hooks'],
    { noData: { image: PICTURE, text: '<b>Nothing yet</b>' } },
    0,
  );
  expect(screen.getByText('<b>Nothing yet</b>')).toBeInTheDocument();
  expect(container.querySelector('.ecell-nodata img')).toHaveAttribute('src', PICTURE);
  expect(screen.queryByText('São Paulo')).not.toBeInTheDocument();
  for (const image of [
    'https://example.test/a.png',
    'data:text/html;base64,AAAA',
    'javascript:1',
  ]) {
    act(() => useEmbedStore.getState().applyHooks({ noData: { image } }));
    expect(container.querySelector('.ecell-nodata img')).toBeNull();
  }
});

it('does nothing of it for a token that was not given it', async () => {
  shown([], { clicks: 'only', links: true, noData: { text: 'Nothing yet' } }, 0);
  expect(screen.queryByText('Nothing yet')).not.toBeInTheDocument();
  await userEvent.click(screen.getByText('São Paulo'));
  const anchor = screen.getByRole('link', { name: /Help/ });
  anchor.addEventListener('click', (event) => event.preventDefault());
  await userEvent.click(anchor);
  expect(sent).not.toHaveBeenCalled();
});
