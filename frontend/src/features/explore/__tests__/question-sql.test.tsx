/** The SQL of a question: what the analysis made of it asks, and what the dialog says and offers. */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import type { WrittenSql } from '../api';
import { QuestionSqlDialog } from '../components/QuestionSqlDialog';
import { sqlFromQuestion } from '../lib/sql-from-question';
import { useExploreStore } from '../store';

const server = setupTestServer();
beforeAll(async () => void (await i18n.changeLanguage('pt-BR')));

const written: WrittenSql = {
  sql: 'select region as d0, sum(total) as m0 from orders where region <> :q0 group by region',
  params: [{ name: 'q0', type: 'string', default: '<img src=x onerror=alert(1)>' }],
  columns: [
    { key: 'd0', label: 'Região', type: 'string' },
    { key: 'm0', label: 'Receita', type: 'number' },
  ],
  whole: true,
};
const question = () => useExploreStore.getState().question;

describe('sqlFromQuestion', () => {
  it('draws the columns with the names that people read', () => {
    const spec = sqlFromQuestion(written, { ...question(), viz: 'bar' });
    expect(spec.params).toEqual([{ ...written.params[0], kind: 'search' }]);
    expect(spec.columns).toEqual([
      { name: 'd0', type: 'string' },
      { name: 'm0', type: 'number' },
    ]);
    expect(spec.map?.columns).toEqual([
      { key: 'd0', label: 'Região' },
      { key: 'm0', label: 'Receita' },
    ]);
  });

  it('is a table when the question was a pivot', () => {
    expect(sqlFromQuestion(written, { ...question(), viz: 'pivot' }).display.type).toBe('table');
  });
});

function open(answer: () => Response) {
  server.use(
    http.post('*/api/v1/widgets/sql', answer),
    http.get('*/api/v1/datasources', () => HttpResponse.json({ data: [] })),
  );
  const router = createMemoryRouter(
    [
      {
        path: '/',
        element: (
          <QuestionSqlDialog
            question={question()}
            dataSourceUlid="01jz0000000000000000000009"
            onClose={() => {}}
          />
        ),
      },
      { path: '/widgets/new', element: <p>builder</p> },
    ],
    { initialEntries: ['/'] },
  );
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

describe('QuestionSqlDialog', () => {
  it('shows the values as text and goes on in the builder', async () => {
    const router = open(() => HttpResponse.json({ data: written }));
    expect(await screen.findByText('<img src=x onerror=alert(1)>')).toBeInTheDocument();
    expect(document.querySelector('img')).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: i18n.t('explore:sql.convert') }));
    expect(router.state.location.pathname + router.state.location.search).toBe(
      '/widgets/new?kind=sql&datasource=01jz0000000000000000000009&from=explore',
    );
  });

  it('does not convert more texts than a card has, and says what is not in the SQL', async () => {
    const params = Array.from({ length: 21 }, (_, at) => ({
      name: `q${at}`,
      type: 'string' as const,
      default: 'x',
    }));
    open(() => HttpResponse.json({ data: { ...written, params, whole: false } }));
    expect(await screen.findByText(i18n.t('explore:sql.notWhole'))).toBeInTheDocument();
    expect(screen.getByRole('button', { name: i18n.t('explore:sql.convert') })).toBeDisabled();
  });

  it('says why there is none', async () => {
    open(() =>
      HttpResponse.json({ error: { code: 'auth.forbidden', message: 'no' } }, { status: 403 }),
    );
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: i18n.t('explore:sql.convert') })).toBeNull();
  });
});
