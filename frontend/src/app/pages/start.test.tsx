import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { expect, it } from 'vitest';
import { setupTestServer } from '@/test/msw';
import { StartPage } from './start';

let answer: () => Response;
setupTestServer(http.get('*/api/v1/governance/home', () => answer()));

it.each([
  ['the dashboard of the organization', { dashboard: 'board' }, 200, 'board'],
  ['the usual home for who may not open it', {}, 200, 'home'],
  ['the usual home when nobody answers', {}, 500, 'home'],
])('begins at %s', async (_, data, status, where) => {
  answer = () => HttpResponse.json({ data }, { status });
  const router = createMemoryRouter([
    { path: '/', element: <StartPage /> },
    { path: '/home', element: <p>home</p> },
    { path: '/dashboards/:ulid', element: <p>board</p> },
  ]);
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  expect(await screen.findByText(where)).toBeVisible();
});
