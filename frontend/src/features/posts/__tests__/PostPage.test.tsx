import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { beforeAll, beforeEach, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { type Network, nextLook, type Place, type Post, type Rules } from '../api';
import { PostPage } from '../PostPage';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const rules: Rules = {
  kind: 'feed',
  wordless: false,
  text: 20,
  unit: 'letters',
  hashtags: 0,
  links: 0,
  least: 0,
  most: 10,
  mixed: true,
  mostVideos: 0,
  needsText: false,
  image: null,
  video: null,
  fetches: false,
};
const network: Network = {
  name: 'threads',
  title: 'Threads',
  docs: '',
  kinds: [rules],
  fields: [],
  perDay: 250,
  approval: true,
  app: 'threads_posts',
  ready: true,
  library: false,
};
const place: Place = {
  ulid: 'l1',
  network: 'threads',
  profileUlid: 'p1',
  profileName: 'Padaria',
  kind: 'feed',
  status: 'draft',
  error: null,
  errorReason: null,
  url: null,
  publishedAt: null,
  held: false,
  text: null,
  options: {},
  finalText: 'Bom dia',
  sentText: null,
  problems: [],
  digest: 'exact',
  confirmedBy: null,
  confirmedAt: null,
  asking: false,
};
const post: Post = {
  ulid: 'a1',
  title: 'Segunda',
  customer: null,
  status: 'draft',
  review: '',
  publishAt: null,
  text: 'Bom dia',
  files: [],
  places: [place],
  updatedAt: null,
  media: [],
  notes: [],
  digest: 'whole',
  canConfirm: true,
};

beforeEach(() => {
  const answer = (data: unknown) => () => HttpResponse.json({ data });
  server.use(
    http.get('*/api/v1/posts/networks', answer([network])),
    http.get(
      '*/api/v1/posts/profiles',
      answer([
        {
          ulid: 'p1',
          network: 'threads',
          name: 'Padaria',
          customer: null,
          enabled: true,
          perDay: 25,
          works: true,
          loginUlid: 'c1',
        },
      ]),
    ),
    http.get('*/api/v1/posts/snippets', answer([])),
    http.get('*/api/v1/customers', answer([])),
    http.get('*/api/v1/organizations/current', answer({ timezone: 'America/Sao_Paulo' })),
  );
});

function open(changes: Partial<Post> = {}) {
  let now = { ...post, ...changes };
  server.use(
    http.get('*/api/v1/posts/a1', () => HttpResponse.json({ data: now })),
    http.patch('*/api/v1/posts/a1', async ({ request }) => {
      const { text } = (await request.json()) as { text: string };
      now = {
        ...now,
        text,
        places: now.places.map((one) => ({ ...one, finalText: text, digest: `of ${text}` })),
      };
      return HttpResponse.json({ data: now });
    }),
  );
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <RouterProvider
        router={createMemoryRouter(
          [
            { path: '/posts/:ulid', Component: PostPage },
            { path: '/posts', element: <p>calendário</p> },
          ],
          { initialEntries: ['/posts/a1'] },
        )}
      />
    </QueryClientProvider>,
  );
}

it('only sends a post after a person confirms what is saved, with its digest', async () => {
  const sent: unknown[] = [];
  open();
  server.use(
    http.post('*/api/v1/posts/a1/confirm', async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ data: post });
    }),
  );
  const user = userEvent.setup();
  fireEvent.change(await screen.findByLabelText('Texto'), { target: { value: 'Boa tarde' } });
  await user.click(screen.getByRole('button', { name: 'Publicar…' }));
  const dialog = await screen.findByRole('alertdialog');
  expect(within(dialog).getByText('Boa tarde')).toBeInTheDocument();
  expect(sent).toEqual([]);
  await user.click(within(dialog).getByRole('button', { name: 'Publicar em 1 página' }));
  await waitFor(() => expect(sent).toEqual([{ places: [{ ulid: 'l1', digest: 'of Boa tarde' }] }]));
});

it('offers no publishing to who may not, nor of what a network would refuse', async () => {
  open({ canConfirm: false });
  expect(await screen.findByLabelText('Texto')).toHaveValue('Bom dia');
  expect(screen.queryByRole('button', { name: 'Publicar…' })).toBeNull();
});

it('says that a post is on hold, and lets a person confirm it again', async () => {
  const at = '2099-01-13T12:30:00Z';
  open({ status: 'scheduled', publishAt: at, places: [{ ...place, status: 'scheduled' }] });
  expect(await screen.findByText(/^Confirmado para/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Agendar…' })).toBeNull();
  cleanup();

  open({
    status: 'scheduled',
    publishAt: at,
    places: [{ ...place, status: 'scheduled', held: true }],
  });
  expect(await screen.findByText(/^Pediram um ajuste depois da confirmação/)).toBeInTheDocument();
  expect(screen.getAllByText('Em espera').length).toBeGreaterThan(0);
  expect(screen.queryByText('Agendado')).toBeNull();
  await userEvent.click(screen.getByRole('button', { name: 'Agendar…' }));
  expect(within(await screen.findByRole('alertdialog')).getByRole('checkbox')).toBeChecked();
});

it('does not let a page with a problem be chosen', async () => {
  open({ places: [{ ...place, problems: [{ field: 'text', code: 'long', limit: 5 }] }] });
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Publicar…' }));
  const dialog = await screen.findByRole('alertdialog');
  expect(within(dialog).getByRole('checkbox')).toBeDisabled();
  expect(within(dialog).getByText('Texto: no máximo 5 caracteres.')).toBeInTheDocument();
  expect(within(dialog).getByRole('button', { name: /^Publicar em/ })).toBeDisabled();
});

it('says that nobody knows, closes the post and never offers to send it again', async () => {
  const answers: unknown[] = [];
  open({ status: 'unknown', places: [{ ...place, status: 'unknown' }] });
  server.use(
    http.post('*/api/v1/posts/a1/places/l1/resolve', async ({ request }) => {
      answers.push(await request.json());
      return HttpResponse.json({ data: post });
    }),
  );
  expect(await screen.findByText('Não sabemos se este post saiu')).toBeInTheDocument();
  expect(screen.getByLabelText('Texto')).toBeDisabled();
  expect(screen.getByRole('group', { name: 'Só em Padaria' })).toBeDisabled();
  expect(screen.queryByRole('button', { name: 'Publicar…' })).toBeNull();
  await userEvent.click(screen.getByRole('button', { name: 'Não está lá' }));
  await waitFor(() => expect(answers).toEqual([{ isOut: false }]));
});

it('counts the text as it is typed and shows words from outside as words', async () => {
  const mean = '<img src=x onerror=alert(1)>';
  open({
    places: [{ ...place, profileName: mean }],
    notes: [
      {
        ulid: 'n1',
        author: mean,
        kind: 'comment',
        text: mean,
        current: true,
        viaLink: true,
        shared: false,
        createdAt: null,
      },
    ],
  });
  fireEvent.change(await screen.findByLabelText('Texto'), { target: { value: mean } });
  expect(screen.getByText('Passou do limite: 28 de 20 caracteres')).toBeInTheDocument();
  expect(screen.getAllByText(mean).length).toBeGreaterThan(2);
  expect(document.querySelector('img[src="x"]')).toBeNull();
});

it('asks again until the post is out, also when its hour is still to come', () => {
  const at = (status: Place['status'], minutes?: number, asking = false) =>
    nextLook({
      places: [{ ...place, status, asking }],
      publishAt:
        minutes === undefined ? null : new Date(Date.now() + minutes * 60_000).toISOString(),
    });
  expect(at('scheduled')).toBe(5_000); // published now, and the queue has not begun
  expect(at('publishing')).toBe(5_000);
  expect(at('unknown', undefined, true)).toBe(5_000);
  expect(at('scheduled', -1)).toBe(5_000);
  expect(at('scheduled', 10)).toBeCloseTo(600_000, -3);
  expect(at('scheduled', 60 * 24 * 40)).toBe(3_600_000);
  expect(at('unknown')).toBe(false);
  expect(at('draft', 10)).toBe(false);
  expect(at('published')).toBe(false);
});
