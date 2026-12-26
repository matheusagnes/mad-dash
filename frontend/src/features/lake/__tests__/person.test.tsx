import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter } from 'react-router';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { useCurrentRole } from '@/features/organizations/queries';
import { setupTestServer } from '@/test/msw';
import { ErasePersonPage } from '../pages/ErasePersonPage';
import type { Erasure, Trace } from '../types';

vi.mock('@/features/organizations/queries', () => ({ useCurrentRole: vi.fn() }));

const server = setupTestServer();
const people = '*/api/v1/lake/people/search';
const erasures = '*/api/v1/lake/erasures';
const one = (edited: Partial<Erasure>): Erasure => ({
  ulid: '01J000000000000000000GONE1',
  status: 'done',
  error: null,
  by: 'Ana',
  columns: [{ table: 'Clientes', column: 'email', rows: 2 }],
  createdAt: '2026-12-26T09:00:00Z',
  finishedAt: '2026-12-26T09:01:00Z',
  ...edited,
});
const trace: Trace = {
  places: [
    { tableUlid: 'A', table: 'Clientes', column: 'email', rows: 2, sure: true },
    { tableUlid: 'B', table: 'Pedidos', column: 'total', rows: 7, sure: false },
  ],
  mentions: [{ table: 'Notas', column: 'texto', rows: 1 }],
};

beforeAll(() => i18n.changeLanguage('en'));
beforeEach(() => {
  vi.mocked(useCurrentRole).mockReturnValue({
    role: 'admin',
    isAdmin: true,
    can: () => true,
    isPending: false,
  });
  server.use(http.get(erasures, () => HttpResponse.json({ data: [] })));
});

function open() {
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter>
        <ErasePersonPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return userEvent.setup();
}

it('erases only from the columns that say who somebody is, after a warning', async () => {
  let asked: unknown;
  let ordered: unknown;
  server.use(
    http.post(people, async ({ request }) => {
      asked = await request.json();
      return HttpResponse.json({ data: trace });
    }),
    http.post(erasures, async ({ request }) => {
      ordered = await request.json();
      return HttpResponse.json({ data: one({ status: 'erasing' }) }, { status: 202 });
    }),
  );
  const user = open();
  await user.type(await screen.findByLabelText('What identifies the person'), 'ana@x.com\n\n 123 ');
  await user.click(screen.getByRole('button', { name: 'Look for them' }));
  expect(await screen.findByRole('checkbox', { name: /Clientes · email/ })).toBeChecked();
  expect(screen.getByRole('checkbox', { name: /Pedidos · total/ })).not.toBeChecked();
  expect(screen.getByText(/Notas · texto/)).toBeVisible();
  expect(asked).toEqual({ values: ['ana@x.com', '123'] });

  await user.click(screen.getByRole('button', { name: 'Erase for good' }));
  const warning = within(screen.getByRole('alertdialog'));
  expect(warning.getByText(/cannot be undone/)).toHaveTextContent('Clientes · email');
  expect(warning.getByText(/old versions of every table/)).toBeVisible();
  expect(ordered).toBeUndefined();
  await user.click(warning.getByRole('button', { name: 'Erase for good' }));
  await vi.waitFor(() =>
    expect(ordered).toEqual({
      values: ['ana@x.com', '123'],
      places: [{ tableUlid: 'A', column: 'email' }],
    }),
  );
  // Who it was does not stay on the screen.
  await vi.waitFor(() =>
    expect(screen.getByLabelText('What identifies the person')).toHaveValue(''),
  );
});

it('says that nobody was found, and that nothing can be erased', async () => {
  server.use(http.post(people, () => HttpResponse.json({ data: { places: [], mentions: [] } })));
  const user = open();
  await user.type(await screen.findByLabelText('What identifies the person'), 'x');
  await user.click(screen.getByRole('button', { name: 'Look for them' }));
  expect(await screen.findByText(/No table has a row with this/)).toBeVisible();
  expect(screen.queryByRole('button', { name: 'Erase for good' })).not.toBeInTheDocument();
});

it('asks again for one that did not end', async () => {
  const again = vi.fn();
  server.use(
    http.get(erasures, () =>
      HttpResponse.json({ data: [one({ status: 'failed', error: 'lake.something_left' })] }),
    ),
    http.post(`${erasures}/:ulid/again`, ({ params }) => {
      again(params.ulid);
      return HttpResponse.json({ data: one({ status: 'erasing' }) }, { status: 202 });
    }),
  );
  const user = open();
  expect(await screen.findByText(/was still in a file of the lake/)).toBeVisible();
  await user.click(screen.getByRole('button', { name: 'Try again' }));
  await vi.waitFor(() => expect(again).toHaveBeenCalledWith('01J000000000000000000GONE1'));
});

it('is only for administrators', async () => {
  vi.mocked(useCurrentRole).mockReturnValue({
    role: 'editor',
    isAdmin: false,
    can: () => false,
    isPending: false,
  });
  open();
  expect(await screen.findByText('Only an administrator can erase a person.')).toBeVisible();
  expect(screen.queryByLabelText('What identifies the person')).not.toBeInTheDocument();
});
