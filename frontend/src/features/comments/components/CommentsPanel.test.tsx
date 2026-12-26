import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/dashboards/__tests__/test-utils';
import { toast } from '@/shared/ui/sonner';
import { setupTestServer } from '@/test/msw';
import type { Conversation } from '../api';
import { useComments } from '../useComments';
import { CommentsPanel, type Place } from './CommentsPanel';

const server = setupTestServer();
const sent: { method: string; path: string; body: unknown }[] = [];
let customer: { ulid: string; name: string } | null = null;

const one = (over: Partial<Conversation> = {}): Conversation => ({
  ulid: 'c1',
  text: 'Está certo?\n<b>Oi</b> @Ana Lima',
  author: { ulid: 'u1', name: 'Leo' },
  team: false,
  mentions: [{ ulid: 'u2', name: 'Ana Lima' }],
  editedAt: null,
  createdAt: '2026-12-26T10:00:00+00:00',
  mine: false,
  deletable: false,
  about: 'w1',
  card: 'Vendas',
  gone: false,
  shared: false,
  resolvedAt: null,
  resolvedBy: null,
  resolvable: true,
  following: true,
  replies: [],
  ...over,
});
let threads: Conversation[] = [];
let asked = '';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  sent.length = 0;
  customer = null;
  threads = [one()];
  server.use(
    http.get('*/api/v1/dashboards/d1/comments', ({ request }) => {
      asked = new URL(request.url).search;
      return HttpResponse.json({
        data: threads,
        meta: { page: 1, perPage: 25, total: threads.length, open: { w1: 1 }, customer },
      });
    }),
    http.get('*/api/v1/dashboards/d1/comments/people', ({ request }) => {
      const search = new URL(request.url).searchParams.get('search') ?? '';
      const all = [
        { ulid: 'u2', name: 'Ana Lima' },
        { ulid: 'u3', name: 'Bia' },
      ];
      return HttpResponse.json({ data: all.filter(({ name }) => name.includes(search)) });
    }),
    http.all('*/api/v1/dashboards/d1/comments/*', async ({ request }) => {
      sent.push({
        method: request.method,
        path: new URL(request.url).pathname.split('/').pop()!,
        body: request.method === 'DELETE' ? null : await request.json(),
      });
      return request.method === 'DELETE'
        ? new HttpResponse(null, { status: 204 })
        : HttpResponse.json({ data: one() });
    }),
    http.post('*/api/v1/dashboards/d1/comments', async ({ request }) => {
      sent.push({ method: 'POST', path: '', body: await request.json() });
      return HttpResponse.json({ data: one() }, { status: 201 });
    }),
  );
});

function open(over: { at?: Place; external?: boolean; onPlace?: (place: Place) => void } = {}) {
  return renderWithProviders(
    <CommentsPanel
      dashboard="d1"
      draft={false}
      external={over.external ?? false}
      at={over.at ?? {}}
      onPlace={over.onPlace ?? (() => {})}
      nameOf={() => undefined}
      onClose={() => {}}
    />,
  );
}

it('shows what was written as text, with the names apart', async () => {
  open();
  const comment = await screen.findByRole('article', { name: 'Comentário de Leo' });
  expect(comment).toHaveTextContent('<b>Oi</b> @Ana Lima');
  expect(within(comment).getByText('@Ana Lima').tagName).toBe('STRONG');
  expect(screen.getByText('Vendas')).toBeVisible();
  expect(screen.queryByRole('checkbox')).toBeNull();
});

it('mentions a person that was chosen with the keyboard', async () => {
  const user = userEvent.setup();
  open({ at: { about: 'w1' } });
  const field = await screen.findByRole('combobox', { name: 'Escreva um comentário' });
  await user.type(field, 'Veja @');
  expect(await screen.findAllByRole('option')).toHaveLength(2);
  await user.keyboard('{ArrowDown}{Enter}');
  expect(field).toHaveValue('Veja @Bia ');
  await user.keyboard('isto');
  await user.click(screen.getAllByRole('button', { name: 'Enviar' })[0]);
  await waitFor(() =>
    expect(sent).toEqual([
      {
        method: 'POST',
        path: '',
        body: { text: 'Veja @Bia isto', mentions: ['u3'], about: 'w1', draft: false },
      },
    ]),
  );
  expect(field).toHaveValue('');
  expect(asked).toContain('about=w1');
});

it('says who will read it before a conversation is shared', async () => {
  const user = userEvent.setup();
  customer = { ulid: 'k', name: 'Kilo' };
  threads = [one({ replies: [one({ ulid: 'c2' }), one({ ulid: 'c3' })] })];
  open();
  await user.click(await screen.findByRole('button', { name: 'Compartilhar com Kilo' }));
  const dialog = await screen.findByRole('alertdialog');
  expect(dialog).toHaveTextContent('vão ler a conversa inteira');
  expect(dialog).toHaveTextContent('Ela tem 2 respostas que eles também vão ler.');
  expect(sent).toEqual([]);
  await user.click(within(dialog).getByRole('button', { name: 'Compartilhar' }));
  await waitFor(() =>
    expect(sent).toEqual([{ method: 'PATCH', path: 'c1', body: { shared: true, draft: false } }]),
  );
});

it('gives a person of a customer no names, and nobody to mention', async () => {
  threads = [one({ author: null, team: true, mentions: [], shared: true, resolvable: false })];
  open({ external: true });
  expect(await screen.findByRole('article', { name: 'Comentário de Equipe' })).toBeVisible();
  expect(screen.queryByRole('combobox')).toBeNull();
  expect(screen.queryByRole('button', { name: 'Resolver' })).toBeNull();
  expect(screen.getByText('A equipe lê e responde o que você escrever aqui.')).toBeVisible();
});

it('keeps what was typed when the server refuses it', async () => {
  const user = userEvent.setup();
  server.use(
    http.post('*/api/v1/dashboards/d1/comments', () =>
      HttpResponse.json({ error: { code: 'x', message: 'In English' } }, { status: 500 }),
    ),
  );
  open();
  const field = await screen.findByRole('combobox', { name: 'Escreva um comentário' });
  await user.type(field, 'Oi');
  await user.click(screen.getAllByRole('button', { name: 'Enviar' })[0]);
  expect(await screen.findByRole('alert')).toHaveTextContent('Não foi possível salvar');
  expect(field).toHaveValue('Oi');
});

it('shows one conversation, and the way to the others', async () => {
  const user = userEvent.setup();
  const onPlace = vi.fn();
  open({ at: { comment: 'c1' }, onPlace });
  await screen.findByRole('article', { name: 'Comentário de Leo' });
  expect(asked).toBe('?comment=c1');
  await user.click(screen.getByRole('button', { name: 'Ver todos' }));
  expect(onPlace).toHaveBeenCalledWith({});
});

it('stops following a conversation, and follows it again', async () => {
  const user = userEvent.setup();
  open();
  const leave = await screen.findByRole('button', { name: 'Deixar de seguir' });
  threads = [one({ following: false })];
  await user.click(leave);
  await user.click(await screen.findByRole('button', { name: 'Seguir' }));
  await waitFor(() =>
    expect(sent.map(({ body }) => body)).toEqual([
      { following: false, draft: false },
      { following: true, draft: false },
    ]),
  );
});

it('stops following from the link of an email, once', async () => {
  const success = vi.spyOn(toast, 'success');
  function Page() {
    return useComments({ dashboard: 'd1', items: [] }).panel;
  }
  renderWithProviders(<Page />, { route: '/dashboards/d1?comment=c2&follow=off' });
  await waitFor(() =>
    expect(success).toHaveBeenCalledWith('Você não recebe mais emails desta conversa.'),
  );
  expect(await screen.findByRole('article', { name: 'Comentário de Leo' })).toBeVisible();
  expect(sent).toEqual([{ method: 'PATCH', path: 'c2', body: { following: false, draft: false } }]);
});
