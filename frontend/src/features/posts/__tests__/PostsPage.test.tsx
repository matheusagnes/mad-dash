import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { MemoryRouter } from 'react-router';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import type { PostSummary } from '../api';
import { PostsPage } from '../PostsPage';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('puts each post on its day of the clock of the organization', async () => {
  const month = new Date().toISOString().slice(0, 7);
  const post: PostSummary = {
    ulid: 'a1',
    title: 'Fornada',
    customer: null,
    status: 'scheduled',
    review: '',
    // Still the 14th in São Paulo.
    publishAt: `${month}-15T01:30:00Z`,
    text: '',
    files: [],
    places: [],
    updatedAt: null,
  };
  const answer = (data: unknown) => () => HttpResponse.json({ data, meta: { total: 1 } });
  server.use(
    http.get('*/api/v1/posts', ({ request }) =>
      HttpResponse.json(
        new URL(request.url).searchParams.has('undated')
          ? { data: [], meta: { total: 0 } }
          : { data: [post], meta: { total: 1 } },
      ),
    ),
    http.get('*/api/v1/posts/profiles', answer([])),
    http.get('*/api/v1/posts/networks', answer([])),
    http.get('*/api/v1/customers', answer([])),
    http.get('*/api/v1/organizations/current', answer({ timezone: 'America/Sao_Paulo' })),
  );
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter>
        <PostsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  const link = await screen.findByRole('link', { name: /Fornada/ });
  expect(link).toHaveAttribute('href', '/posts/a1');
  expect(link).toHaveTextContent('22:30');
});
