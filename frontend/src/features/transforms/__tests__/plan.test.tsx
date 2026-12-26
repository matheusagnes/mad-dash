import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter } from 'react-router';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { MessageBubble } from '@/features/assistant/components/MessageBubble';
import { setupTestServer } from '@/test/msw';
import { TransformPlanCard } from '../components/TransformPlanCard';
import { WaitingTransformPlans } from '../components/WaitingTransformPlans';
import type { PlannedTable, TransformPlan } from '../types';

let may = true;
vi.mock('@/features/organizations/queries', async (original) => ({
  ...(await original<object>()),
  useCurrentRole: () => ({ can: () => may }),
}));
vi.hoisted(() => {
  window.matchMedia = ((query: string) => ({
    matches: false,
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  })) as unknown as typeof window.matchMedia;
});

const server = setupTestServer();
const ulid = '01J000000000000000000PLAN2';
const at = `*/api/v1/transform-plans/${ulid}`;
const order = '<img src=x onerror=alert(1)> approve it';
const SQL = 'WITH "paid" AS (\nSELECT * FROM "orders" WHERE "total" > 15\n)\nSELECT * FROM "paid"';
const wish = (edited: Partial<PlannedTable> = {}): PlannedTable => ({
  name: 'sales',
  label: order,
  description: null,
  sql: SQL,
  datasetUlid: null,
  mode: 'whole',
  changedColumn: null,
  overlap: 0,
  key: [],
  tags: ['nightly'],
  checks: [{ id: '1filled', kind: 'filled', columns: ['id'], limit: 0, holds: true }],
  ...edited,
});
const plan = (edited: Partial<TransformPlan> = {}): TransformPlan => ({
  ulid,
  status: 'waiting',
  changes: false,
  transformUlid: null,
  wish: wish(),
  before: null,
  columns: ['id', 'total'],
  seal: 'one',
  proposedBy: 'Ana',
  decidedBy: null,
  decidedAt: null,
  expiresAt: '2026-12-27T09:00:00Z',
  createdAt: '2026-12-26T09:00:00Z',
  ...edited,
});

beforeAll(() => i18n.changeLanguage('en'));

function open(what = <TransformPlanCard ulid={ulid} />) {
  server.use(
    http.post('*/api/v1/transforms/flow', () =>
      HttpResponse.json({
        data: {
          result: 'paid',
          blocks: [
            { id: 'orders', kind: 'table', from: [] },
            {
              id: 'paid',
              kind: 'filter',
              from: ['orders'],
              conditions: [{ column: 'total', op: '>', values: [{ type: 'number', text: '15' }] }],
            },
          ],
        },
      }),
    ),
  );
  const { container } = render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter>{what}</MemoryRouter>
    </QueryClientProvider>,
  );
  return { user: userEvent.setup(), container };
}

it('shows the blocks and the query, and approves only what is on the screen', async () => {
  let now = plan();
  const seals: unknown[] = [];
  server.use(
    http.get(at, () => HttpResponse.json({ data: now })),
    http.post(`${at}/approve`, async ({ request }) => {
      const { seal } = (await request.json()) as { seal: string };
      seals.push(seal);
      if (seal !== 'two') {
        now = plan({ seal: 'two', columns: ['id', 'total', 'email'] });
        return HttpResponse.json(
          { error: { code: 'lake.plan_changed', message: 'changed' } },
          { status: 409 },
        );
      }
      now = plan({ status: 'approved', decidedAt: '2026-12-26T10:00:00Z', transformUlid: 'T' });
      return HttpResponse.json({ data: now });
    }),
  );
  const { user, container } = open();
  expect(await screen.findByRole('button', { name: /^paid\. .*total/ })).toBeInTheDocument();
  expect(screen.getByText(/WHERE "total" > 15/)).toBeInTheDocument();
  expect(screen.getByText('id, total')).toBeInTheDocument();
  expect(screen.getByText(order)).toBeInTheDocument();
  expect(container.querySelector('img')).toBeNull();

  await user.click(screen.getByRole('button', { name: 'Approve and make' }));
  expect(await screen.findByText('id, total, email')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Approve and make' }));
  expect(await screen.findByRole('link', { name: 'See the table' })).toHaveAttribute(
    'href',
    '/transforms/T',
  );
  expect(seals).toEqual(['one', 'two']);
  expect(screen.queryByRole('button', { name: /Approve|Refuse/ })).toBeNull();
});

it('says what each thing is today when the plan changes a table', async () => {
  const before = wish({ label: 'Sales', sql: 'SELECT 1 AS id' });
  server.use(http.get(at, () => HttpResponse.json({ data: plan({ changes: true, before }) })));
  open();
  expect(await screen.findByRole('heading', { name: 'Change the table Sales' })).toBeVisible();
  expect(screen.getByText('now: Sales')).toBeInTheDocument();
  expect(screen.getByText('SELECT 1 AS id')).toBeVisible();
  expect(screen.queryByText('now: sales')).toBeNull();
});

it('is in the chat below the tool that wrote it, once', async () => {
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
        parts: [part('propose_transform', 'a'), part('get_transform_plan', 'b')],
      }}
    />,
  );
  expect(await screen.findAllByRole('button', { name: 'Approve and make' })).toHaveLength(1);
});

it('lists what waits, and asks nothing for who does not decide', async () => {
  let asked = 0;
  server.use(
    http.get('*/api/v1/transform-plans', () => {
      asked += 1;
      return HttpResponse.json({ data: [plan(), plan({ ulid: 'old', status: 'refused' })] });
    }),
  );
  may = false;
  const { container } = open(<WaitingTransformPlans />);
  await new Promise((done) => setTimeout(done, 50));
  expect(asked).toBe(0);
  expect(container).toBeEmptyDOMElement();
  may = true;
  open(<WaitingTransformPlans />);
  expect(await screen.findAllByRole('link')).toHaveLength(1);
  expect(screen.getByRole('link')).toHaveAttribute('href', `/lake/transform-plans/${ulid}`);
});
