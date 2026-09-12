import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter, Routes, Route } from 'react-router';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { makeMembership } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { WidgetViewPage } from './WidgetViewPage';
import { DashboardEditPage } from '@/features/dashboards/pages/DashboardEditPage';

const server = setupTestServer(
  http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('viewer') })),
);
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
function show(route: string) {
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter initialEntries={[route]}>
        <Routes>
          <Route path="/widgets/:ulid" element={<WidgetViewPage />} />
          <Route path="/dashboards/:ulid/edit" element={<DashboardEditPage />} />
          <Route path="/dashboards/:ulid" element={<p>Published dashboard</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('reader access', () => {
  it('renders a saved analysis without an authoring spec and applies safe parameter metadata', async () => {
    const requested: string[] = [];
    server.use(
      http.get('*/api/v1/widgets/analysis', () =>
        HttpResponse.json({
          data: {
            ulid: 'analysis',
            name: 'Vendas por país',
            kind: 'sql',
            params: [{ name: 'country', label: 'País', type: 'string' }],
          },
        }),
      ),
      http.get('*/api/v1/widgets/analysis/render', ({ request }) => {
        requested.push(request.url);
        return HttpResponse.json({
          data: {
            widget: { ulid: 'analysis', name: 'Vendas por país', kind: 'sql' },
            block: { type: 'kpis', items: [{ label: 'Vendas', value: '600' }] },
            columns: [],
          },
          meta: {},
        });
      }),
    );
    show('/widgets/analysis');
    expect(await screen.findByRole('heading', { name: 'Vendas por país' })).toBeVisible();
    expect(await screen.findByRole('region', { name: 'Visualização' })).toHaveTextContent('600');
    expect(screen.queryByRole('link', { name: 'Editar análise' })).not.toBeInTheDocument();
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('País'), 'BR');
    expect(requested).toHaveLength(1);
    await user.click(screen.getByRole('button', { name: 'Aplicar filtros' }));
    await waitFor(() => expect(requested).toHaveLength(2));
    expect(decodeURIComponent(requested[1])).toContain('country');
    expect(decodeURIComponent(requested[1])).toContain('BR');
    await user.click(screen.getByText('Ler resultado em tabela'));
    expect(screen.getByRole('table')).toBeVisible();
  });

  it('redirects a viewer from the draft URL before reading or mounting the dashboard editor', async () => {
    let draftRead = false;
    server.use(
      http.get('*/api/v1/dashboards/:id', () => {
        draftRead = true;
        return HttpResponse.json({ data: {} });
      }),
    );
    show('/dashboards/dashboard/edit');
    expect(await screen.findByText('Published dashboard')).toBeVisible();
    expect(draftRead).toBe(false);
    expect(screen.queryByRole('button', { name: 'Publicar' })).not.toBeInTheDocument();
  });
});
