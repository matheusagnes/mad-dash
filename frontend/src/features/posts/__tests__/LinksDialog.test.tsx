import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import type { PostLink, PostSummary } from '../api';
import { LinksDialog } from '../LinksDialog';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const post = (ulid: string, more: Partial<PostSummary> = {}): PostSummary => ({
  ulid,
  title: `Post ${ulid}`,
  customer: null,
  status: 'draft',
  review: '',
  publishAt: null,
  text: '',
  files: [],
  places: [],
  updatedAt: null,
  ...more,
});
const kilo = { ulid: 'k', name: 'Padaria Kilo' };
const link: PostLink = {
  ulid: 'l1',
  name: 'Janeiro',
  url: 'https://bi.example.com/p/posts/abc',
  customer: kilo,
  posts: ['b', 'far'],
  hasPassword: true,
  lastDay: null,
  ended: false,
  closed: false,
  createdAt: null,
};

function open(links: PostLink[], posts: PostSummary[]) {
  const sent = vi.fn();
  const note = async ({ request }: { request: Request }) => {
    sent(
      request.method,
      await request
        .clone()
        .json()
        .catch(() => null),
    );
    return HttpResponse.json({ data: link });
  };
  server.use(
    http.get('*/api/v1/posts/links', () => HttpResponse.json({ data: links })),
    http.post('*/api/v1/posts/links', note),
    http.patch('*/api/v1/posts/links/l1', note),
    http.delete('*/api/v1/posts/links/l1', ({ request }) => {
      sent(request.method, null);
      return new HttpResponse(null, { status: 204 });
    }),
  );
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <LinksDialog posts={posts} zone="America/Sao_Paulo" onClose={() => undefined} />
    </QueryClientProvider>,
  );
  return sent;
}

it('makes a link with the posts of one customer that are not out', async () => {
  const sent = open(
    [],
    [
      post('a'),
      post('b', { customer: kilo }),
      post('c', { customer: kilo }),
      post('d', { customer: kilo, status: 'published' }),
    ],
  );
  await userEvent.click(await screen.findByRole('button', { name: 'Novo link' }));
  await userEvent.selectOptions(screen.getByLabelText('Cliente'), 'k');
  expect(screen.queryByText('Post a')).toBeNull();
  expect(screen.queryByText('Post d')).toBeNull();
  await userEvent.click(screen.getByLabelText(/Post c/));
  fireEvent.change(screen.getByLabelText('Vale até'), { target: { value: '2027-02-01' } });
  await userEvent.click(screen.getByRole('button', { name: 'Criar link' }));
  await waitFor(() =>
    expect(sent).toHaveBeenCalledWith('POST', {
      name: 'Publicações para aprovar',
      posts: ['b'],
      lastDay: '2027-02-01',
    }),
  );
});

it('keeps the posts that are not on the screen, and the password', async () => {
  const sent = open([link], [post('b', { customer: kilo })]);
  await userEvent.click(await screen.findByRole('button', { name: 'Mudar Janeiro' }));
  expect(screen.getByText('Mais 1 de fora deste período continua no link.')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Salvar' }));
  await waitFor(() =>
    expect(sent).toHaveBeenCalledWith('PATCH', {
      name: 'Janeiro',
      posts: ['far', 'b'],
      lastDay: null,
    }),
  );
});

it('says that a link is closed, and asks before it ends one', async () => {
  const sent = open([{ ...link, closed: true }], []);
  expect(await screen.findByText(/tem algo de outro cliente/)).toBeInTheDocument();
  expect(screen.queryByText(link.url)).toBeNull();
  await userEvent.click(screen.getByRole('button', { name: 'Encerrar Janeiro' }));
  expect(sent).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole('button', { name: 'Encerrar' }));
  await waitFor(() => expect(sent).toHaveBeenCalledWith('DELETE', null));
});
