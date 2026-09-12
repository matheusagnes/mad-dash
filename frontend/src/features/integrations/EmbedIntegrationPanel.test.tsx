import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { makeMembership, renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { EmbedIntegrationPanel } from './EmbedIntegrationPanel';

vi.mock('@mad-dash/react', () => ({
  MadDashDashboard: ({ token, theme }: { token: string; theme: { mode: string } }) => (
    <div data-testid="preview">
      {token}:{theme.mode}
    </div>
  ),
}));
const server = setupTestServer(
  http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('editor') })),
  http.get('*/api/v1/dashboards', () =>
    HttpResponse.json({
      data: [{ ulid: 'sales', name: 'Sales', publishedAt: '2026-09-08' }],
      meta: { total: 1 },
    }),
  ),
  http.get('*/api/v1/dashboards/sales/integration', () =>
    HttpResponse.json({
      data: {
        version: 3,
        widgets: [{ ulid: 'w', name: 'Revenue', parameters: ['customer'] }],
        parameters: [{ name: 'customer', complete: true, missing: [] }],
      },
    }),
  ),
);
beforeAll(async () => {
  await i18n.changeLanguage('en');
});

async function configure() {
  const user = userEvent.setup();
  await screen.findByRole('option', { name: 'Sales' });
  await user.selectOptions(screen.getByLabelText('Published dashboard'), 'sales');
  await user.selectOptions(await screen.findByLabelText('Customer parameter'), 'customer');
  await user.type(screen.getByRole('textbox', { name: 'Customer A' }), 'A');
  await user.type(screen.getByRole('textbox', { name: 'Customer B' }), 'B');
  return user;
}
describe('integration comparison', () => {
  it('uses separate server sessions, updates theme and revokes when customer configuration changes', async () => {
    const revoked: string[] = [];
    let issued = 0;
    server.use(
      http.post('*/api/v1/dashboards/sales/integration-preview', async ({ request }) => {
        expect(await request.json()).toEqual({
          parameter: 'customer',
          values: ['A', 'B'],
          version: 3,
        });
        issued++;
        return HttpResponse.json({
          data: {
            version: 3,
            sessions: [
              { token: 'token-a', jti: 'a', expiresIn: 300 },
              { token: 'token-b', jti: 'b', expiresIn: 300 },
            ],
          },
        });
      }),
      http.delete('*/api/v1/embed-tokens/:jti', ({ params }) => {
        revoked.push(String(params.jti));
        return new HttpResponse(null, { status: 204 });
      }),
    );
    renderWithProviders(<EmbedIntegrationPanel />);
    const user = await configure();
    await user.click(screen.getByRole('button', { name: 'Compare customers' }));
    expect(await screen.findByText('token-a:light')).toBeVisible();
    expect(screen.getByText('token-b:light')).toBeVisible();
    await user.selectOptions(screen.getByLabelText('Theme'), 'dark');
    expect(await screen.findByText('token-a:dark')).toBeVisible();
    expect(issued).toBe(1);
    await user.type(screen.getByRole('textbox', { name: 'Customer A' }), '-new');
    expect(screen.queryByTestId('preview')).not.toBeInTheDocument();
    await waitFor(() => expect(revoked.sort()).toEqual(['a', 'b']));
  });
  it('blocks comparison when a query does not declare the customer parameter', async () => {
    server.use(
      http.get('*/api/v1/dashboards/sales/integration', () =>
        HttpResponse.json({
          data: {
            version: 3,
            widgets: [],
            parameters: [{ name: 'customer', complete: false, missing: ['All customers'] }],
          },
        }),
      ),
    );
    renderWithProviders(<EmbedIntegrationPanel />);
    await configure();
    expect(screen.getByText('This parameter is not declared in: All customers.')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Compare customers' })).toBeDisabled();
  });
  it('does not mount integration controls for viewers', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('viewer') })),
    );
    renderWithProviders(<EmbedIntegrationPanel />);
    expect(screen.queryByLabelText('Published dashboard')).not.toBeInTheDocument();
  });
});
