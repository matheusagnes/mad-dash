import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { makeMembership, renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { SolutionPackagesPanel } from './SolutionPackagesPanel';
import { useCurrentRole } from '@/features/organizations/queries';

function RoleHarness() {
  const { role } = useCurrentRole();
  return (
    <>
      <p>{role}</p>
      <SolutionPackagesPanel />
    </>
  );
}

const root = '*/api/v1/solution-packages';
const server = setupTestServer(
  http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('admin') })),
  http.get('*/api/v1/dashboards', () =>
    HttpResponse.json({ data: [], meta: { page: 1, total: 0, perPage: 20 } }),
  ),
  http.get('*/api/v1/datasources', () =>
    HttpResponse.json({ data: [{ ulid: 'client-b', name: 'Customer B', engine: 'sqlite' }] }),
  ),
  http.post(`${root}/inspect`, () =>
    HttpResponse.json({
      data: {
        key: 'sales',
        name: 'Sales solution',
        sources: [{ key: 'sales-db', name: 'Sales DB', engine: 'sqlite' }],
        counts: { models: 1, widgets: 2, dashboards: 1 },
      },
    }),
  ),
);
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
const file = () => new File(['{}'], 'solution.json', { type: 'application/json' });
const plan = (canApply = true) => ({
  key: 'sales',
  name: 'Sales solution',
  canApply,
  reviewToken: 'review-of-file-and-target',
  entries: [
    {
      kind: 'dashboards',
      key: 'sales',
      name: 'Sales dashboard',
      status: canApply ? 'updated' : 'conflict',
      reason: canApply ? null : 'local_changes',
      errorCode: null,
      changes: ['name', 'layout'],
    },
  ],
});
async function inspect() {
  const user = userEvent.setup();
  await user.upload(await screen.findByLabelText('Arquivo do pacote (.json)'), file());
  await user.selectOptions(
    await screen.findByLabelText('Destino de Sales DB (sqlite)'),
    'client-b',
  );
  return user;
}
describe('solution package workflow', () => {
  it('requires mapping and review, invalidates that review on edits, and applies the exact token', async () => {
    let applied: FormData | null = null;
    server.use(
      http.post(`${root}/plan`, async ({ request }) => {
        const body = await request.formData();
        expect(body.get('mapping')).toBe('{"sales-db":"client-b"}');
        return HttpResponse.json({ data: plan() });
      }),
      http.post(`${root}/apply`, async ({ request }) => {
        applied = await request.formData();
        return HttpResponse.json({
          data: {
            ...plan(),
            applied: true,
            dashboards: [{ ulid: 'installed', name: 'Sales dashboard' }],
          },
        });
      }),
    );
    renderWithProviders(<SolutionPackagesPanel />);
    expect(
      screen.queryByRole('button', { name: 'Aplicar mudanças revisadas' }),
    ).not.toBeInTheDocument();
    const user = await inspect();
    await user.click(screen.getByRole('button', { name: 'Revisar mudanças' }));
    expect(await screen.findByText('Mudanças: Nome, Layout')).toBeVisible();
    await user.type(screen.getByLabelText('Identificador da instalação'), '-copy');
    expect(
      screen.queryByRole('button', { name: 'Aplicar mudanças revisadas' }),
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Revisar mudanças' }));
    await user.click(await screen.findByRole('button', { name: 'Aplicar mudanças revisadas' }));
    expect(await screen.findByText('Solução instalada')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Sales dashboard' })).toHaveAttribute(
      'href',
      '/dashboards/installed/edit',
    );
    await waitFor(() => expect(applied).not.toBeNull());
    expect(applied!.get('reviewToken')).toBe('review-of-file-and-target');
    expect(applied!.get('installationKey')).toBe('sales-copy');
  });
  it('blocks conflicts and explains local edits', async () => {
    server.use(http.post(`${root}/plan`, () => HttpResponse.json({ data: plan(false) })));
    renderWithProviders(<SolutionPackagesPanel />);
    const user = await inspect();
    await user.click(screen.getByRole('button', { name: 'Revisar mudanças' }));
    expect(
      await screen.findByRole('button', { name: 'Aplicar mudanças revisadas' }),
    ).toBeDisabled();
    expect(screen.getByText(/Este conteúdo foi alterado/)).toBeVisible();
  });
  it('requires a new review after a stale apply response', async () => {
    server.use(
      http.post(`${root}/plan`, () => HttpResponse.json({ data: plan() })),
      http.post(`${root}/apply`, () =>
        HttpResponse.json(
          { error: { code: 'validation.failed', details: { reason: 'review_stale' } } },
          { status: 422 },
        ),
      ),
    );
    renderWithProviders(<SolutionPackagesPanel />);
    const user = await inspect();
    await user.click(screen.getByRole('button', { name: 'Revisar mudanças' }));
    await user.click(await screen.findByRole('button', { name: 'Aplicar mudanças revisadas' }));
    expect(await screen.findByText(/O pacote ou o destino mudou/)).toBeVisible();
    expect(
      screen.queryByRole('button', { name: 'Aplicar mudanças revisadas' }),
    ).not.toBeInTheDocument();
    expect(screen.getByLabelText('Identificador da instalação')).toHaveValue('sales');
  });
  it('hides authoring from viewers before fetching package data', async () => {
    let read = false;
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('viewer') })),
      http.get('*/api/v1/dashboards', () => {
        read = true;
        return HttpResponse.json({ data: [] });
      }),
    );
    renderWithProviders(<RoleHarness />);
    expect(await screen.findByText('viewer')).toBeVisible();
    expect(screen.queryByText('Pacotes de soluções')).not.toBeInTheDocument();
    expect(read).toBe(false);
  });
});
