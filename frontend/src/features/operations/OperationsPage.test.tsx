import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { useSessionStore } from '@/features/auth/session-store';
import { organizationKeys } from '@/features/organizations/queries';
import { membership } from '@/test/membership';
import type { OperationalHealth } from './api';
import { OperationsPage } from './OperationsPage';

const health = (name: string, issues: number): OperationalHealth => ({
  ulid: name,
  name,
  issues,
  status: issues ? 'attention' : 'unverified',
  connections: { total: 1, failed: issues, unverified: issues ? 0 : 1 },
  localUpdates: { total: 0, failed: 0, stale: 0, unverified: 0 },
  lake: { total: 0, needsReview: 0, running: 0, unverified: 0 },
  transforms: { total: 0, needsReview: 0, running: 0, unverified: 0 },
  tests: { total: 0, needsReview: 0, running: 0, unverified: 0 },
  alerts: { total: 0, needsReview: 0, running: 0, unverified: 0 },
  reports: { total: 0, needsReview: 0, running: 0, unverified: 0 },
});
const response = (data: OperationalHealth[]) =>
  Response.json({ data, meta: { total: data.length, page: 1, perPage: 25 } });
function show(role: 'owner' | 'viewer' = 'owner') {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  client.setQueryData(organizationKeys.membership(), membership(role));
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <OperationsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(async () => {
  await i18n.changeLanguage('pt-BR');
});
afterEach(() => vi.restoreAllMocks());

it('prioritizes issues within the page and labels unverified checks honestly', async () => {
  vi.spyOn(globalThis, 'fetch').mockImplementation(async () =>
    response([health('Aurora', 0), health('Horizonte', 2)]),
  );
  show();
  const articles = await screen.findAllByRole('article');
  expect(within(articles[0]!).getByRole('heading', { name: 'Horizonte' })).toBeVisible();
  expect(screen.getByText('Verificação pendente', { exact: true })).toBeVisible();
  expect(screen.queryByText('Sem falhas registradas', { exact: true })).not.toBeInTheDocument();
  expect(within(articles[0]!).getAllByText('0 configurados · 0 sem verificação')).toHaveLength(3);
});

it('gives an actionable empty state without offering administrator settings to a viewer', async () => {
  vi.spyOn(globalThis, 'fetch').mockImplementation(async () => response([]));
  show('viewer');
  expect(
    await screen.findByRole('heading', { name: 'Nenhum ambiente autorizado ainda' }),
  ).toBeVisible();
  expect(
    screen.queryByRole('link', { name: 'Gerenciar autorização no ambiente atual' }),
  ).not.toBeInTheDocument();
});

it('hides cached operational results when refresh fails and recovers with retry', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockImplementation(async () => response([health('Horizonte', 1)]));
  show();
  await screen.findByRole('heading', { name: 'Horizonte' });
  fetch.mockImplementation(async () =>
    Response.json({ error: { code: 'http.unexpected' } }, { status: 503 }),
  );
  await userEvent.click(screen.getByRole('button', { name: 'Atualizar' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Não foi possível atualizar');
  expect(screen.queryByRole('heading', { name: 'Horizonte' })).not.toBeInTheDocument();
  fetch.mockImplementation(async () => response([]));
  await userEvent.click(screen.getByRole('button', { name: 'Tentar novamente' }));
  expect(
    await screen.findByRole('heading', { name: 'Nenhum ambiente autorizado ainda' }),
  ).toBeVisible();
});

it('searches by organization while keeping the granted-only empty explanation', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => response([]));
  show();
  await screen.findByRole('heading', { name: 'Nenhum ambiente autorizado ainda' });
  await userEvent.type(screen.getByRole('textbox', { name: 'Buscar organização' }), 'Aurora');
  expect(
    await screen.findByRole('heading', { name: 'Nenhuma organização encontrada' }),
  ).toBeVisible();
  expect(String(fetch.mock.lastCall?.[0])).toContain('search=Aurora');
});

it('lets an administrator follow the organization from the empty page', async () => {
  const granted: string[] = [];
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    if (init?.method !== 'PUT') return response(granted.length ? [health('Aurora', 0)] : []);
    granted.push(String(input));
    return Response.json({ data: { ulid: 'user-1', operationalMonitoring: true } });
  });
  useSessionStore.setState({ user: membership('owner').user });
  show();
  await userEvent.click(await screen.findByRole('button', { name: 'Acompanhar esta organização' }));
  expect(await screen.findByText('Aurora')).toBeInTheDocument();
  expect(granted).toEqual(['/api/v1/organizations/members/user-1/operational-monitoring']);
});

it('tells a reader who can let them follow it, without a button', async () => {
  vi.spyOn(globalThis, 'fetch').mockImplementation(async () => response([]));
  show('viewer');
  expect(await screen.findByText(/Um administrador precisa habilitar/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Acompanhar/ })).not.toBeInTheDocument();
});
