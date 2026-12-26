/** A snippet that asks for a table and a column of it: the server writes them in. */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { SnippetNames } from '../components/SnippetNames';
import { paramsOf } from '../components/SnippetParams';
import type { SqlSnippet } from '../types';

// jsdom has no ResizeObserver, which the list of Radix expects.
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver;

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
  // jsdom has none of these, and the list of Radix calls them.
  Element.prototype.hasPointerCapture ??= () => false;
  Element.prototype.scrollIntoView ??= () => {};
});

const snippet: SqlSnippet = {
  ulid: '01jz0000000000000000000001',
  name: 'Mais novos',
  description: null,
  sql: 'SELECT :what FROM :where WHERE at > :since',
  params: [
    { name: 'where', kind: 'table', label: 'Tabela' },
    { name: 'what', kind: 'column', label: 'Coluna' },
    { name: 'since', kind: 'value', type: 'date' },
  ],
};
const column = (name: string) => ({ name, type: 'text', nullable: true });

it('offers only the columns of the table that was chosen', async () => {
  const sent: unknown[] = [];
  const values = [{ name: 'since', kind: 'value', type: 'date' }];
  server.use(
    http.get('*/api/v1/datasources/:ulid/schema', () =>
      HttpResponse.json({
        data: {
          tables: [
            { name: 'orders', columns: [column('total')] },
            { name: 'people', columns: [column('email')] },
          ],
        },
      }),
    ),
    http.post('*/api/v1/snippets/:ulid/write', async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ data: { sql: 'SELECT "total" FROM "orders"', params: values } });
    }),
  );
  const onWritten = vi.fn();
  render(
    <QueryClientProvider client={new QueryClient()}>
      <SnippetNames
        snippet={snippet}
        dataSourceUlid="01jz0000000000000000000009"
        onWritten={onWritten}
        onClose={() => {}}
      />
    </QueryClientProvider>,
  );
  const user = userEvent.setup();
  const insert = screen.getByRole('button', { name: i18n.t('sql:snippets.names.insert') });
  expect(insert).toBeDisabled();
  await vi.waitFor(() => expect(screen.getByRole('combobox', { name: 'Tabela' })).toBeEnabled());
  await user.click(screen.getByRole('combobox', { name: 'Tabela' }));
  await user.click(await screen.findByRole('option', { name: 'orders' }));
  await user.click(screen.getByRole('combobox', { name: 'Coluna' }));
  expect(screen.queryByRole('option', { name: 'email' })).toBeNull();
  await user.click(await screen.findByRole('option', { name: 'total' }));
  await user.click(insert);
  await vi.waitFor(() =>
    expect(onWritten).toHaveBeenCalledWith('SELECT "total" FROM "orders"', values),
  );
  expect(sent).toEqual([
    { dataSourceUlid: '01jz0000000000000000000009', names: { where: 'orders', what: 'total' } },
  ]);
});

it('keeps what was said of each name while the text changes', () => {
  expect(paramsOf('WHERE :a AND :b', [{ name: 'a', kind: 'column' }])).toEqual([
    { name: 'a', kind: 'column' },
    { name: 'b', kind: 'value', type: 'string' },
  ]);
});
