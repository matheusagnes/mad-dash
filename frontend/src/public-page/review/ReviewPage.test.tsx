import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { I18nextProvider } from 'react-i18next';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { reviewFromLocation } from '../api';
import { publicI18n } from '../i18n';
import type { Review, ReviewPost } from './api';
import ReviewPage from './ReviewPage';

const TOKEN = 'a'.repeat(64);
const mean = '<img src=x onerror=alert(1)>';
const place = {
  network: 'instagram',
  title: 'Instagram',
  name: 'Padaria',
  kind: 'feed',
  heading: '',
  text: 'Pão quente',
  link: '',
  url: null,
};
const post: ReviewPost = {
  ulid: 'p1',
  publishAt: '2027-01-13T12:30:00Z',
  text: '',
  state: 'waiting',
  places: [place, { ...place, network: 'facebook', title: 'Facebook' }],
  media: [],
  notes: [],
  digest: 'exact',
};
const page = (more: Partial<ReviewPost> = {}): Review => ({
  name: 'Janeiro',
  locale: 'pt-BR',
  timezone: 'America/Sao_Paulo',
  posts: [{ ...post, ...more }],
});

const fetched = vi.fn<typeof fetch>();
const says = (status: number, body: unknown) => () =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  fetched.mockReset();
  vi.stubGlobal('fetch', fetched);
});
afterEach(() => vi.unstubAllGlobals());

const open = (token = TOKEN) =>
  render(
    <I18nextProvider i18n={publicI18n}>
      <ReviewPage apiBase="/api/public/v1" token={token} />
    </I18nextProvider>,
  );

it('reads the token out of its own address only', () => {
  expect(reviewFromLocation(`/p/posts/${TOKEN}`)).toBe(TOKEN);
  expect(reviewFromLocation('/p/posts/short')).toBe('');
  expect(reviewFromLocation(`/p/${TOKEN}`)).toBeNull();
});

it('approves what is on the screen, with a name that it keeps', async () => {
  fetched.mockImplementationOnce(says(200, { data: page() }));
  open();
  await userEvent.click(await screen.findByRole('button', { name: 'Aprovar' }));
  expect(screen.getByRole('alert')).toHaveTextContent('Diga seu nome');
  expect(screen.getByLabelText('Seu nome')).toHaveFocus();
  expect(fetched).toHaveBeenCalledTimes(1);
  // The two pages have the same words, which are there once.
  expect(screen.getAllByText('Pão quente')).toHaveLength(1);

  fetched.mockImplementationOnce(says(200, { data: page({ state: 'approved' }) }));
  await userEvent.type(screen.getByLabelText('Seu nome'), 'Zoe');
  await userEvent.click(screen.getByRole('button', { name: 'Aprovar' }));
  expect(await screen.findByText('Aprovação enviada.')).toBeInTheDocument();
  const [address, sent] = fetched.mock.calls[1];
  expect(address).toBe(`/api/public/v1/post-links/${TOKEN}/posts/p1/notes`);
  expect(JSON.parse(sent?.body as string)).toEqual({
    kind: 'approved',
    name: 'Zoe',
    text: '',
    digest: 'exact',
  });
  expect(screen.getByText(/Respondendo como Zoe/)).toBeInTheDocument();
});

it('says the time on the clock of the organization, or on the one of the reader when it has none', async () => {
  const clock = (timeZone?: string) =>
    new Intl.DateTimeFormat('pt-BR', { timeStyle: 'short', timeZone }).format(
      new Date(post.publishAt!),
    );
  fetched.mockImplementationOnce(says(200, { data: page() }));
  const { unmount } = open();
  expect(await screen.findByText(new RegExp(clock('America/Sao_Paulo')))).toBeInTheDocument();
  unmount();
  fetched.mockImplementationOnce(says(200, { data: { ...page(), timezone: null } }));
  open();
  expect(await screen.findByText(new RegExp(clock()))).toBeInTheDocument();
});

it('shows the post again when it changed, and does not send an empty request', async () => {
  localStorage.setItem('md.reviewer', 'Zoe');
  fetched.mockImplementationOnce(says(200, { data: page() }));
  open();
  await userEvent.click(await screen.findByRole('button', { name: 'Pedir ajuste' }));
  expect(screen.getByRole('alert')).toHaveTextContent('Escreva o que deve mudar');

  fetched
    .mockImplementationOnce(says(409, { error: { code: 'post.changed', message: '' } }))
    .mockImplementationOnce(
      says(200, { data: page({ digest: 'new', places: [{ ...place, text: 'Pão frio' }] }) }),
    );
  await userEvent.click(screen.getByRole('button', { name: 'Aprovar' }));
  expect(await screen.findByText('Pão frio')).toBeInTheDocument();
  await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('mudou'));
});

it('shows words from outside as words, and opens only pages', async () => {
  const note = { ulid: 'n', author: mean, kind: 'comment' as const, text: mean, mine: true };
  fetched.mockImplementationOnce(
    says(200, {
      data: page({
        state: 'published',
        places: [{ ...place, text: mean, url: 'javascript:alert(1)' }],
        notes: [{ ...note, current: true, createdAt: null }],
      }),
    }),
  );
  open();
  expect((await screen.findAllByText(mean)).length).toBe(3);
  expect(document.querySelector('img')).toBeNull();
  expect(screen.queryByRole('link')).toBeNull();
  expect(screen.queryByRole('button', { name: 'Aprovar' })).toBeNull();
});

it('asks for the password, and tells when a link is over', async () => {
  fetched.mockImplementationOnce(
    says(401, { error: { code: 'link.password_required', message: '', details: {} } }),
  );
  const { unmount } = open();
  await userEvent.type(await screen.findByLabelText('Senha'), 'sourdough');
  fetched
    .mockImplementationOnce(says(200, { data: { key: 'k' } }))
    .mockImplementationOnce(says(200, { data: page() }));
  await userEvent.click(screen.getByRole('button', { name: 'Abrir' }));
  expect(await screen.findByRole('heading', { name: 'Janeiro' })).toBeInTheDocument();
  expect(new Headers(fetched.mock.calls[2][1]?.headers).get('X-Link-Key')).toBe('k');
  unmount();

  open('');
  expect(await screen.findByText(/Este link não existe mais/)).toBeInTheDocument();
  expect(fetched).toHaveBeenCalledTimes(3);
});
