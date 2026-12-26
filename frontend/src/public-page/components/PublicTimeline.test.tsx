import { render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { I18nextProvider } from 'react-i18next';
import { setBlockLocale } from '@/shared/blocks/format';
import { PublicApi } from '../api';
import { publicI18n } from '../i18n';
import { PublicApp } from '../PublicApp';
import { bindApi, usePublicStore } from '../store';
import type { ShownTimeline } from '@/shared/timeline/types';

const TOKEN = 'b'.repeat(64);

const TIMELINE: ShownTimeline = {
  name: 'Resultados',
  description: null,
  icon: 'flag',
  color: 'var(--c-1)',
  more: false,
  locale: 'pt-BR',
  timezone: null,
  events: [
    {
      title: '<img src=x onerror=alert(1)>',
      description: '<b>negrito</b>',
      icon: 'star',
      color: 'url(javascript:alert(1))',
      at: '2027-01-31',
      allDay: true,
      number: { label: 'Vendas', value: 496, target: 310 },
    },
  ],
};

afterEach(() => {
  bindApi(null);
  vi.unstubAllGlobals();
  usePublicStore.setState({ timeline: null, kind: 'dashboards', status: 'loading' });
  setBlockLocale('pt-BR');
});

const open = async (answer: () => Response) => {
  const asked: string[] = [];
  vi.stubGlobal('fetch', (url: string) => {
    asked.push(url);
    return Promise.resolve(
      url.endsWith('/visits') ? new Response(null, { status: 204 }) : answer(),
    );
  });
  usePublicStore.getState().start('/api/public/v1', TOKEN, 'timelines');
  bindApi(new PublicApi('/api/public/v1', TOKEN, 'timelines'));
  await usePublicStore.getState().load();
  render(
    <I18nextProvider i18n={publicI18n}>
      <PublicApp />
    </I18nextProvider>,
  );
  return asked;
};

it('shows the events with their numbers, and what people wrote only as text', async () => {
  const asked = await open(() => Response.json({ data: TIMELINE }));

  expect(asked[0]).toBe(`/api/public/v1/timelines/${TOKEN}`);
  expect(asked[1]).toBe(`/api/public/v1/timelines/${TOKEN}/visits`);
  expect(screen.getByRole('heading', { name: 'Resultados' })).toBeInTheDocument();
  expect(screen.getByRole('listitem')).toHaveTextContent('31 de jan. de 2027');
  expect(screen.getByRole('listitem')).toHaveTextContent('Vendas: 496 / 310');
  expect(screen.getByText('<img src=x onerror=alert(1)>')).toBeInTheDocument();
  expect(document.querySelector('.event-list img, .event-list b')).toBeNull();
  expect(document.querySelector('.event-list__dot')?.getAttribute('style') ?? '').not.toContain(
    'url',
  );
});

it('says that there is nothing yet', async () => {
  await open(() => Response.json({ data: { ...TIMELINE, events: [] } }));
  expect(screen.getByText('Nada aconteceu nesta linha do tempo ainda.')).toBeInTheDocument();
});

it('asks for the password before it says even the name', async () => {
  await open(() =>
    Response.json(
      { error: { code: 'link.password_required', message: '', details: { locale: 'es' } } },
      { status: 401 },
    ),
  );
  expect(await screen.findByLabelText('Contraseña')).toBeInTheDocument();
  expect(screen.queryByText('Resultados')).not.toBeInTheDocument();
});

it('has a title when the link is gone', async () => {
  await open(() =>
    Response.json({ error: { code: 'resource.not_found', message: '' } }, { status: 404 }),
  );
  expect(screen.getByRole('alert')).toContainElement(screen.getByRole('heading', { level: 1 }));
});
