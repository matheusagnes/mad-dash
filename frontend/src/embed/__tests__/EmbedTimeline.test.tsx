import { cleanup, render, screen } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { ShownTimeline } from '@/shared/timeline/types';
import { EmbedApp } from '../EmbedApp';
import { embedI18n } from '../i18n';
import { bindBridge, useEmbedStore } from '../store';

const TIMELINE: ShownTimeline = {
  name: 'Resultados',
  description: null,
  icon: 'flag',
  color: 'var(--c-1)',
  more: true,
  locale: 'pt-BR',
  timezone: null,
  events: [
    {
      title: '<img src=x onerror=alert(1)>',
      description: null,
      icon: 'star',
      color: 'url(javascript:alert(1))',
      at: '2027-01-31',
      allDay: true,
      number: { label: 'Vendas', value: 496, target: 310 },
    },
  ],
};

const told = vi.fn();
const asked: Array<{ url: string; token: string | null }> = [];
let answer: () => Response;

beforeEach(() => {
  asked.length = 0;
  told.mockReset();
  answer = () => Response.json({ data: TIMELINE });
  vi.stubGlobal('fetch', (url: string, init: RequestInit) => {
    asked.push({ url, token: new Headers(init.headers).get('Authorization') });
    return Promise.resolve(answer());
  });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  useEmbedStore.setState({ timeline: null, timelineUlid: '', status: 'connecting', error: null });
});

async function open() {
  render(
    <I18nextProvider i18n={embedI18n}>
      <EmbedApp />
    </I18nextProvider>,
  );
  bindBridge(told);
  useEmbedStore.getState().applyInit(
    {
      v: 1,
      type: 'host:init',
      session: {
        apiBase: 'https://dash.example/api/embed/v1',
        timelineUlid: 'T1',
        token: 'secret',
      },
    },
    'https://portal.example',
  );
  await useEmbedStore.getState().load();
}

it('shows the events, and what people wrote only as text', async () => {
  await open();
  expect(asked).toEqual([
    {
      url: `https://dash.example/api/embed/v1/timelines/T1?host=${encodeURIComponent('https://portal.example')}`,
      token: 'Bearer secret',
    },
  ]);
  expect(told).toHaveBeenCalledWith({ type: 'embed:loaded', name: 'Resultados' });
  expect(await screen.findByRole('list', { name: 'Resultados' })).toBeInTheDocument();
  expect(screen.getByText('<img src=x onerror=alert(1)>')).toBeInTheDocument();
  expect(document.querySelector('.event-list img')).toBeNull();
  expect(document.querySelector('.event-list__dot')?.getAttribute('style') ?? '').not.toContain(
    'url',
  );
  expect(screen.getByRole('listitem')).toHaveTextContent('Vendas: 496 / 310');
  expect(await screen.findByText(/eventos mais antigos/)).toBeInTheDocument();
});

it('takes another token of the page for the same timeline', async () => {
  await open();
  useEmbedStore.getState().applyToken('another');
  await vi.waitFor(() => expect(asked).toHaveLength(2));
  expect(asked[1]).toMatchObject({ token: 'Bearer another' });
  expect(asked[1]?.url).toContain('/timelines/T1');
});

it('says that the access ended, and shows nothing of it', async () => {
  answer = () =>
    Response.json({ error: { code: 'embed.invalid_token', message: '' } }, { status: 401 });
  await open();
  expect(await screen.findByRole('alert')).toBeInTheDocument();
  expect(screen.queryByRole('list')).not.toBeInTheDocument();
  expect(told).toHaveBeenCalledWith(
    expect.objectContaining({ type: 'embed:error', code: 'token.expired' }),
  );
});
