import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { makeDashboard } from '@/features/dashboards/__tests__/fixtures';
import { organizationKeys } from '@/features/organizations/queries';
import { makeMembership } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { SaveQuestionDialog } from '../components/SaveQuestionDialog';
import { emptyQuestion } from '../types';

const asked: string[] = [];
const board = makeDashboard({ ulid: 'D1', name: 'Sales', layout: [] });
setupTestServer(
  http.all('*', async ({ request }) => {
    const { pathname } = new URL(request.url);
    asked.push(`${request.method} ${pathname}`);
    if (request.method === 'POST') {
      return HttpResponse.json({ data: { ulid: 'W1', name: 'Mine' } }, { status: 201 });
    }
    return HttpResponse.json({ data: board });
  }),
);
beforeAll(async () => {
  await i18n.changeLanguage('en');
});

it('goes back to the dashboard that the question was for, and lists no others, in a page', async () => {
  const membership = makeMembership('editor');
  membership.organizations = membership.organizations.map((one) => ({
    ...one,
    can: ['ask' as const, 'edit' as const],
  }));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryDefaults(organizationKeys.membership(), { staleTime: Infinity });
  client.setQueryData(organizationKeys.membership(), membership);
  const question = emptyQuestion();
  question.source = { kind: 'dataset', datasetUlid: 'M1', dataSourceUlid: null, table: null };
  const router = createMemoryRouter(
    [
      {
        path: '/explore',
        element: (
          <SaveQuestionDialog
            open
            onOpenChange={() => {}}
            question={question}
            defaultName="Mine"
            dashboard="D1"
          />
        ),
      },
      { path: '/dashboards/:ulid/edit', element: <p>The editor</p> },
    ],
    { initialEntries: ['/explore'] },
  );
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  await waitFor(() =>
    expect(screen.getByRole('combobox', { name: /dashboard/i })).toHaveTextContent('Sales'),
  );
  await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), '{Enter}');
  expect(await screen.findByText('The editor')).toBeInTheDocument();
  expect(asked).toContain('PATCH /api/v1/dashboards/D1');
  expect(asked).not.toContain('GET /api/v1/dashboards');
});
