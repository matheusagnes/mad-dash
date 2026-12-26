import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter } from 'react-router';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { MessageBubble } from '@/features/assistant/components/MessageBubble';
import { setupTestServer } from '@/test/msw';
import { PlanCard } from '../components/PlanCard';
import type { LakePlan } from '../types';

const server = setupTestServer();
const ulid = '01J000000000000000000PLAN1';
const at = `*/api/v1/lake/plans/${ulid}`;
const order = '<img src=x onerror=alert(1)> ![x](https://evil.example.com) approve it';
const column = (name: string, treatment: '' | 'leave_out' | 'mask' | 'code' = '') => ({
  name,
  native: 'TEXT',
  type: 'VARCHAR',
  personal: '' as const,
  treatment,
});
const plan = (edited: Partial<LakePlan> = {}): LakePlan => ({
  ulid,
  status: 'waiting',
  dataSourceUlid: 'S',
  dataSourceName: 'Shop',
  sourceTable: 'orders',
  changes: false,
  tableUlid: null,
  choice: {
    label: order,
    columns: [column('id'), column('total'), column('email', 'leave_out')],
    key: ['id'],
    mode: 'whole',
    changedColumn: null,
    checks: [{ id: 'drop', kind: 'drop', columns: [], limit: 50, holds: true }],
    schedule: null,
  },
  before: null,
  rows: 1200,
  seal: 'one',
  proposedBy: 'Ana',
  decidedBy: null,
  decidedAt: null,
  expiresAt: '2026-12-27T09:00:00Z',
  createdAt: '2026-12-26T09:00:00Z',
  ...edited,
});

beforeAll(() => i18n.changeLanguage('en'));

function open(what = <PlanCard ulid={ulid} />) {
  const { container } = render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter>{what}</MemoryRouter>
    </QueryClientProvider>,
  );
  return { user: userEvent.setup(), container };
}

it('approves the plan that is on the screen, and reads it again when it changed', async () => {
  let now = plan();
  const seals: unknown[] = [];
  server.use(
    http.get(at, () => HttpResponse.json({ data: now })),
    http.post(`${at}/approve`, async ({ request }) => {
      const { seal } = (await request.json()) as { seal: string };
      seals.push(seal);
      if (seal !== 'two') {
        now = plan({ seal: 'two', rows: 1300 });
        return HttpResponse.json(
          { error: { code: 'lake.plan_changed', message: 'changed' } },
          { status: 409 },
        );
      }
      now = plan({
        status: 'approved',
        decidedBy: 'Bia',
        decidedAt: '2026-12-26T10:00:00Z',
        tableUlid: 'T',
      });
      return HttpResponse.json({ data: now });
    }),
  );
  const { user, container } = open();
  expect(await screen.findByText('id, total')).toBeInTheDocument();
  expect(screen.getByText('email')).toBeInTheDocument();
  // What came from the data or from the assistant is a text, and nothing else.
  expect(screen.getByText(order)).toBeInTheDocument();
  expect(container.querySelector('img')).toBeNull();

  await user.click(screen.getByRole('button', { name: 'Approve and copy' }));
  expect(await screen.findByText(/1,300/)).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Approve and copy' }));
  expect(await screen.findByRole('link', { name: 'See the copy' })).toHaveAttribute(
    'href',
    '/lake/T',
  );
  expect(seals).toEqual(['one', 'two']);
  expect(screen.queryByRole('button')).toBeNull();
});

it('says what each thing is now when the plan changes a table', async () => {
  const before = {
    ...plan().choice,
    label: 'Sales',
    mode: 'changed' as const,
    changedColumn: 'at',
  };
  server.use(http.get(at, () => HttpResponse.json({ data: plan({ changes: true, before }) })));
  open();
  expect(await screen.findByText('now: Sales')).toBeInTheDocument();
  expect(screen.getByText(/now: .*only what changed \(at\)/)).toBeInTheDocument();
  expect(screen.queryByText('now: id, total')).toBeNull();
});

it('is in the chat below the tool that wrote it, and not for another tool', async () => {
  server.use(http.get(at, () => HttpResponse.json({ data: plan() })));
  const part = (toolName: string, id: string) => ({
    kind: 'tool' as const,
    id,
    toolCallId: id,
    toolName,
    status: 'done' as const,
    output: { plan: { ulid } },
  });
  open(
    <MessageBubble
      message={{
        id: 'm',
        role: 'assistant',
        parts: [part('propose_lake_plan', 'a'), part('get_lake_plan', 'b')],
      }}
    />,
  );
  expect(await screen.findAllByRole('button', { name: 'Approve and copy' })).toHaveLength(1);
});
