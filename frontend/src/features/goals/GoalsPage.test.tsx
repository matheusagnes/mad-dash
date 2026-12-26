import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, render, screen, within } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import type { Goal } from './api';
import { GoalsPage } from './GoalsPage';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

/** Brings what is watched into view. */
let scroll: (() => void)[] = [];
beforeEach(() => {
  scroll = [];
  vi.stubGlobal(
    'IntersectionObserver',
    class {
      constructor(private tell: (entries: { isIntersecting: boolean }[]) => void) {}
      observe() {
        scroll.push(() => this.tell([{ isIntersecting: true }]));
      }
      disconnect() {}
    },
  );
});
afterEach(() => vi.unstubAllGlobals());

const goal = (ulid: string, name: string): Goal => ({
  ulid,
  name,
  metric: 'revenue',
  metricLabel: 'Receita',
  field: 'paid_at',
  kind: 'reach',
  by: null,
  dataset: { ulid: 'd1', name: 'Pedidos' },
  canEdit: false,
  updatedAt: null,
});

function open(now: Record<string, () => Response>) {
  const asked: string[] = [];
  server.use(
    http.get('*/api/v1/goals', () =>
      HttpResponse.json({ data: Object.keys(now).map((ulid) => goal(ulid, `Meta ${ulid}`)) }),
    ),
    http.get('*/api/v1/goals/:ulid/now', ({ params }) => {
      asked.push(String(params.ulid));
      return now[String(params.ulid)]();
    }),
  );
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter>
        <GoalsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return asked;
}

const gauge = {
  type: 'gauge',
  value: 40,
  max: 100,
  min: 0,
  goal: { field: 'paid_at', from: '2026-06-01', to: '2026-06-30', target: 100, kind: 'reach' },
  pace: { state: 'behind', expected: 50, projection: 80 },
};

it('says how each goal is doing, in words, once it is in view', async () => {
  const asked = open({
    a: () => HttpResponse.json({ data: { unit: 'month', block: gauge } }),
    b: () => HttpResponse.json({ data: null }),
    c: () => HttpResponse.json({ error: { code: 'x', message: 'no' } }, { status: 500 }),
  });
  const [first, second, third] = await screen.findAllByRole('listitem');
  expect(first).toHaveTextContent('Pedidos · Receita');
  expect(first).not.toHaveTextContent('revenue');
  expect(asked).toEqual([]);

  act(() => scroll[0]());
  expect(await within(first).findByText('Abaixo do ritmo')).toBeVisible();
  expect(asked).toEqual(['a']);
  for (const said of [
    'Este mês',
    'Valor40',
    'Alvo100',
    'Esperado até hoje50',
    'Neste ritmo, no fim80',
  ])
    expect(first).toHaveTextContent(said);

  act(() => scroll.slice(1).forEach((show) => show()));
  expect(await within(second).findByText('Sem valor para o período de agora.')).toBeVisible();
  expect(await within(third).findByRole('button', { name: 'Tentar novamente' })).toBeVisible();
});
